package worker

// The worker says with its registration how many kept worktrees it has, how
// much disk they use and of which job and lease each is. It counts them beside its other work and takes no lock of
// a clone, so a slow count holds up nothing.

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/GravionLabs/partition/internal/protocol"
)

// keptFigures are the kept worktrees of one count.
type keptFigures struct {
	worktrees int
	bytes     int64
	// leases name them, at most protocol.MaxKeptReported.
	leases []protocol.KeptLease
}

func (f keptFigures) equal(o keptFigures) bool {
	return f.worktrees == o.worktrees && f.bytes == o.bytes && slices.Equal(f.leases, o.leases)
}

// add counts one kept worktree and names it while there is room: a
// registration that names more is refused.
func (f *keptFigures) add(name string, bytes int64) {
	f.worktrees++
	f.bytes += bytes
	// The name is job-<n>-lease-<n>, as keptWorktreePattern holds it.
	job, lease, found := strings.Cut(name, "-lease-")
	if found && len(f.leases) < protocol.MaxKeptReported {
		f.leases = append(f.leases, protocol.KeptLease{Job: job, Lease: "lease-" + lease})
	}
}

// keptReport holds the figures of the last count.
type keptReport struct {
	mu sync.Mutex
	// last is nil before the first count and after a failed one.
	last *keptFigures
	// again asks for another count.
	again chan struct{}
	// orders are the removals the dispatcher named last.
	orders protocol.KeptOrders
	// unreported are the results of removals the dispatcher has not taken.
	unreported []protocol.KeptResult
}

func newKeptReport() *keptReport { return &keptReport{again: make(chan struct{}, 1)} }

// figures returns a copy of those of the last count.
func (k *keptReport) figures() *keptFigures {
	k.mu.Lock()
	defer k.mu.Unlock()
	if k.last == nil {
		return nil
	}
	f := *k.last
	return &f
}

// take stores f and reports whether it differs from the figures before.
func (k *keptReport) take(f *keptFigures) bool {
	k.mu.Lock()
	defer k.mu.Unlock()
	same := k.last == nil && f == nil || k.last != nil && f != nil && k.last.equal(*f)
	k.last = f
	return !same
}

func (w *Worker) recountKept() { signalOn(w.kept.again) }

// startCounting counts once after ready is closed, then whenever it is asked to.
// The returned function ends it and waits for a count that runs.
func (w *Worker) startCounting(ctx context.Context, ready <-chan struct{}) (stop func()) {
	ctx, cancel := context.WithCancel(ctx)
	var counting sync.WaitGroup
	counting.Go(func() {
		select {
		case <-ctx.Done():
			return
		case <-ready:
		}
		for {
			w.removeOrdered(ctx)
			w.countAndTell(ctx)
			var tick <-chan time.Time
			if w.timing.recount > 0 {
				tick = time.After(w.timing.recount)
			}
			select {
			case <-ctx.Done():
				return
			case <-w.kept.again:
			case <-tick:
			}
		}
	})
	return func() {
		cancel()
		counting.Wait()
	}
}

// countAndTell counts and has the worker register again when the figures
// changed.
func (w *Worker) countAndTell(ctx context.Context) {
	found, err := w.countKept(ctx)
	// A count that was ended says nothing.
	if ctx.Err() != nil {
		return
	}
	next := &found
	if err != nil {
		w.log.Warn("kept worktrees not counted", "error", err)
		next = nil
	}
	if w.kept.take(next) {
		signalOn(w.settings.changed)
	}
}

// countKept counts the kept worktrees and adds up their files. One that
// disappears meanwhile is left out.
func (w *Worker) countKept(ctx context.Context) (keptFigures, error) {
	var out keptFigures
	r := &repositories{git: w.repos.git, timeout: w.repos.timeout, log: w.log}
	all, err := r.listKept(ctx, w.config, false)
	if err != nil {
		return out, err
	}
	for _, k := range all {
		if k.Worktree == nil || k.pending {
			continue
		}
		bytes := w.measure(ctx, k.Worktree.Path)
		switch _, err := os.Stat(k.Worktree.Path); {
		case errors.Is(err, fs.ErrNotExist):
			continue
		case err != nil:
			return out, err
		}
		out.add(k.Name, bytes)
	}
	return out, nil
}
