package protocol

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"testing"
)

func TestTheFilesOfAConflictAreCutAndReplaceWhatTheResultNamed(t *testing.T) {
	var many []string
	for i := range MaxConflictFiles + 10 {
		many = append(many, fmt.Sprintf("f%03d", i))
	}
	named := append([]string{"", "a", "a", strings.Repeat("x", MaxConflictFileName+1)}, many...)
	got := ConflictFilesOf(WithConflictFiles(json.RawMessage(`{"branch":"b","conflict_files":["told"]}`), named))
	if len(got) != MaxConflictFiles || got[0] != "a" || got[1] != "f000" || slices.Contains(got, "told") {
		t.Errorf("files %v", got)
	}
	for in, want := range map[string]string{
		`{"branch":"b","conflict_files":["told"]}`: `{"branch":"b"}`,
		`{"branch":"b","conflict_files":"text"}`:   `{"branch":"b"}`,
		`{"head_commit":"c","branch":"b"}`:         `{"head_commit":"c","branch":"b"}`,
		`null`:                                     `null`,
	} {
		if out := string(WithConflictFiles(json.RawMessage(in), nil)); out != want {
			t.Errorf("%s gave %s, want %s", in, out, want)
		}
	}
}

func TestAResultNeedsNoConflictFiles(t *testing.T) {
	const commit = "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
	for schema, results := range map[string][]string{
		ResultCommits: {
			`{"branch":"b","head_commit":"` + commit + `"}`,
			`{"branch":"b","head_commit":"` + commit + `","conflict_files":["docs/running.md"]}`,
		},
		ResultPullRequest: {
			`{"number":1,"head_commit":"` + commit + `"}`,
			`{"number":1,"head_commit":"` + commit + `","conflict_files":["docs/running.md"]}`,
		},
	} {
		for _, result := range results {
			if err := ValidateResult(schema, []byte(result)); err != nil {
				t.Errorf("%s %s: %v", schema, result, err)
			}
		}
	}
}
