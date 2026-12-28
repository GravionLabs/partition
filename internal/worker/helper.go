package worker

// The exchange with a helper (docs/worker.md, "Exchange for the installed
// binary"). The worker that was asked starts the installed binary as its child,
// which pulls jobs while the worker only ends its sessions. Then the worker
// replaces itself and takes over from the helper, which only ends its own. No
// session or lease passes between the two: they share a pipe in each direction,
// with one JSON note a line. A closed pipe says that the other one is gone.

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"os"
	"os/exec"
	"sync"
	"syscall"
	"time"

	"github.com/GravionLabs/partition/internal/protocol"
)

const (
	// envHelper marks a process as a helper; its notes come from descriptor 3
	// and go to descriptor 4.
	envHelper = "PARTITION_WORKER_HELPER"
	// envExchange is what a worker hands to the binary it replaces itself with.
	envExchange = "PARTITION_WORKER_EXCHANGE"
)

// The kinds of a note.
const (
	noteState   = "state"   // both ways: what the sender holds
	noteReady   = "ready"   // helper: it is registered
	noteFailed  = "failed"  // helper: why it does not come up
	noteDrain   = "drain"   // pull no more, end your sessions and yourself
	noteDrained = "drained" // helper: it pulls no more
	noteAsk     = "ask"     // say again what you hold
	noteAnswer  = "answer"  // helper: what it holds, after an ask
	noteStop    = "stop"    // stop as on a signal
	noteNow     = "now"     // stop as on a second signal
)

type note struct {
	Kind  string  `json:"kind"`
	State *shared `json:"state,omitempty"`
	Why   string  `json:"why,omitempty"`
}

// shared is what one process of a worker tells the other. It holds no secret.
type shared struct {
	// Sessions counts those of the sender by repository, in lower case.
	Sessions map[string]int `json:"sessions,omitempty"`
	// Resets are the ends of the account limits by harness.
	Resets map[string]time.Time `json:"resets,omitempty"`
	// Kept are the figures of the last count of the kept worktrees.
	Kept *sharedKept `json:"kept,omitempty"`
	// Settings are those the dispatcher sent last.
	Settings json.RawMessage `json:"settings,omitempty"`
}

type sharedKept struct {
	Worktrees int                  `json:"worktrees"`
	Bytes     int64                `json:"bytes"`
	Leases    []protocol.KeptLease `json:"leases,omitempty"`
}

func total(sessions map[string]int) int {
	n := 0
	for _, v := range sessions {
		n += v
	}
	return n
}

// Peer is the other process of an exchange, as one of the two sees it.
type Peer struct {
	// PID is that of the helper, in the process that started it.
	PID int
	// In brings its notes, Out takes them.
	In, Out *os.File

	mu    sync.Mutex
	once  sync.Once
	notes chan note
}

// send writes one note. A failure says that the other one is gone, which In
// says too.
func (p *Peer) send(n note) {
	data, err := json.Marshal(n)
	if err != nil {
		return
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	_, _ = p.Out.Write(append(data, '\n'))
}

// receive returns the notes; the channel closes when the other one is gone.
func (p *Peer) receive() <-chan note {
	p.once.Do(func() {
		p.notes = make(chan note, 64)
		go func() {
			defer close(p.notes)
			r := bufio.NewReader(p.In)
			for {
				line, err := r.ReadBytes('\n')
				var n note
				// The first line after an exec may be the rest of one.
				if err == nil && json.Unmarshal(line, &n) == nil {
					p.notes <- n
				}
				if err != nil {
					return
				}
			}
		}()
	})
	return p.notes
}

// end closes the pipes and waits for the process of a helper.
func (p *Peer) end() string {
	_ = p.Out.Close()
	_ = p.In.Close()
	if p.PID <= 0 {
		return ""
	}
	process, err := os.FindProcess(p.PID)
	if err != nil {
		return err.Error()
	}
	state, err := process.Wait()
	if err != nil {
		return err.Error()
	}
	return state.String()
}

func (p *Peer) kill() {
	if p.PID > 0 {
		_ = syscall.Kill(p.PID, syscall.SIGKILL)
	}
}

// StartHelper starts path with args, the arguments of this worker, as its
// helper with the environment of this process. It runs in a process group of
// its own: a signal of the terminal reaches it through the worker only.
func StartHelper(path string, args []string) (*Peer, error) {
	controlRead, controlWrite, err := os.Pipe()
	if err != nil {
		return nil, fmt.Errorf("starting a helper: %w", err)
	}
	statusRead, statusWrite, err := os.Pipe()
	if err != nil {
		return nil, errors.Join(err, controlRead.Close(), controlWrite.Close())
	}
	defer controlRead.Close()
	defer statusWrite.Close()
	cmd := exec.Command(path, args...)
	cmd.Env = append(os.Environ(), envHelper+"=1")
	cmd.Stdout, cmd.Stderr = os.Stdout, os.Stderr
	cmd.ExtraFiles = []*os.File{controlRead, statusWrite}
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	if err := cmd.Start(); err != nil {
		return nil, errors.Join(fmt.Errorf("starting a helper: %w", err), controlWrite.Close(), statusRead.Close())
	}
	// Peer.end waits for it, also after an exec, which cmd would not.
	pid := cmd.Process.Pid
	_ = cmd.Process.Release()
	return &Peer{PID: pid, In: statusRead, Out: controlWrite}, nil
}

// Handover is what a worker hands to the binary it replaces itself with.
type Handover struct {
	// Helper is the one that still ends its sessions, or nil.
	Helper *Peer
	state  shared
}

type handover struct {
	PID   int    `json:"pid,omitempty"`
	In    int    `json:"in,omitempty"`
	Out   int    `json:"out,omitempty"`
	State shared `json:"state"`
}

// environment keeps the pipes of the helper open across the exec and returns
// the entry that hands them over; undo closes them at an exec again.
func (h Handover) environment() (env []string, undo func(), err error) {
	out := handover{State: h.state}
	undo = func() {}
	if p := h.Helper; p != nil {
		out.PID, out.In, out.Out = p.PID, descriptor(p.In), descriptor(p.Out)
		keepOnExec(out.In, true)
		keepOnExec(out.Out, true)
		undo = func() {
			keepOnExec(out.In, false)
			keepOnExec(out.Out, false)
		}
	}
	data, err := json.Marshal(out)
	if err != nil {
		return nil, undo, fmt.Errorf("handover: %w", err)
	}
	return []string{envExchange + "=" + string(data)}, undo, nil
}

// descriptor returns that of f without setting it to blocking, as Fd would:
// a read in another goroutine must stay one that Close ends.
func descriptor(f *os.File) int {
	fd := -1
	if raw, err := f.SyscallConn(); err == nil {
		_ = raw.Control(func(v uintptr) { fd = int(v) })
	}
	return fd
}

func keepOnExec(fd int, keep bool) {
	if keep {
		_, _, _ = syscall.Syscall(syscall.SYS_FCNTL, uintptr(fd), syscall.F_SETFD, 0)
		return
	}
	syscall.CloseOnExec(fd)
}

func inheritedFile(fd int, name string) *os.File {
	// No process of a session gets it.
	syscall.CloseOnExec(fd)
	_ = syscall.SetNonblock(fd, true)
	return os.NewFile(uintptr(fd), name)
}

// Inherited returns what an exchange gave this process: the worker it helps,
// or what the version before handed over. Both are nil for one started
// otherwise. It removes the variables, so that no process started later gets
// them.
func Inherited() (helps *Peer, from *Handover, err error) {
	helper, exchange := os.Getenv(envHelper), os.Getenv(envExchange)
	if err := errors.Join(os.Unsetenv(envHelper), os.Unsetenv(envExchange)); err != nil {
		return nil, nil, err
	}
	if helper != "" {
		return &Peer{In: inheritedFile(3, "control"), Out: inheritedFile(4, "status")}, nil, nil
	}
	if exchange == "" {
		return nil, nil, nil
	}
	var h handover
	if err := json.Unmarshal([]byte(exchange), &h); err != nil {
		return nil, nil, fmt.Errorf("%s: %w", envExchange, err)
	}
	from = &Handover{state: h.State}
	if h.PID > 0 {
		from.Helper = &Peer{PID: h.PID, In: inheritedFile(h.In, "status"), Out: inheritedFile(h.Out, "control")}
	}
	return nil, from, nil
}

// publish keeps the counts of the sessions for the other process and tells it.
func (w *Worker) publish(perRepo map[string]int) {
	w.shareMu.Lock()
	w.sessionCounts = maps.Clone(perRepo)
	w.shareMu.Unlock()
	w.tell()
}

// snapshot is what this process tells another.
func (w *Worker) snapshot() shared {
	var out shared
	w.shareMu.Lock()
	out.Sessions = maps.Clone(w.sessionCounts)
	w.shareMu.Unlock()
	w.limits.mu.Lock()
	out.Resets = maps.Clone(w.limits.resets)
	w.limits.mu.Unlock()
	if k := w.kept.figures(); k != nil {
		out.Kept = &sharedKept{k.worktrees, k.bytes, k.leases}
	}
	w.settings.mu.Lock()
	out.Settings = w.settings.last
	w.settings.mu.Unlock()
	return out
}

// tell says the other process of an exchange, if there is one, what holds.
func (w *Worker) tell() {
	if p := w.peer.Load(); p != nil {
		state := w.snapshot()
		p.send(note{Kind: noteState, State: &state})
	}
}

// learn takes over what another process knows of the accounts, and with all
// also its settings and count of kept worktrees.
func (w *Worker) learn(state shared, all bool) {
	for name, reset := range state.Resets {
		w.limits.set(Harness{Harness: name}, reset)
	}
	if !all {
		return
	}
	if k := state.Kept; k != nil {
		w.kept.take(&keptFigures{worktrees: k.Worktrees, bytes: k.Bytes, leases: k.Leases})
	}
	if len(state.Settings) > 0 {
		var sent protocol.SentSettings
		if err := json.Unmarshal(state.Settings, &sent); err != nil {
			w.log.Warn("settings of the other process not read", "error", err)
			return
		}
		w.asking()(&sent, w.wanted.current())
	}
}

// startPeer starts a helper and waits until it is registered.
func (w *Worker) startPeer(ctx context.Context) (*Peer, error) {
	p, err := w.exchange.Start()
	if err != nil {
		return nil, err
	}
	state := w.snapshot()
	p.send(note{Kind: noteState, State: &state})
	timeout := time.After(w.timing.helperStart)
	why := ""
	for {
		select {
		case n, ok := <-p.receive():
			if !ok {
				ended := p.end()
				if why == "" {
					why = "it ended at once: " + ended
				}
				return nil, errors.New(why)
			}
			switch n.Kind {
			case noteReady:
				return p, nil
			case noteFailed:
				why = n.Why
			}
			continue
		case <-ctx.Done():
			err = ctx.Err()
		case <-timeout:
			err = fmt.Errorf("it was not registered within %s", w.timing.helperStart)
		}
		p.kill()
		p.end()
		return nil, err
	}
}

// dismiss stops the helper as this worker is stopped and waits for it to end,
// after now only for a while.
func (w *Worker) dismiss(p *Peer, now <-chan struct{}) {
	p.send(note{Kind: noteStop})
	var limit <-chan time.Time
	for {
		select {
		case _, ok := <-p.receive():
			if !ok {
				p.end()
				w.peer.Store(nil)
				return
			}
		case <-now:
			p.send(note{Kind: noteNow})
			now, limit = nil, time.After(4*w.timing.killAfter)
		case <-limit:
			w.log.Warn("the helper does not end, it is killed", "pid", p.PID)
			p.kill()
			limit = nil
		}
	}
}

// follow runs a helper's side of the notes: a stop, also because the worker is
// gone, ends ctx at once, the rest goes to the loop of Run.
func (w *Worker) follow(ctx context.Context, p *Peer, stop context.CancelFunc, now chan<- struct{}) <-chan note {
	out := make(chan note, 64)
	// The registration names the worker anew meanwhile.
	log, stopped := w.log, ctx.Done()
	go func() {
		var once sync.Once
		for n := range p.receive() {
			switch n.Kind {
			case noteStop:
				stop()
			case noteNow:
				stop()
				once.Do(func() { close(now) })
			default:
				select {
				case out <- n:
				case <-stopped:
					log.Debug("note of the worker dropped, the helper stops", "kind", n.Kind)
				}
			}
		}
		stop()
	}()
	return out
}
