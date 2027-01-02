package github

import (
	"context"
	"strings"
	"testing"

	"github.com/GravionLabs/partition/internal/events"
	"github.com/GravionLabs/partition/internal/flow"
)

var syncOf12 = flow.SyncMerge{Base: "release/next", Branch: "partition/sync-3-a-b",
	Release: strings.Repeat("d", 40), Default: strings.Repeat("e", 40)}

// syncFake serves pull request 12 of a sync with its files, both heads
// contained, and the workflow folders at its head and at the default branch,
// each entry as path to mode and blob.
func syncFake(t *testing.T, changed []m, head, theirs map[string][2]string) *fake {
	t.Helper()
	f := newFake(t)
	files(f, changed)
	f.set("/pulls/12", m{"base": m{"ref": syncOf12.Base},
		"head": m{"ref": syncOf12.Branch, "sha": sha1, "repo": m{"full_name": repo}}})
	for _, commit := range []string{syncOf12.Release, syncOf12.Default} {
		f.set("/compare/"+commit+"..."+sha1+"?per_page=1", m{"status": "ahead"})
	}
	for commit, entries := range map[string]map[string][2]string{sha1: head, syncOf12.Default: theirs} {
		id := commit[:1]
		f.set("/git/trees/"+commit, m{"tree": []m{{"path": ".github", "type": "tree", "sha": "gh" + id}}})
		f.set("/git/trees/gh"+id, m{"tree": []m{{"path": "workflows", "type": "tree", "sha": "wf" + id}}})
		list := []m{}
		for path, e := range entries {
			list = append(list, m{"path": path, "mode": e[0], "type": "blob", "sha": e[1]})
		}
		f.set("/git/trees/wf"+id+"?recursive=1", m{"tree": list})
	}
	return f
}

func syncNeedsPerson(t *testing.T, f *fake, changed int) (string, string, error) {
	t.Helper()
	return pullsOf(newAppClient(t, f)).SyncNeedsPerson(context.Background(), repo, 12,
		events.PullState{Head: sha1, ChangedFiles: changed}, syncOf12)
}

func TestASyncMergesOnlyWorkflowFilesOfTheDefaultBranch(t *testing.T) {
	const ci = ".github/workflows/ci.yml"
	blob := func(sha string) [2]string { return [2]string{"100644", sha} }
	one := map[string][2]string{"ci.yml": blob("1")}
	other := map[string][2]string{"ci.yml": blob("2")}
	cases := []struct {
		name         string
		files        []m
		head, theirs map[string][2]string
		// refused is a path the reason names, empty when it may be merged.
		refused string
	}{
		{"changed, as there", []m{file("modified", ci, "", sha1)}, one, one, ""},
		{"added, as there", []m{file("added", ci, "", sha1)}, one, one, ""},
		{"removed, as there", []m{file("removed", ci, "", sha1)}, nil, nil, ""},
		{"renamed, as there", []m{file("renamed", ".github/workflows/b.yml", ci, sha1)},
			map[string][2]string{"b.yml": blob("1")}, map[string][2]string{"b.yml": blob("1")}, ""},
		{"changed otherwise", []m{file("modified", ci, "", sha1)}, other, one, ci},
		{"added, not there", []m{file("added", ci, "", sha1)}, one, nil, ci},
		{"removed, still there", []m{file("removed", ci, "", sha1)}, nil, one, ci},
		{"renamed, the old name still there", []m{file("renamed", ".github/workflows/b.yml", ci, sha1)},
			map[string][2]string{"b.yml": blob("1")}, map[string][2]string{"b.yml": blob("1"), "ci.yml": blob("1")}, ci},
		{"renamed out, still there", []m{file("renamed", "docs/ci.yml", ci, sha1)}, nil, one, ci},
		{"another mode", []m{file("modified", ci, "", sha1)}, map[string][2]string{"ci.yml": {"100755", "1"}}, one, ci},
		{"a link", []m{file("modified", ci, "", sha1)}, map[string][2]string{"ci.yml": {symlinkMode, "1"}},
			map[string][2]string{"ci.yml": {symlinkMode, "1"}}, ci},
		{"one of two differs", []m{file("modified", ci, "", sha1), file("added", ".github/workflows/x.yml", "", sha1)},
			map[string][2]string{"ci.yml": blob("1"), "x.yml": blob("3")}, one, ".github/workflows/x.yml"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			f := syncFake(t, c.files, c.head, c.theirs)
			reason, why, err := syncNeedsPerson(t, f, len(c.files))
			if err != nil {
				t.Fatal(err)
			}
			if c.refused == "" {
				if reason != "" || why != "" {
					t.Errorf("refused: %q, %q", reason, why)
				}
				return
			}
			if reason != flow.RefusedWorkflowFiles || !strings.Contains(why, "`"+c.refused+"`") || !strings.Contains(why, syncOf12.Default) {
				t.Errorf("reason %q, why %q", reason, why)
			}
			// The same pull request of an item changes workflow files too.
			if files, _, err := workflowFiles(t, f, len(c.files)); err != nil || len(files) == 0 {
				t.Errorf("an item: %q, %v", files, err)
			}
		})
	}
}

// The rule is that of a sync alone: what it merges, an item does not.
func TestAnItemChangesWorkflowFilesOfTheDefaultBranchToo(t *testing.T) {
	same := map[string][2]string{"ci.yml": {"100644", "1"}}
	f := syncFake(t, []m{file("modified", ".github/workflows/ci.yml", "", sha1)}, same, same)
	if _, why, err := syncNeedsPerson(t, f, 1); err != nil || why != "" {
		t.Fatalf("a sync: %q, %v", why, err)
	}
	if files, _, err := workflowFiles(t, f, 1); err != nil || len(files) != 1 {
		t.Errorf("an item: %q, %v", files, err)
	}
}

func TestASyncMergesOnlyThePullRequestItAskedFor(t *testing.T) {
	code := []m{file("modified", "main.go", "", sha1)}
	pull := func(base, ref, of string) m {
		return m{"base": m{"ref": base}, "head": m{"ref": ref, "sha": sha1, "repo": m{"full_name": of}}}
	}
	cases := []struct {
		name  string
		path  string
		value m
	}{
		{"into the default branch", "/pulls/12", pull("main", syncOf12.Branch, repo)},
		{"from another branch", "/pulls/12", pull(syncOf12.Base, "release/next", repo)},
		{"from a fork", "/pulls/12", pull(syncOf12.Base, syncOf12.Branch, "other/fork")},
		{"without the release head", "/compare/" + syncOf12.Release + "..." + sha1 + "?per_page=1", m{"status": "diverged"}},
		{"without the default head", "/compare/" + syncOf12.Default + "..." + sha1 + "?per_page=1", m{"status": "diverged"}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			f := syncFake(t, code, nil, nil)
			f.set(c.path, c.value)
			if reason, why, err := syncNeedsPerson(t, f, 1); err != nil || reason != flow.RefusedNotTheSync || why == "" {
				t.Errorf("reason %q, why %q, %v", reason, why, err)
			}
		})
	}
	t.Run("the one it asked for", func(t *testing.T) {
		if reason, why, err := syncNeedsPerson(t, syncFake(t, code, nil, nil), 1); err != nil || reason != "" || why != "" {
			t.Errorf("reason %q, why %q, %v", reason, why, err)
		}
	})
}

// What cannot be read merges nothing.
func TestASyncWhoseTreesCannotBeReadMergesNothing(t *testing.T) {
	changed := []m{file("modified", ".github/workflows/ci.yml", "", sha1)}
	same := map[string][2]string{"ci.yml": {"100644", "1"}}
	f := syncFake(t, changed, same, same)
	f.set("/git/trees/wfe?recursive=1", m{"truncated": true, "tree": []m{}})
	if reason, why, err := syncNeedsPerson(t, f, 1); err != nil || reason != flow.RefusedWorkflowFiles || why == "" {
		t.Errorf("a list that is cut: %q, %q, %v", reason, why, err)
	}
	f = syncFake(t, changed, same, same)
	f.mu.Lock()
	delete(f.bodies, "/repos/"+repo+"/git/trees/ghe")
	f.mu.Unlock()
	if _, _, err := syncNeedsPerson(t, f, 1); err == nil {
		t.Error("a tree that cannot be read is no error")
	}
}
