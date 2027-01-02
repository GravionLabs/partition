package github

import (
	"context"
	"encoding/json"
	"net/http"
	"slices"
	"strings"
	"testing"
)

// Guards #1455: each read of the milestones compared every merge of a pull
// request into another branch with the base and the default branch again, 571
// calls in ten minutes.
func TestAMergeABranchHoldsIsNotComparedAgain(t *testing.T) {
	const base = "release/next"
	onBase, onDefault, nowhere := strings.Repeat("1", 40), strings.Repeat("2", 40), strings.Repeat("3", 40)
	var sources []m
	for i, sha := range []string{onBase, onDefault, nowhere} {
		sources = append(sources, m{"source": m{"number": 10 + i, "title": "x", "state": "MERGED", "merged": true,
			"body": "Closes #2", "baseRefName": "some/other-branch", "mergeCommit": m{"oid": sha},
			"repository": m{"nameWithOwner": repo}, "headRepository": m{"nameWithOwner": repo}}})
	}
	node := issueNode(2, "[PBI] two", "CLOSED", "COMPLETED", 0)
	node["timelineItems"] = m{"pageInfo": m{}, "nodes": sources}
	f := newFake(t)
	f.milestoneAnswers(connection(1, node), nil)
	queries := f.override
	holds := map[string]bool{onBase + "..." + base: true, onDefault + "...main": true}
	var compared []string
	f.override = func(w http.ResponseWriter, r *http.Request) bool {
		if strings.HasSuffix(r.URL.Path, "/repos/"+repo) {
			_ = json.NewEncoder(w).Encode(m{"default_branch": "main"})
			return true
		}
		_, pair, ok := strings.Cut(r.URL.Path, "/compare/")
		if !ok {
			return queries(w, r)
		}
		compared = append(compared, pair)
		status := "diverged"
		if holds[pair] {
			status = "ahead"
		}
		_ = json.NewEncoder(w).Encode(m{"status": status})
		return true
	}
	releases := NewReleases(checksOf(newAppClient(t, f)))
	read := func(merges, asked []string) {
		t.Helper()
		compared = nil
		got, err := releases.Milestones(context.Background(), repo, base)
		if err != nil || len(got) != 1 || len(got[0].Issues) != 1 || !slices.Equal(got[0].Issues[0].Merges, merges) {
			t.Errorf("read %+v, %v; want the merges %q", got, err, merges)
		}
		if !slices.Equal(compared, asked) {
			t.Errorf("compared %q, want %q", compared, asked)
		}
	}
	read([]string{onBase, onDefault}, []string{
		onBase + "..." + base, onDefault + "..." + base, onDefault + "...main", nowhere + "..." + base, nowhere + "...main"})
	read([]string{onBase, onDefault}, []string{nowhere + "..." + base, nowhere + "...main"})
	holds[nowhere+"..."+base] = true
	read([]string{onBase, onDefault, nowhere}, []string{nowhere + "..." + base})
	read([]string{onBase, onDefault, nowhere}, nil)
}
