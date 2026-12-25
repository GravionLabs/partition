package mcp

import (
	"os"
	"regexp"
	"slices"
	"testing"
)

// TestReferenceListsTheTools compares docs/mcp-tools.md with the registered
// tools, also whether each reads or writes.
func TestReferenceListsTheTools(t *testing.T) {
	t.Parallel()
	data, err := os.ReadFile("../../docs/mcp-tools.md")
	if err != nil {
		t.Fatal(err)
	}
	var documented []string
	for _, m := range regexp.MustCompile("(?m)^\\| `([a-z_]+)` \\| (read|write) \\| [^|]+ \\| [^|]+ \\|$").FindAllStringSubmatch(string(data), -1) {
		documented = append(documented, m[1]+" "+m[2])
	}
	var registered []string
	// Only a signed-in person has the tools that write; New does not ask them.
	for _, tool := range New(Options{Person: struct{ Person }{}}).tools {
		kind := "write"
		if tool.Annotations["readOnlyHint"] == true {
			kind = "read"
		}
		registered = append(registered, tool.Name+" "+kind)
	}
	slices.Sort(documented)
	slices.Sort(registered)
	if !slices.Equal(documented, registered) {
		t.Errorf("docs/mcp-tools.md lists %v, registered are %v", documented, registered)
	}
}
