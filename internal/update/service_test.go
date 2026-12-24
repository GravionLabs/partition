package update

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/GravionLabs/partition/internal/restart"
)

// The test binary is also the process of a service: it has the name, the pid
// file and the state of one. FAKE_PROCESS holds the version it has and what it
// does when it is asked for the exchange, or right at its start.
const envFake = "FAKE_PROCESS"

func TestMain(m *testing.M) {
	if fake := os.Getenv(envFake); fake != "" {
		fakeProcess(fake)
		return
	}
	os.Exit(m.Run())
}

func fakeProcess(fake string) {
	// version, what it does, the binary, the pid file
	f := strings.Split(fake, ",")
	version, does, binary, pidFile := f[0], f[1], f[2], f[3]
	requests := make(chan os.Signal, 1)
	signal.Notify(requests, restart.Signal)
	check := func(err error) {
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(2)
		}
	}
	if does != "hang-at-start" {
		check(restart.Report(pidFile, restart.State{Phase: restart.PhaseRunning, Path: binary}))
		check(restart.WritePIDFile(pidFile, version))
	}
	if does != "hang-at-start" && does != "stay" {
		<-requests
		check(restart.Report(pidFile, restart.State{Phase: restart.PhaseExchanging, Path: binary}))
		if does == "crash" {
			os.Exit(1)
		}
	}
	time.Sleep(time.Minute)
}

// stand is a manager of one service and the processes it starts.
type stand struct {
	t               *testing.T
	binary, pidFile string
	// refuses makes Stop fail.
	refuses bool

	mu    sync.Mutex
	calls []string
	live  map[int]chan struct{}
}

func newStand(t *testing.T) *stand {
	t.Helper()
	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	s := &stand{t: t, binary: filepath.Join(dir, "partition"), pidFile: filepath.Join(dir, "worker.pid"), live: map[int]chan struct{}{}}
	for file, v := range map[string]string{s.binary: "1.1.0", s.binary + ".previous": "1.0.0"} {
		if err := os.WriteFile(file, []byte("#!/bin/sh\necho 'partition "+v+"'\n"), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv(restart.EnvService, "systemd:w.service")
	t.Cleanup(func() { s.kill() })
	return s
}

// start starts a process and returns its id and what is closed when it ended.
// No second one may run for the pid file.
func (s *stand) start(version, does string) (int, <-chan struct{}) {
	s.t.Helper()
	cmd := exec.Command(os.Args[0], "--pid-file", s.pidFile)
	cmd.Env = append(os.Environ(), envFake+"="+strings.Join([]string{version, does, s.binary, s.pidFile}, ","))
	cmd.Stderr = os.Stderr
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(s.live) != 0 {
		s.t.Errorf("a second process is started beside %v", s.live)
	}
	if err := cmd.Start(); err != nil {
		s.t.Error(err)
		return 0, nil
	}
	pid, ended := cmd.Process.Pid, make(chan struct{})
	s.live[pid] = ended
	go func() {
		_ = cmd.Wait()
		s.mu.Lock()
		delete(s.live, pid)
		s.mu.Unlock()
		close(ended)
	}()
	return pid, ended
}

// up starts a process of version 1.0.0 and waits for its pid file.
func (s *stand) up(does string) (int, <-chan struct{}) {
	s.t.Helper()
	pid, ended := s.start("1.0.0", does)
	for deadline := time.Now().Add(30 * time.Second); ; time.Sleep(10 * time.Millisecond) {
		if o, err := restart.Read(s.pidFile); err == nil && o.PID == pid {
			return pid, ended
		}
		if time.Now().After(deadline) {
			s.t.Fatal("no pid file")
		}
	}
}

func (s *stand) kill() {
	s.mu.Lock()
	var all []chan struct{}
	for pid, ended := range s.live {
		if p, err := os.FindProcess(pid); err == nil {
			_ = p.Kill()
		}
		all = append(all, ended)
	}
	s.mu.Unlock()
	for _, ended := range all {
		<-ended
	}
}

func (s *stand) Stop(_ context.Context, service restart.Service) error {
	s.calls = append(s.calls, "stop "+service.String())
	if s.refuses {
		return errors.New("Failed to connect to bus")
	}
	s.kill()
	return nil
}

func (s *stand) Start(_ context.Context, service restart.Service) error {
	v, err := versionOf(context.Background(), s.binary)
	if err != nil {
		return err
	}
	s.calls = append(s.calls, "start "+service.String()+" "+v)
	s.start(v, "stay")
	return nil
}

func (s *stand) rollout(out *bytes.Buffer) *Rollout {
	s.t.Helper()
	r := &Rollout{Updater: &Updater{Path: s.binary}, Target: "1.1.0", Limit: 2 * time.Second, Out: out, Manager: s}
	if err := r.Find(context.Background(), []string{s.pidFile}); err != nil {
		s.t.Fatal(err)
	}
	return r
}

// run runs the rollout; a service is never started in the terminal.
func (s *stand) run(r *Rollout) error {
	s.t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	start, err := r.Run(ctx)
	if start != nil {
		s.t.Errorf("a process to start in the terminal: %v", start.args)
	}
	return err
}

func (s *stand) want(err error, out *bytes.Buffer, version string, calls []string, says ...string) {
	s.t.Helper()
	if !slices.Equal(s.calls, calls) {
		s.t.Errorf("the manager was asked %v, want %v:\n%s", s.calls, calls, out)
	}
	if v, verr := versionOf(context.Background(), s.binary); verr != nil || v != version {
		s.t.Errorf("binary %q, %v; want %s", v, verr, version)
	}
	all := out.String()
	if err != nil {
		all += err.Error()
	}
	for _, w := range says {
		if !strings.Contains(all, w) {
			s.t.Errorf("no %q:\n%s", w, all)
		}
	}
}

var wentBack = []string{"stop systemd:w.service", "start systemd:w.service 1.0.0"}

func TestAServiceThatDoesNotComeUpGoesBackThroughItsManager(t *testing.T) {
	s := newStand(t)
	s.up("hang")
	var out bytes.Buffer
	err := s.run(s.rollout(&out))
	if err == nil {
		t.Fatal("no error")
	}
	s.want(err, &out, "1.0.0", wentBack, "did not come up as partition 1.1.0", "partition 1.0.0 is back",
		"was started on partition 1.0.0", "has partition 1.0.0")
}

// It crashed and its manager has started it again, with another id, which does
// not come up either.
func TestAServiceStartedAgainThatDoesNotComeUp(t *testing.T) {
	s := newStand(t)
	_, ended := s.up("crash")
	var out bytes.Buffer
	r := s.rollout(&out)
	r.Limit = 3 * time.Second
	go func() {
		<-ended
		s.start("1.1.0", "hang-at-start")
	}()
	err := s.run(r)
	if err == nil {
		t.Fatal("no error")
	}
	s.want(err, &out, "1.0.0", wentBack, "did not come up as partition 1.1.0")
}

func TestAServiceThatComesUpAtTheSecondTry(t *testing.T) {
	s := newStand(t)
	_, ended := s.up("crash")
	var out bytes.Buffer
	r := s.rollout(&out)
	r.Limit = 30 * time.Second
	second := make(chan int, 1)
	go func() {
		<-ended
		pid, _ := s.start("1.1.0", "stay")
		second <- pid
	}()
	err := s.run(r)
	if err != nil {
		t.Fatalf("%v:\n%s", err, &out)
	}
	s.want(err, &out, "1.1.0", nil, "process "+strconv.Itoa(<-second)+" has partition 1.1.0")
}

// The manager started it again between Find and the request.
func TestAServiceStartedAgainBeforeItWasAsked(t *testing.T) {
	s := newStand(t)
	_, ended := s.up("stay")
	var out bytes.Buffer
	r := s.rollout(&out)
	s.kill()
	<-ended
	pid, _ := s.start("1.1.0", "stay")
	for deadline := time.Now().Add(30 * time.Second); ; time.Sleep(10 * time.Millisecond) {
		if o, err := restart.Read(s.pidFile); err == nil && o.PID == pid {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("no pid file")
		}
	}
	err := s.run(r)
	if err != nil {
		t.Fatal(err)
	}
	s.want(err, &out, "1.1.0", nil, "process "+strconv.Itoa(pid)+" has partition 1.1.0 already")
}

func TestNothingIsPutBackWhenTheManagerCannotBeAsked(t *testing.T) {
	s := newStand(t)
	s.refuses = true
	s.up("hang")
	var out bytes.Buffer
	err := s.run(s.rollout(&out))
	if err == nil {
		t.Fatal("no error")
	}
	s.want(err, &out, "1.1.0", []string{"stop systemd:w.service"}, "Failed to connect to bus", "Nothing is put back or started",
		"systemctl --user stop w.service", "partition update --back", "systemctl --user start w.service")
}

func TestAServiceAfterAMigrationIsStoppedOnly(t *testing.T) {
	for _, refuses := range []bool{false, true} {
		s := newStand(t)
		s.refuses = refuses
		s.up("hang")
		var out bytes.Buffer
		r := s.rollout(&out)
		r.migrated = &restart.State{Migrations: []string{"store 13"}, Backup: "dump it", Config: "partition.yaml"}
		err := s.run(r)
		if err == nil {
			t.Fatal("no error")
		}
		says := []string{"the database was migrated", "dump it", "partition update --back", "w.service is stopped", "systemctl --user start w.service"}
		if refuses {
			says[3] = "w.service was not stopped"
		}
		s.want(err, &out, "1.1.0", []string{"stop systemd:w.service"}, says...)
		s.kill()
	}
}

func TestSystemManagerCommands(t *testing.T) {
	uid := strconv.Itoa(os.Getuid())
	t.Setenv("HOME", "/home/a")
	for name, tc := range map[string]struct {
		service     restart.Service
		stop, start []string
	}{
		"systemd": {restart.Service{Manager: restart.Systemd, Name: "w.service"},
			[]string{"systemctl --user stop w.service"},
			[]string{"systemctl --user reset-failed w.service", "systemctl --user start w.service"}},
		"launchd": {restart.Service{Manager: restart.Launchd, Name: "com.example.w"},
			[]string{"launchctl bootout gui/" + uid + "/com.example.w", "launchctl print gui/" + uid + "/com.example.w",
				"launchctl print gui/" + uid + "/com.example.w"},
			[]string{"launchctl bootstrap gui/" + uid + " /home/a/Library/LaunchAgents/com.example.w.plist"}},
	} {
		var ran []string
		prints := 0
		m := SystemManager{Run: func(_ context.Context, command string, args ...string) error {
			ran = append(ran, command+" "+strings.Join(args, " "))
			switch {
			case slices.Contains(args, "reset-failed"):
				return errors.New("not loaded") // of no matter
			case args[0] == "print":
				if prints++; prints > 1 {
					return errors.New("no such job")
				}
			}
			return nil
		}}
		if err := m.Stop(context.Background(), tc.service); err != nil || !slices.Equal(ran, tc.stop) {
			t.Errorf("%s stop: %v, %v", name, ran, err)
		}
		ran = nil
		if err := m.Start(context.Background(), tc.service); err != nil || !slices.Equal(ran, tc.start) {
			t.Errorf("%s start: %v, %v", name, ran, err)
		}
	}
}

func TestSystemManagerSaysWhy(t *testing.T) {
	err := SystemManager{}.run(context.Background(), "sh", "-c", "echo no bus >&2; exit 1")
	if err == nil || !strings.Contains(err.Error(), "no bus") {
		t.Errorf("%v", err)
	}
}
