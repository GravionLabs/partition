package turn

import (
	"context"
	"io"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
)

// Two accounts of a machine share the file of a turn, such as the one of the
// owner and the worker account. No second account is at hand in a test, so it is
// held to the modes that account needs: read to lock the file, write to name the
// holder in it.
func TestASecondAccountCanOpenAndLockTheFile(t *testing.T) {
	// The umask of an account that keeps others out must not decide the mode.
	old := syscall.Umask(0o077)
	t.Cleanup(func() { syscall.Umask(old) })
	path := filepath.Join(t.TempDir(), "turn.lock")
	made, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := made.Close(); err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if mode := info.Mode().Perm(); mode != 0o666 {
		t.Fatalf("the file has mode %o, want 0666: others read it to lock it and write their name", mode)
	}

	// What another account has of the file of the first one, without the write
	// right: Open and Take need to read it only.
	if err := os.Chmod(path, 0o444); err != nil {
		t.Fatal(err)
	}
	file, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = file.Close() }()
	if err := Take(context.Background(), file, HeavyTest, path, "second", io.Discard); err != nil {
		t.Fatal(err)
	}
}

// The holder of a turn keeps every other one out, whoever opened the file.
func TestATakenTurnKeepsTheOtherOneWaiting(t *testing.T) {
	t.Parallel()
	path := filepath.Join(t.TempDir(), "turn.lock")
	first, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = first.Close() }()
	if err := Take(context.Background(), first, HeavyTest, path, "first account", io.Discard); err != nil {
		t.Fatal(err)
	}
	second, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = second.Close() }()
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	err = Take(ctx, second, HeavyTest, path, "second account", io.Discard)
	if err == nil || !strings.Contains(err.Error(), "first account") {
		t.Fatalf("Take = %v, want an error that names the holder", err)
	}
}
