package docs_test

import (
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"unicode/utf8"
)

const (
	// agentsLimit is the most characters of the AGENTS.md of the root, which
	// every session reads, nestedLimit that of one in a folder, which a session
	// reads that works there. Neither is raised.
	agentsLimit = 8000
	nestedLimit = 2000
	// agentsRefs held files a line of AGENTS.md sent a session to. Few sessions
	// read them, so there are none: what holds for a folder is in its AGENTS.md.
	agentsRefs = "agents-md-refs"
)

// agentsFaults returns what is wrong with the AGENTS.md files, which are given
// by their path from the root of the repository, and with reference files.
func agentsFaults(files map[string]string, references bool) []string {
	var out []string
	for path, text := range files {
		limit := nestedLimit
		if path == "AGENTS.md" {
			limit = agentsLimit
		}
		if n := utf8.RuneCountInString(text); n > limit {
			out = append(out, fmt.Sprintf("%s has %d characters, at most %d: remove what the code or a check says", path, n, limit))
		}
	}
	if references {
		out = append(out, "docs/"+agentsRefs+" exists: put what holds for a folder into the AGENTS.md of that folder and remove the rest")
	}
	slices.Sort(out)
	return out
}

func TestEveryAgentsFileStaysSmall(t *testing.T) {
	t.Parallel()
	files := map[string]string{}
	err := filepath.WalkDir("..", func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if entry.IsDir() && slices.Contains([]string{".git", ".claude", "node_modules", "testdata"}, entry.Name()) {
			return filepath.SkipDir
		}
		if entry.IsDir() || entry.Name() != "AGENTS.md" {
			return nil
		}
		text := read(t, path)
		name := filepath.ToSlash(strings.TrimPrefix(path, ".."+string(filepath.Separator)))
		files[name] = text
		for _, link := range deadLinks(t, path, text) {
			t.Errorf("%s: the link %s leads nowhere", name, link)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := files["AGENTS.md"]; !ok {
		t.Fatal("no AGENTS.md at the root")
	}
	_, err = os.Stat(agentsRefs)
	for _, fault := range agentsFaults(files, err == nil) {
		t.Error(fault)
	}
}

func TestAgentsFaults(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]struct {
		files      map[string]string
		references bool
		want       []string
	}{
		"at the limits":   {map[string]string{"AGENTS.md": strings.Repeat("é", agentsLimit), "web/AGENTS.md": strings.Repeat("é", nestedLimit)}, false, nil},
		"the root":        {map[string]string{"AGENTS.md": strings.Repeat("é", agentsLimit+1)}, false, []string{"AGENTS.md has 8001 characters"}},
		"one in a folder": {map[string]string{"AGENTS.md": "a", "web/AGENTS.md": strings.Repeat("é", nestedLimit+1)}, false, []string{"web/AGENTS.md has 2001 characters"}},
		"reference files": {map[string]string{"AGENTS.md": "a"}, true, []string{"docs/agents-md-refs exists"}},
	} {
		got := agentsFaults(c.files, c.references)
		if !slices.EqualFunc(got, c.want, strings.HasPrefix) {
			t.Errorf("%s: got %q, want %q", name, got, c.want)
		}
	}
}
