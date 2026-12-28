package update

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"

	"github.com/GravionLabs/partition/internal/restart"
)

// maxTried is how many versions a file of tried ones keeps.
const maxTried = 20

// Attempt is one exchange of a worker for a version the dispatcher asked for.
// It is written before the worker is asked, so that no end of a process lets
// the version be tried again and again.
type Attempt struct {
	Version string `json:"version"`
	// PID is the process that watches the exchange, 0 before it runs.
	PID int `json:"pid,omitempty"`
	// Reason is why the worker is not that version, empty while that is open.
	Reason string `json:"reason,omitempty"`
}

// Open reports whether the process that watches the exchange still runs.
func (a Attempt) Open() bool {
	return a.Reason == "" && a.PID > 1 && a.PID != os.Getpid() && restart.Running(a.PID)
}

// Why is why the version is not tried again.
func (a Attempt) Why() string {
	if a.Reason != "" {
		return a.Reason
	}
	return fmt.Sprintf("partition %s was tried here before and the worker went back; it is not tried again by itself", a.Version)
}

// Tried is the file with the attempts of one worker, the last one at the end.
type Tried string

// Read returns the attempts; without a file there are none.
func (t Tried) Read() ([]Attempt, error) {
	data, err := os.ReadFile(string(t))
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("the versions tried before: %w", err)
	}
	var attempts []Attempt
	if err := json.Unmarshal(data, &attempts); err != nil {
		return nil, fmt.Errorf("the versions tried before, %s: %w", t, err)
	}
	return attempts, nil
}

// Put writes an attempt in the place of the one of the same version, as the
// last one.
func (t Tried) Put(a Attempt) error {
	return t.change(a.Version, &a)
}

// Forget takes a version out, so that it can be tried again.
func (t Tried) Forget(version string) error { return t.change(version, nil) }

func (t Tried) change(version string, next *Attempt) error {
	attempts, err := t.Read()
	if err != nil {
		return err
	}
	var kept []Attempt
	for _, a := range attempts {
		if a.Version != version {
			kept = append(kept, a)
		}
	}
	if next != nil {
		kept = append(kept, *next)
	}
	data, err := json.Marshal(kept[max(len(kept)-maxTried, 0):])
	if err != nil {
		return err
	}
	// Renamed into place, so a reader never sees half of it. CreateTemp makes
	// it with mode 0600.
	f, err := os.CreateTemp(filepath.Dir(string(t)), ".partition-tried-*")
	if err != nil {
		return fmt.Errorf("the versions tried before: %w", err)
	}
	defer func() { _ = os.Remove(f.Name()) }()
	_, err = f.Write(data)
	if err := errors.Join(err, f.Sync(), f.Close()); err != nil {
		return fmt.Errorf("the versions tried before: %w", err)
	}
	if err := os.Rename(f.Name(), string(t)); err != nil {
		return fmt.Errorf("the versions tried before: %w", err)
	}
	return nil
}
