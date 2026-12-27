package main

import (
	"os"
	"path/filepath"
	"testing"
)

func TestRender(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	if err := render(dir); err != nil {
		t.Fatal(err)
	}
	for path, executable := range map[string]bool{
		".github/workflows/candidate.yml": false, ".github/workflows/release.yml": false,
		".github/workflows/ci.yml": false, "scripts/candidate.sh": true, "cmd/product/main.go": false,
	} {
		info, err := os.Stat(filepath.Join(dir, path))
		if err != nil || (info.Mode()&0o100 != 0) != executable {
			t.Errorf("%s: %v %v", path, info, err)
		}
	}
	// A folder that cannot be made is an error.
	file := filepath.Join(dir, "README.md")
	if err := render(file); err == nil {
		t.Error("rendered into a file")
	}
}
