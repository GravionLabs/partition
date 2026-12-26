package restart

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"time"
)

// The phases a process reports beside its pid file.
const (
	// PhaseRunning is written when the process is up.
	PhaseRunning = "running"
	// PhaseWaiting is a worker that waits for its sessions before it goes on.
	PhaseWaiting = "waiting"
	// PhaseMigrating is a dispatcher that backs up and migrates.
	PhaseMigrating = "migrating"
	// PhaseExchanging is written right before the exec.
	PhaseExchanging = "exchanging"
	// PhaseRefused is a process that was asked and goes on as before.
	PhaseRefused = "refused"
)

const maxState = 64 << 10

// State is what a process with a pid file says about itself beside that file,
// for partition update --restart. It holds no environment and no secret.
type State struct {
	PID int `json:"pid"`
	// At is when it was written, in Unix nanoseconds.
	At    int64  `json:"at"`
	Phase string `json:"phase"`
	// Sessions are those a worker waits for.
	Sessions int `json:"sessions,omitempty"`
	// NewWork is the version that takes new jobs while a worker waits, empty
	// when none does.
	NewWork string `json:"new_work,omitempty"`
	Why     string `json:"why,omitempty"`
	// Migrations are those an exchange applies or applied; Backup is the
	// command that ran before and Config the file it is in.
	Migrations []string `json:"migrations,omitempty"`
	Backup     string   `json:"backup,omitempty"`
	Config     string   `json:"config,omitempty"`
	// RunsOn is the version before the exchange when it runs on the schema with
	// these migrations, all marked compatible with it; empty when it does not or that
	// is not known.
	RunsOn string `json:"runs_on,omitempty"`
	// Service is that of EnvService, empty for a process started by hand.
	Service string `json:"service,omitempty"`
	// Path, Dir and Args are how the process was started.
	Path string   `json:"path"`
	Dir  string   `json:"dir"`
	Args []string `json:"args"`
}

func statePath(pidFile string) string { return pidFile + ".state" }

// ReadState returns what the process of a pid file last said.
func ReadState(pidFile string) (State, error) {
	f, err := os.Open(statePath(pidFile))
	if err != nil {
		return State{}, err
	}
	defer f.Close()
	var s State
	if err := json.NewDecoder(io.LimitReader(f, maxState)).Decode(&s); err != nil {
		return State{}, fmt.Errorf("%s: %w", statePath(pidFile), err)
	}
	return s, nil
}

// Report writes s as the state of this process, mode 0600, with its id, the
// time, the directory and the arguments filled in. s.Path is the binary the
// process was started from. A running process keeps the migrations of the
// exchange that brought it up, also one its service manager started after the
// process of the exchange ended.
func Report(pidFile string, s State) error {
	s.PID, s.At, s.Args, s.Service = os.Getpid(), time.Now().UnixNano(), os.Args, os.Getenv(EnvService)
	var err error
	if s.Dir, err = os.Getwd(); err != nil {
		return fmt.Errorf("state: %w", err)
	}
	if s.Phase == PhaseRunning {
		before, err := ReadState(pidFile)
		exchanged := before.PID == s.PID && before.Phase == PhaseExchanging
		// A migrating one that ended may have migrated, and only a process
		// that needs no migration comes up after it.
		restarted := s.Service != "" && before.Service == s.Service && before.PID != s.PID &&
			(before.Phase == PhaseExchanging || before.Phase == PhaseMigrating)
		if err == nil && (exchanged || restarted) {
			s.Migrations, s.Backup, s.Config, s.RunsOn = before.Migrations, before.Backup, before.Config, before.RunsOn
		}
	}
	data, err := json.Marshal(s)
	if err != nil {
		return fmt.Errorf("state: %w", err)
	}
	path := statePath(pidFile)
	// Renamed into place, so a reader never sees half of it. CreateTemp makes
	// it with mode 0600.
	f, err := os.CreateTemp(filepath.Dir(path), ".partition-state-*")
	if err != nil {
		return fmt.Errorf("state: %w", err)
	}
	defer os.Remove(f.Name())
	_, err = f.Write(data)
	if err := errors.Join(err, f.Close()); err != nil {
		return fmt.Errorf("state: %w", err)
	}
	if err := os.Rename(f.Name(), path); err != nil {
		return fmt.Errorf("state: %w", err)
	}
	return nil
}

// removeState removes the state of a process that stops while it is up. One of
// an exchange stays: partition update reads it when the new version fails.
func removeState(pidFile string) error {
	s, err := ReadState(pidFile)
	if err != nil || s.PID != os.Getpid() || s.Phase != PhaseRunning {
		return nil
	}
	if err := os.Remove(statePath(pidFile)); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	return nil
}
