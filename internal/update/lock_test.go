package update

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func TestOneUpdateOfAnInstallationAtATime(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	path, link := filepath.Join(dir, "partition"), filepath.Join(t.TempDir(), "partition")
	if err := os.WriteFile(path, nil, 0o755); err != nil {
		t.Fatal(err)
	}
	// A link stands for the binary it leads to.
	if err := os.Symlink(path, link); err != nil {
		t.Fatal(err)
	}
	if locked, err := Locked(path); err != nil || locked {
		t.Fatalf("before an update: %v, %v", locked, err)
	}
	release, err := Lock(t.Context(), path)
	if err != nil {
		t.Fatal(err)
	}
	if locked, err := Locked(link); err != nil || !locked {
		t.Errorf("during an update: %v, %v", locked, err)
	}
	if _, err := Lock(t.Context(), link); !errors.Is(err, ErrRunning) {
		t.Errorf("a second update: %v", err)
	}
	release()
	if locked, err := Locked(path); err != nil || locked {
		t.Errorf("after an update: %v, %v", locked, err)
	}
	if files, err := os.ReadDir(dir); err != nil || len(files) != 1 {
		t.Errorf("the lock left something: %v, %v", files, err)
	}
	if _, err := Locked(filepath.Join(dir, "none")); err == nil {
		t.Error("a binary that is not there")
	}
}
