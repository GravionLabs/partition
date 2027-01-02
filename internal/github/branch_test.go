package github

import (
	"context"
	"net/http"
	"strings"
	"testing"
)

// mergedBranch is a fake with pull request 12, merged from the branch
// agent/7-delivery at head, which nothing keeps.
func mergedBranch(t *testing.T) (*fake, m) {
	t.Helper()
	f := newFake(t)
	p := m{"number": 12, "state": "closed", "merged": true,
		"head": m{"ref": "agent/7-delivery", "sha": strings.Repeat("a", 40), "repo": m{"full_name": repo}}}
	f.set("/pulls/12", p)
	f.set("", m{"default_branch": "main"})
	f.set("/branches/agent/7-delivery", m{"protected": false})
	f.set("/pulls?state=open&per_page=100&base=agent%2F7-delivery", []m{})
	f.set("/pulls?state=open&per_page=100&head=GravionLabs%3Aagent%2F7-delivery", []m{})
	f.set("/git/ref/heads/agent/7-delivery", m{"object": m{"sha": strings.Repeat("a", 40)}})
	return f, p
}

const deleteRef = "DELETE /git/refs/heads/agent/7-delivery "

func TestDeleteMergedBranch(t *testing.T) {
	head := func(p m) m { return p["head"].(m) }
	for name, tc := range map[string]struct {
		// change makes of the fake the case; base is that of the repository.
		change func(f *fake, p m)
		base   string
		// kept is part of the reason, empty for a branch that is deleted or
		// gone.
		kept    string
		deletes bool
	}{
		"at the merged commit": {deletes: true},
		"moved on": {change: func(f *fake, _ m) {
			f.set("/git/ref/heads/agent/7-delivery", m{"object": m{"sha": strings.Repeat("b", 40)}})
		}, kept: "it moved on to " + strings.Repeat("b", 40)},
		"of another repository": {change: func(f *fake, p m) {
			head(p)["repo"] = m{"full_name": "someone/fork"}
			f.set("/pulls/12", p)
		}, kept: "another repository"},
		"of a repository that is gone": {change: func(f *fake, p m) {
			head(p)["repo"] = nil
			f.set("/pulls/12", p)
		}, kept: "another repository"},
		"the default branch": {change: func(f *fake, _ m) {
			f.set("", m{"default_branch": "agent/7-delivery"})
		}, kept: "the default branch"},
		"the base of the repository": {base: "agent/7-delivery", kept: "the base of the repository"},
		"protected": {change: func(f *fake, _ m) {
			f.set("/branches/agent/7-delivery", m{"protected": true})
		}, kept: "protected"},
		"the base of an open pull request": {change: func(f *fake, _ m) {
			f.set("/pulls?state=open&per_page=100&base=agent%2F7-delivery", []m{{"number": 13, "state": "open"}})
		}, kept: "into it"},
		"the head of an open pull request": {change: func(f *fake, _ m) {
			f.set("/pulls?state=open&per_page=100&head=GravionLabs%3Aagent%2F7-delivery", []m{{"number": 13, "state": "open"}})
		}, kept: "from it"},
		"the merged one still listed as open": {change: func(f *fake, _ m) {
			f.set("/pulls?state=open&per_page=100&head=GravionLabs%3Aagent%2F7-delivery", []m{{"number": 12, "state": "open"}})
		}, deletes: true},
		"closed without a merge": {change: func(f *fake, p m) {
			p["merged"] = false
			f.set("/pulls/12", p)
		}, kept: "without a merge"},
		"gone already": {change: func(f *fake, _ m) {
			delete(f.bodies, "/repos/"+repo+"/branches/agent/7-delivery")
			delete(f.bodies, "/repos/"+repo+"/git/ref/heads/agent/7-delivery")
		}},
		"gone before the ref is read": {change: func(f *fake, _ m) {
			delete(f.bodies, "/repos/"+repo+"/git/ref/heads/agent/7-delivery")
		}},
	} {
		t.Run(name, func(t *testing.T) {
			f, p := mergedBranch(t)
			if tc.change != nil {
				tc.change(f, p)
			}
			written := f.writes(t, map[string]string{}, nil)
			branch, kept, err := pullsOf(newAppClient(t, f)).DeleteMergedBranch(context.Background(), repo, 12, tc.base)
			if err != nil || branch != "agent/7-delivery" {
				t.Fatalf("branch %q, %v", branch, err)
			}
			if (tc.kept == "") != (kept == "") || !strings.Contains(kept, tc.kept) {
				t.Errorf("kept %q, want %q", kept, tc.kept)
			}
			if tc.deletes {
				equal(t, *written, deleteRef)
			} else if len(*written) != 0 {
				t.Errorf("written %q", *written)
			}
		})
	}
}

func TestADeletionOfABranchThatIsGoneCountsAsDoneAndAnotherFailureDoesNot(t *testing.T) {
	const key = "DELETE /git/refs/heads/agent/7-delivery"
	for name, tc := range map[string]struct {
		status int
		answer string
		fails  bool
	}{
		"not found":       {http.StatusNotFound, `{"message":"Not Found"}`, false},
		"no such ref":     {http.StatusUnprocessableEntity, `{"message":"Reference does not exist"}`, false},
		"a server's fail": {http.StatusInternalServerError, `{"message":"boom"}`, true},
	} {
		f, _ := mergedBranch(t)
		f.writes(t, map[string]string{key: tc.answer}, map[string]int{key: tc.status})
		_, _, err := pullsOf(newAppClient(t, f)).DeleteMergedBranch(context.Background(), repo, 12, "main")
		if (err != nil) != tc.fails {
			t.Errorf("%s: %v", name, err)
		}
	}
}

func TestAPullRequestNotShownAsMergedYetIsTriedAgain(t *testing.T) {
	f, p := mergedBranch(t)
	p["merged"], p["state"] = false, "open"
	f.set("/pulls/12", p)
	written := f.writes(t, map[string]string{}, nil)
	if _, _, err := pullsOf(newAppClient(t, f)).DeleteMergedBranch(context.Background(), repo, 12, "main"); err == nil || len(*written) != 0 {
		t.Errorf("err %v, written %q", err, *written)
	}
}
