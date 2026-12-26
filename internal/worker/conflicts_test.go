package worker

import (
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/GravionLabs/partition/internal/protocol"
)

// conflicting makes the branch and main of the origin change the same two
// files, and gives main a merge with a conflict of its own.
func conflicting(t *testing.T, f *fixture) {
	t.Helper()
	seed := filepath.Join(filepath.Dir(f.origin), "seed")
	commit := func(branch string, files ...string) {
		git(t, seed, "switch", "-q", branch)
		for _, name := range files {
			if err := os.WriteFile(filepath.Join(seed, name), []byte(branch+"\n"), 0o644); err != nil {
				t.Fatal(err)
			}
		}
		git(t, seed, "add", "-A")
		git(t, seed, "commit", "-q", "-m", "change")
	}
	git(t, seed, "switch", "-q", "-c", "side", "main")
	commit("side", "of the base")
	commit("main", "of the base")
	git(t, seed, "merge", "-q", "-X", "ours", "--no-edit", "side")
	commit("main", "running.md", "a picture.png", "only main")
	commit("feat/pr", "running.md", "a picture.png", "only the branch")
	git(t, seed, "push", "-q", f.origin, "main", "feat/pr")
}

func TestTheResultNamesTheFilesGitSaysConflicted(t *testing.T) {
	f := newFixture(t)
	conflicting(t, f)
	j := job("conflict")
	j.Session.Ref = "feat/pr"
	f.run(j)

	got := protocol.ConflictFilesOf(f.result().Result)
	if want := []string{"a picture.png", "running.md"}; !slices.Equal(got, want) {
		t.Errorf("files %q, want %q", got, want)
	}
	if exists(filepath.Join(f.trace, "driver")) {
		t.Error("a merge driver the session planted ran")
	}
}

// What a session says conflicted is dropped, and without a merge none is named.
func TestAResultWithoutAMergeNamesNoFile(t *testing.T) {
	for _, prompt := range []string{"claimedconflict", "ok"} {
		t.Run(prompt, func(t *testing.T) {
			f := newFixture(t)
			f.run(job(prompt))
			if res := f.result(); res.Outcome != protocol.OutcomeSucceeded || protocol.ConflictFilesOf(res.Result) != nil {
				t.Errorf("result %s: %s", res.Outcome, res.Result)
			}
		})
	}
}
