package github

import (
	"context"
	"io"
	"net/http"
	"strings"
	"testing"
)

// writes records the writes of the client and answers them from the table, by
// method and path; a status without a body is its value.
func (f *fake) writes(t *testing.T, answers map[string]string, status map[string]int) *[]string {
	t.Helper()
	out := &[]string{}
	f.override = func(w http.ResponseWriter, r *http.Request) bool {
		if r.Method == http.MethodGet || !strings.HasPrefix(r.URL.Path, "/repos/") {
			return false
		}
		body, _ := io.ReadAll(r.Body)
		key := r.Method + " " + strings.TrimPrefix(r.URL.Path, "/repos/"+repo)
		*out = append(*out, key+" "+string(body))
		if code := status[key]; code != 0 {
			w.WriteHeader(code)
		}
		_, _ = io.WriteString(w, answers[key])
		return true
	}
	return out
}

func TestOpenReleaseMakesTheBranchAndOnePullRequest(t *testing.T) {
	sha := strings.Repeat("a", 40)
	f := newFake(t)
	f.set("", m{"default_branch": "main"})
	f.set("/pulls?state=all&head=GravionLabs%3Apartition%2Frelease-1-1&per_page=100", []m{})
	written := f.writes(t, map[string]string{
		"POST /pulls": `{"number":12,"html_url":"https://github.example/pull/12"}`, "POST /git/refs": `{}`,
	}, nil)
	got, err := NewReleases(checksOf(newAppClient(t, f))).OpenRelease(context.Background(), repo, "partition/release-1-1", sha, "title", "body")
	if err != nil || got.Pull != 12 || got.URL != "https://github.example/pull/12" || got.Refused != "" {
		t.Fatalf("%+v %v", got, err)
	}
	want := []string{
		`POST /git/refs {"ref":"refs/heads/partition/release-1-1","sha":"` + sha + `"}`,
		`POST /pulls {"base":"main","body":"body","head":"partition/release-1-1","title":"title"}`,
	}
	equal(t, *written, want...)
}

func TestOpenReleaseTakesThePullRequestOfTheBranchWhateverItsTitle(t *testing.T) {
	sha := strings.Repeat("a", 40)
	f := newFake(t)
	f.set("/git/ref/heads/partition/release-1-1", m{"object": m{"type": "commit", "sha": sha}})
	f.set("/pulls?state=all&head=GravionLabs%3Apartition%2Frelease-1-1&per_page=100",
		[]m{{"number": 12, "html_url": "https://github.example/pull/12", "state": "open", "title": "release: candidate " + sha}})
	written := f.writes(t, map[string]string{}, nil)
	got, err := NewReleases(checksOf(newAppClient(t, f))).OpenRelease(context.Background(), repo, "partition/release-1-1", sha,
		"chore(release): candidate aaaaaaaa", "body")
	if err != nil || got.Pull != 12 || got.URL != "https://github.example/pull/12" {
		t.Fatalf("%+v %v", got, err)
	}
	equal(t, *written)
}

func TestOpenReleaseNamesARefusedBranchAndNeverMovesOne(t *testing.T) {
	sha := strings.Repeat("a", 40)
	f := newFake(t)
	f.writes(t, map[string]string{"POST /git/refs": `{"message":"refusing to create a workflow"}`},
		map[string]int{"POST /git/refs": http.StatusUnprocessableEntity})
	c := newAppClient(t, f)
	got, err := NewReleases(checksOf(c)).OpenRelease(context.Background(), repo, "partition/release-1-1", sha, "t", "b")
	if err != nil || !strings.Contains(got.Refused, "refusing to create a workflow") {
		t.Fatalf("%+v %v", got, err)
	}
	f.set("/git/ref/heads/partition/release-1-1", m{"object": m{"type": "commit", "sha": strings.Repeat("b", 40)}})
	if _, err := NewReleases(checksOf(c)).OpenRelease(context.Background(), repo, "partition/release-1-1", sha, "t", "b"); err == nil {
		t.Error("a branch at another commit was taken")
	}
}

func TestReadReleaseComparesTheCandidateWithTheDefaultBranch(t *testing.T) {
	sha := strings.Repeat("a", 40)
	for _, tc := range []struct {
		status             string
		files              []m
		changed, contained bool
	}{
		{"behind", nil, false, false},
		{"diverged", []m{}, false, false},
		{"diverged", []m{{"filename": "a"}}, true, false},
		{"ahead", []m{{"filename": "a"}}, false, true},
		{"identical", nil, false, true},
	} {
		f := newFake(t)
		f.graphql = `{"data":{"repository":{"pullRequest":{"state":"OPEN","headRefOid":"` + sha + `","mergeable":"MERGEABLE","commits":{"nodes":[{"commit":{"oid":"` +
			sha + `","statusCheckRollup":{"state":"SUCCESS","contexts":{"pageInfo":{},"nodes":[{"__typename":"CheckRun","name":"gate","status":"COMPLETED","conclusion":"SUCCESS"}]}}}}]}}}}}`
		f.set("", m{"default_branch": "main"})
		f.set("/compare/"+sha+"...main?per_page=1", m{"status": tc.status, "files": tc.files})
		f.set("/contents/.github/workflows", []m{{"name": "ci.yml", "sha": "1"}, {"name": "old.yml", "sha": "2"}})
		f.set("/contents/.github/workflows?ref="+sha, []m{{"name": "ci.yml", "sha": "1"}})
		got, err := NewReleases(checksOf(newAppClient(t, f))).ReadRelease(context.Background(), repo, 12, sha)
		if err != nil {
			t.Fatal(err)
		}
		if got.Changed != tc.changed || got.Contained != tc.contained || got.Checks != "success" || got.Head != sha ||
			got.Merged || got.Closed || !got.Workflows {
			t.Errorf("%s %v: %+v", tc.status, tc.files, got)
		}
	}
}

func TestCloseReleaseSaysWhyOnceAndDeletesTheBranch(t *testing.T) {
	f := newFake(t)
	branch := "partition/release-1-1"
	f.set("/pulls?state=open&head=GravionLabs%3Apartition%2Frelease-1-1&per_page=100", []m{{"number": 12, "state": "open"}})
	f.set("/issues/12/comments?per_page=100", []m{})
	f.set("/git/ref/heads/"+branch, m{"object": m{"sha": strings.Repeat("a", 40)}})
	written := f.writes(t, map[string]string{}, nil)
	if err := NewReleases(checksOf(newAppClient(t, f))).CloseRelease(context.Background(), repo, branch, "a newer commit replaces it"); err != nil {
		t.Fatal(err)
	}
	if len(*written) != 3 || !strings.Contains((*written)[0], "a newer commit replaces it") ||
		(*written)[1] != `PATCH /pulls/12 {"state":"closed"}` || (*written)[2] != "DELETE /git/refs/heads/"+branch+" " {
		t.Errorf("%q", *written)
	}
	if err := NewReleases(checksOf(newAppClient(t, f))).CloseRelease(context.Background(), repo, "release/next", "x"); err == nil {
		t.Error("another branch was deleted")
	}
}
