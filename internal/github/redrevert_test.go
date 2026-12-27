package github

import (
	"context"
	"errors"
	"net/http"
	"slices"
	"testing"

	"github.com/GravionLabs/partition/internal/events"
)

func TestCommitChecksNamesWhatFailedAndWhatPassed(t *testing.T) {
	f := newFake(t)
	f.base(sha3, checkRun("ci", "failure"), checkRun("lint", "success"), checkRun("docs", "skipped"))
	got, err := newAppClient(t, f).CommitChecks(context.Background(), repo, sha3)
	if err != nil || got.Conclusion != events.ConclusionFailure || !slices.Equal(got.Passed, []string{"lint"}) ||
		len(got.Failed) != 1 || got.Failed[0].Name != "ci" {
		t.Fatalf("CommitChecks = %+v, %v", got, err)
	}
	f.base(sha4, checkRun("ci", "success"), checkRun("lint", "in_progress"))
	if got, err = newAppClient(t, f).CommitChecks(context.Background(), repo, sha4); err != nil || got.Conclusion != "" {
		t.Errorf("an unfinished commit: %+v, %v", got, err)
	}
}

// A pull request with the mark that the app did not open is none of its
// reverts: it would be merged without a review.
func TestOnlyARevertOfTheAppIsTakenAgain(t *testing.T) {
	f := newFake(t)
	f.set("/pulls?state=all&sort=created&direction=desc&per_page=100&base=release%2Fnext", []m{{
		"number": 30, "state": "open", "body": revertMark(12) + "\n", "user": m{"login": "mallory", "type": "User"},
		"head": m{"sha": sha2, "ref": "x", "repo": m{"full_name": repo}}, "base": m{"ref": "release/next"},
	}})
	got, err := newAppClient(t, f).ownRevert(context.Background(), MergedPull{Number: 12, Base: "release/next", repo: repo})
	if err != nil || got != nil {
		t.Errorf("ownRevert = %+v, %v", got, err)
	}
}

func TestARefusalOfTheRevertIsImpossible(t *testing.T) {
	f := newFake(t)
	f.revertGraphQL(`{"errors":[{"type":"UNPROCESSABLE","message":"cannot be reverted"}]}`)
	f.set("/pulls?state=all&sort=created&direction=desc&per_page=100&base=release%2Fnext", []m{})
	f.set("/compare/"+sha1+"...release%2Fnext", m{"files": []m{{"filename": "a.go"}}})
	f.set("/pulls/12/files?per_page=100", []m{{"filename": "a.go"}})
	_, _, err := newAppClient(t, f).OpenRevert(context.Background(), repo, 12, item7, "why")
	var conflict *ConflictError
	if !errors.Is(err, events.ErrRevertImpossible) || !errors.As(err, &conflict) {
		t.Errorf("OpenRevert = %v", err)
	}
}

func TestARefusedMergeOfTheRevertIsImpossible(t *testing.T) {
	for status, impossible := range map[int]bool{http.StatusMethodNotAllowed: true, http.StatusInternalServerError: false} {
		f := newFake(t)
		f.override = func(w http.ResponseWriter, r *http.Request) bool {
			if r.Method != http.MethodPut {
				return false
			}
			w.WriteHeader(status)
			return true
		}
		_, err := newAppClient(t, f).MergeRevert(context.Background(), repo, 30, sha2, "squash")
		if err == nil || errors.Is(err, events.ErrRevertImpossible) != impossible {
			t.Errorf("%d: %v", status, err)
		}
	}
}
