package config

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

func writeSet(t *testing.T, content string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "set.yaml")
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

func replayIssues(n int) string {
	var out strings.Builder
	for i := 1; i <= n; i++ {
		out.WriteString("  - {number: " + strconv.Itoa(i) + ", commit: " + strings.Repeat("a", 40) + "}\n")
	}
	return out.String()
}

func TestAReplaySetIsRead(t *testing.T) {
	t.Parallel()
	// A commit of digits only is a number to YAML.
	digits := strings.Repeat("1", 40)
	set, err := LoadReplaySet(writeSet(t, "name: first\nrepository: acme/shop\nissues:\n"+
		"  - number: 3\n    commit: "+digits+"\n  - number: 4\n    commit: "+strings.Repeat("Ab", 20)+"\n"))
	if err != nil || set.Name != "first" || set.Repository != "acme/shop" || len(set.Issues) != 2 ||
		set.Issues[0] != (ReplayIssue{Number: 3, Commit: digits}) {
		t.Fatalf("%+v %v", set, err)
	}
	for _, n := range []int{1, MaxReplayIssues} {
		if _, err := LoadReplaySet(writeSet(t, "name: s\nrepository: acme/shop\nissues:\n"+replayIssues(n))); err != nil {
			t.Errorf("%d issues: %v", n, err)
		}
	}
}

func TestAReplaySetIsRefusedWithThePlace(t *testing.T) {
	t.Parallel()
	const head = "name: s\nrepository: acme/shop\nissues:\n"
	full := strings.Repeat("a", 40)
	one := "  - {number: 1, commit: " + full + "}\n"
	for content, want := range map[string]string{
		"":                                       "name: is required",
		"repository: acme/shop\nissues:\n" + one: "name: is required",
		"name: s\nrepository: shop\nissues:\n" + one:               "repository: \"shop\" is not a repository",
		"name: s\nrepository: acme/shop\n":                         "issues: names 0, not 1 to 20",
		head + replayIssues(21):                                    "issues: names 21",
		head + one + "extra: 1\n":                                  "line 5: field extra not found",
		head + "  - number: 1\n    start: x\n":                     "line 5: field start not found",
		head + "  - {number: 1, commit: abc1234}\n":                "issues[0].commit (line 4): \"abc1234\" is not a full commit id",
		head + one + "  - number: 2\n":                             "issues[1].commit (line 5)",
		head + one + "  - {number: 1, commit: " + full + "}\n":     "issues[1].number (line 5): issue 1 is named twice",
		head + "  - {commit: " + full + "}\n":                      "issues[0].number (line 4): is required",
		head + one + "---\n" + head + one:                          "more than one YAML document",
		"name: s\nname: t\nrepository: acme/shop\nissues:\n" + one: "line 2",
	} {
		path := writeSet(t, content)
		_, err := LoadReplaySet(path)
		if err == nil || !strings.Contains(err.Error(), want) || !strings.Contains(err.Error(), path) {
			t.Errorf("%q: %v, want %q", content, err, want)
		}
	}
	if _, err := LoadReplaySet(filepath.Join(t.TempDir(), "none.yaml")); err == nil {
		t.Error("a missing file is read")
	}
}
