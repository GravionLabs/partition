package mcp

import (
	"os"
	"regexp"
	"slices"
	"testing"
)

// TestReferenceListsTheTools compares docs/mcp-tools.md with the registered
// tools.
func TestReferenceListsTheTools(t *testing.T) {
	t.Parallel()
	data, err := os.ReadFile("../../docs/mcp-tools.md")
	if err != nil {
		t.Fatal(err)
	}
	var documented []string
	for _, m := range regexp.MustCompile("(?m)^\\| `([a-z_]+)` \\| [^|]+ \\| [^|]+ \\|$").FindAllStringSubmatch(string(data), -1) {
		documented = append(documented, m[1])
	}
	var registered []string
	for _, tool := range New(Options{}).tools {
		registered = append(registered, tool.Name)
	}
	slices.Sort(documented)
	slices.Sort(registered)
	if !slices.Equal(documented, registered) {
		t.Errorf("docs/mcp-tools.md lists %v, registered are %v", documented, registered)
	}
}
