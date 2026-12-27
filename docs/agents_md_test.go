package docs_test

import (
	"fmt"
	"slices"
	"strings"
	"testing"
	"unicode/utf8"
)

const (
	agentsFile = "../AGENTS.md"
	agentsRefs = "agents-md-refs"
	// agentsLimit is the most characters of a file every session, or every
	// session with its kind of change, reads. It is not raised.
	agentsLimit = 8000
)

// agentsFaults returns what is wrong with AGENTS.md and its reference files,
// which are given by their path from the root of the repository.
func agentsFaults(agents string, refs map[string]string) []string {
	var out []string
	size := func(path, text, fix string) {
		if n := utf8.RuneCountInString(text); n > agentsLimit {
			out = append(out, fmt.Sprintf("%s has %d characters, at most %d: %s", path, n, agentsLimit, fix))
		}
	}
	size("AGENTS.md", agents, "remove what the code or a check says, or move what only some tasks need to docs/"+agentsRefs+"/<topic>.md")
	for path, text := range refs {
		size(path, text, "split it by topic")
		if !slices.ContainsFunc(strings.Split(agents, "\n"), func(line string) bool {
			return strings.HasPrefix(line, "- Before ") && strings.Contains(line, "]("+path+")")
		}) {
			out = append(out, fmt.Sprintf(`AGENTS.md does not say when to read %s: add a line "- Before <change>, read [...](%s)."`, path, path))
		}
	}
	slices.Sort(out)
	return out
}

func TestAgentsFileStaysSmallAndNamesItsReferences(t *testing.T) {
	t.Parallel()
	refs := map[string]string{}
	for _, path := range filesBelow(t, agentsRefs) {
		refs["docs/"+path] = read(t, path)
	}
	agents := read(t, agentsFile)
	for _, fault := range agentsFaults(agents, refs) {
		t.Error(fault)
	}
	for _, link := range deadLinks(t, agentsFile, agents) {
		t.Errorf("AGENTS.md: the link %s leads nowhere", link)
	}
}

func TestAgentsFaults(t *testing.T) {
	t.Parallel()
	const ref = "docs/agents-md-refs/a.md"
	named := "- Before changing a, read [a](" + ref + ").\n"
	full := named + strings.Repeat("é", agentsLimit-len(named))
	for name, c := range map[string]struct {
		agents, ref string
		want        []string
	}{
		"at the limit":     {full, "a", nil},
		"over the limit":   {full + "é", "a", []string{"AGENTS.md has 8001 characters"}},
		"a long reference": {named, strings.Repeat("a", agentsLimit+1), []string{ref + " has 8001 characters"}},
		"not named":        {"a\n", "a", []string{"AGENTS.md does not say when to read " + ref}},
		"no condition":     {"See [a](" + ref + ").\n", "a", []string{"AGENTS.md does not say when to read " + ref}},
	} {
		got := agentsFaults(c.agents, map[string]string{ref: c.ref})
		if !slices.EqualFunc(got, c.want, strings.HasPrefix) {
			t.Errorf("%s: got %q, want %q", name, got, c.want)
		}
	}
}
