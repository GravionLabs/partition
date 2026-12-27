// Package turn lets the heavy tests of deploy (the demo, the image, the
// pictures) and the runs of the gate, scripts/verify.sh, run one at a time on a
// machine, each in a turn of its own. A turn is a lock of the kernel on one
// file, so it is free again when its holder ends, also when it dies.
package turn

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"strings"
	"syscall"
	"time"
)

// The two turns, as the messages of Take name them.
const (
	HeavyTest = "a heavy test of deploy"
	Gate      = "the gate"
)

// Path is the file the turn of the heavy tests is a lock on: one for the machine, whatever user or
// temporary directory a session has. PARTITION_TURN_FILE names another one, for
// tests. screenshots.sh has the same default. The file of the turn of the gate
// is another one, which verify.sh names.
func Path() string {
	if path := os.Getenv("PARTITION_TURN_FILE"); path != "" {
		return path
	}
	return "/tmp/partition-deploy.lock"
}

// Open opens the file of the turn, and makes it for every user of the machine
// when it is missing.
func Open(path string) (*os.File, error) {
	// Without O_CREATE: Linux refuses it on a file of another user in /tmp.
	file, err := os.OpenFile(path, os.O_RDONLY|syscall.O_NOFOLLOW, 0)
	if !errors.Is(err, fs.ErrNotExist) {
		return file, err
	}
	made, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o666)
	switch {
	case errors.Is(err, fs.ErrExist):
	case err != nil:
		return nil, err
	default:
		// The umask of this process must not keep others out.
		err = errors.Join(made.Chmod(0o666), made.Close())
		if err != nil {
			return nil, err
		}
	}
	return os.OpenFile(path, os.O_RDONLY|syscall.O_NOFOLLOW, 0)
}

// How often a waiting process looks again, and says again what it waits for.
const (
	look   = 200 * time.Millisecond
	remind = 5 * time.Minute
)

// Take waits until file, opened from path, has the turn of of (HeavyTest or
// Gate), and writes holder into it for those who wait. While it waits it says on
// say which turn it waits for and who holds it. When ctx ends
// first, the error names the holder. The turn lasts until file and every
// descriptor that shares it are closed.
func Take(ctx context.Context, file *os.File, of, path, holder string, say io.Writer) error {
	var said time.Time
	for {
		err := syscall.Flock(int(file.Fd()), syscall.LOCK_EX|syscall.LOCK_NB)
		if err == nil {
			break
		}
		if !errors.Is(err, syscall.EWOULDBLOCK) && !errors.Is(err, syscall.EINTR) {
			return fmt.Errorf("lock %s: %w", path, err)
		}
		if time.Since(said) >= remind {
			said = time.Now()
			fmt.Fprintf(say, "waiting for the turn of %s (%s), held by %s\n", of, path, holderOf(path))
		}
		select {
		case <-ctx.Done():
			return fmt.Errorf("gave up waiting for the turn of %s (%s), held by %s", of, path, holderOf(path))
		case <-time.After(look):
		}
	}
	// The name only helps who waits: the turn is taken without it too.
	if out, err := os.OpenFile(path, os.O_WRONLY|os.O_TRUNC|syscall.O_NOFOLLOW, 0); err == nil {
		fmt.Fprintf(out, "%s, since %s\n", holder, time.Now().UTC().Format(time.RFC3339))
		out.Close()
	}
	return nil
}

// holderOf reads who has the turn. Another user may have written the file, so
// only a short line of printable text is passed on.
func holderOf(path string) string {
	file, err := os.OpenFile(path, os.O_RDONLY|syscall.O_NOFOLLOW, 0)
	if err != nil {
		return "an unknown process"
	}
	defer file.Close()
	text, _ := io.ReadAll(io.LimitReader(file, 500))
	line, _, _ := strings.Cut(string(text), "\n")
	line = strings.Map(func(r rune) rune {
		if r < ' ' || r == 0x7f {
			return -1
		}
		return r
	}, line)
	if line == "" {
		return "an unknown process"
	}
	return line
}
