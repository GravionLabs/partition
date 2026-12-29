package update

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"syscall"
	"time"
)

// ErrRunning says that another update of the same installation goes on.
var ErrRunning = errors.New("another update of this installation goes on")

// lockWait is how long Lock waits: Locked holds the lock for a moment too.
const lockWait = time.Second

// lockFile opens the directory of the binary at path, which stands for the
// installation: no file is left behind, and the lock ends with the process,
// also when it becomes another one.
func lockFile(path string) (*os.File, error) {
	path, err := resolve(path)
	if err != nil {
		return nil, err
	}
	return os.Open(filepath.Dir(path))
}

// Lock keeps other updates of the binary at path away until release is called
// or the process ends or is replaced. It fails with ErrRunning while another
// one holds it.
func Lock(ctx context.Context, path string) (release func(), err error) {
	f, err := lockFile(path)
	if err != nil {
		return nil, err
	}
	for deadline := time.Now().Add(lockWait); ; {
		err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB)
		if err == nil {
			return func() { _ = f.Close() }, nil
		}
		if !errors.Is(err, syscall.EWOULDBLOCK) && !errors.Is(err, syscall.EINTR) {
			_ = f.Close()
			return nil, fmt.Errorf("locking %s: %w", f.Name(), err)
		}
		if time.Now().After(deadline) {
			_ = f.Close()
			return nil, ErrRunning
		}
		select {
		case <-ctx.Done():
			_ = f.Close()
			return nil, ctx.Err()
		case <-time.After(busyPause):
		}
	}
}

// Locked reports whether an update of the binary at path goes on.
func Locked(path string) (bool, error) {
	f, err := lockFile(path)
	if err != nil {
		return false, err
	}
	defer func() { _ = f.Close() }()
	for {
		// Shared, so that two who ask do not see each other.
		err = syscall.Flock(int(f.Fd()), syscall.LOCK_SH|syscall.LOCK_NB)
		if !errors.Is(err, syscall.EINTR) {
			break
		}
	}
	if errors.Is(err, syscall.EWOULDBLOCK) {
		return true, nil
	}
	if err != nil {
		return false, fmt.Errorf("locking %s: %w", f.Name(), err)
	}
	return false, nil
}
