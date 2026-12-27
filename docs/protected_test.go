package docs_test

import (
	"os"
	"strings"
	"testing"
)

// TestTheProtectedFilesAreThere finds a file of the list of ADR 0009 that was
// moved or renamed. internal/dispatcher holds the names to the list itself.
func TestTheProtectedFilesAreThere(t *testing.T) {
	t.Parallel()
	names := strings.Fields(read(t, "../internal/dispatcher/testdata/protected-files.txt"))
	if len(names) < 50 {
		t.Fatalf("only %d files are named", len(names))
	}
	for _, name := range names {
		if _, err := os.Stat("../" + name); err != nil {
			t.Errorf("%v: when it moved, put its new name into internal/dispatcher/protected.go and testdata/protected-files.txt there", err)
		}
	}
}
