package github

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"testing"

	"github.com/GravionLabs/partition/internal/events"
)

// file is an entry of the files of a pull request; a removed one names the
// base commit, as GitHub does.
func file(status, name, previous, head string) m {
	if status == "removed" {
		head = sha2
	}
	f := m{"filename": name, "status": status,
		"contents_url": "https://api.github.com/repos/" + repo + "/contents/" + url.PathEscape(name) + "?ref=" + head}
	if previous != "" {
		f["previous_filename"] = previous
	}
	return f
}

// files serves the pages of the files of pull request 12.
func files(f *fake, pages ...[]m) {
	f.override = func(w http.ResponseWriter, r *http.Request) bool {
		base := "/repos/" + repo + "/pulls/12/files?per_page=100"
		for i, page := range pages {
			uri := base
			if i > 0 {
				uri += fmt.Sprintf("&page=%d", i+1)
			}
			if r.URL.RequestURI() != uri {
				continue
			}
			if i+1 < len(pages) {
				w.Header().Set("Link", fmt.Sprintf(`<%s%s&page=%d>; rel="next"`, f.server.URL, base, i+2))
			}
			w.Header().Set("ETag", `"files"`)
			_ = json.NewEncoder(w).Encode(page)
			return true
		}
		return false
	}
}

func needsPerson(t *testing.T, f *fake, changed int) (string, error) {
	t.Helper()
	return newAppClient(t, f).NeedsPerson(context.Background(), repo, 12, events.PullState{Head: sha1, ChangedFiles: changed})
}

func TestAPersonMergesWhatChangesWorkflowFiles(t *testing.T) {
	const ci = ".github/workflows/ci.yml"
	code := file("modified", "main.go", "", sha1)
	cases := []struct {
		name  string
		files []m
		want  string
	}{
		{"changed", []m{code, file("modified", ci, "", sha1)}, "`" + ci + "`;"},
		{"added", []m{code, file("added", ci, "", sha1)}, "`" + ci + "`;"},
		{"deleted", []m{file("removed", ci, "", sha1)}, "`" + ci + "`;"},
		{"renamed away", []m{file("renamed", "docs/ci.yml", ci, sha1)}, "`" + ci + "`;"},
		{"renamed into", []m{file("renamed", ci, "docs/ci.yml", sha1)}, "`" + ci + "`;"},
		{"below a directory", []m{file("added", ".github/workflows/lib/a.sh", "", sha1)}, "`.github/workflows/lib/a.sh`;"},
		{"five files", []m{
			file("added", ".github/workflows/a.yml", "", sha1), file("added", ".github/workflows/b.yml", "", sha1),
			file("added", ".github/workflows/c.yml", "", sha1), file("added", ".github/workflows/d.yml", "", sha1),
			file("added", ".github/workflows/e.yml", "", sha1),
		}, "`.github/workflows/a.yml`, `.github/workflows/b.yml`, `.github/workflows/c.yml` and 2 more;"},
		{"a name that is markup", []m{file("added", ".github/workflows/`@team\n.yml", "", sha1)}, "`.github/workflows/'@team\\n.yml`;"},
		{"none", []m{code, file("removed", "old.go", "", sha1), file("renamed", "b.go", "a.go", sha1),
			file("modified", ".github/dependabot.yml", "", sha1), file("added", "docs/.github/workflows/x.yml", "", sha1)}, ""},
		{"no file at all", nil, ""},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			f := newFake(t)
			files(f, c.files)
			why, err := needsPerson(t, f, len(c.files))
			if err != nil {
				t.Fatal(err)
			}
			if (c.want == "") != (why == "") || !strings.Contains(why, c.want) {
				t.Errorf("reason %q, want %q in it", why, c.want)
			}
			if n := f.count("GET /repos/" + repo + "/pulls/12/files"); n != 1 {
				t.Errorf("%d requests, want one", n)
			}
			if len(f.asked) != 1 || strings.Contains(f.asked[0], "write") {
				t.Errorf("the files were read with the tokens %q", f.asked)
			}
		})
	}
}

func TestEveryPageOfTheFilesIsJudged(t *testing.T) {
	var first []m
	for i := range 100 {
		first = append(first, file("added", fmt.Sprintf("src/%d.go", i), "", sha1))
	}
	last := []m{file("modified", ".github/workflows/ci.yml", "", sha1)}
	f := newFake(t)
	files(f, first, last)
	if why, err := needsPerson(t, f, 101); err != nil || !strings.Contains(why, "ci.yml") {
		t.Errorf("reason %q, %v", why, err)
	}
	if n := f.count("GET /repos/" + repo + "/pulls/12/files"); n != 2 {
		t.Errorf("%d requests, want one per page", n)
	}

	// The second page cannot be read: the first one alone decides nothing.
	f = newFake(t)
	files(f, first, last)
	inner := f.override
	f.override = func(w http.ResponseWriter, r *http.Request) bool {
		if strings.HasSuffix(r.URL.RequestURI(), "&page=2") {
			w.WriteHeader(http.StatusBadGateway)
			return true
		}
		return inner(w, r)
	}
	if why, err := needsPerson(t, f, 101); err == nil || why != "" {
		t.Errorf("reason %q, %v, want the error of the page", why, err)
	}

	// GitHub lists no more than 3000 files.
	f = newFake(t)
	if why, err := needsPerson(t, f, 3001); err != nil || !strings.Contains(why, "changes 3001 files") || len(f.calls) != 0 {
		t.Errorf("reason %q, %v after %q", why, err, f.calls)
	}
}

func TestTheFilesOfAnotherCommitDecideNothing(t *testing.T) {
	f := newFake(t)
	files(f, []m{file("modified", "main.go", "", sha2)})
	if why, err := needsPerson(t, f, 1); err == nil || !strings.Contains(err.Error(), "not of its head "+sha1) {
		t.Errorf("an older head: reason %q, %v", why, err)
	}
	// Removed files name no head; their number still has to be that of the head.
	f = newFake(t)
	files(f, []m{file("removed", "old.go", "", sha1)})
	if why, err := needsPerson(t, f, 2); err == nil {
		t.Errorf("a list that is too short: reason %q", why)
	}
}

func TestTheFilesAreReadAnewEachTime(t *testing.T) {
	f := newFake(t)
	files(f, []m{file("modified", "main.go", "", sha1)})
	inner := f.override
	f.override = func(w http.ResponseWriter, r *http.Request) bool {
		if r.Header.Get("If-None-Match") != "" {
			t.Error("the files were kept in the cache")
		}
		return inner(w, r)
	}
	c := newAppClient(t, f)
	for range 2 {
		if _, err := c.NeedsPerson(context.Background(), repo, 12, events.PullState{Head: sha1, ChangedFiles: 1}); err != nil {
			t.Fatal(err)
		}
	}
	if len(c.cache) != 0 {
		t.Errorf("%d answers in the cache", len(c.cache))
	}
}

func TestPullFactsCountTheChangedFiles(t *testing.T) {
	f := newFake(t)
	f.graphql = `{"data":{"repository":{"pullRequest":{"state":"OPEN","headRefOid":"` + sha1 + `","mergeable":"MERGEABLE","changedFiles":104,
		"baseRef":null,"commits":{"nodes":[{"commit":{"oid":"` + sha1 + `","statusCheckRollup":null}}]}}}}}`
	got, err := newAppClient(t, f).PullFacts(context.Background(), repo, 12)
	if err != nil || got.ChangedFiles != 104 {
		t.Errorf("PullFacts = %+v, %v", got, err)
	}
	if !strings.Contains(pullStateQuery, "changedFiles") {
		t.Error("the query does not ask for changedFiles")
	}
}

func TestThePathsOfAPullRequestCountARenamedFileWithBoth(t *testing.T) {
	f := newFake(t)
	files(f, []m{
		file("modified", "go.mod", "", sha1), file("removed", "old.go", "", sha1),
		file("renamed", "docs/a.go", "internal/a.go", sha1), file("copied", "b.go", "a.go", sha1),
	})
	c := newAppClient(t, f)
	got, gone, why, err := c.PullFiles(context.Background(), repo, 12, events.PullState{Head: sha1, ChangedFiles: 4})
	want := []string{"go.mod", "old.go", "docs/a.go", "internal/a.go", "b.go"}
	if err != nil || why != "" || !slices.Equal(got, want) {
		t.Errorf("paths %q, reason %q, %v; want %q", got, why, err, want)
	}
	if want := []string{"old.go", "internal/a.go"}; !slices.Equal(gone, want) {
		t.Errorf("taken away %q, want %q", gone, want)
	}
}

func TestAListOfFilesThatIsNotWholeIsNoList(t *testing.T) {
	f := newFake(t)
	files(f, []m{file("modified", "go.mod", "", sha1)})
	c := newAppClient(t, f)
	ask := func(head string, changed int) ([]string, string, error) {
		files, _, why, err := c.PullFiles(context.Background(), repo, 12, events.PullState{Head: head, ChangedFiles: changed})
		return files, why, err
	}
	if got, why, err := ask(sha1, maxFiles+1); err != nil || got != nil || !strings.Contains(why, "lists only 3000") {
		t.Errorf("cut off: %q, %q, %v", got, why, err)
	}
	if got, _, err := ask(sha2, 1); err == nil || got != nil {
		t.Errorf("another head: %q, %v", got, err)
	}
	if got, _, err := ask(sha1, 2); err == nil || got != nil {
		t.Errorf("a file short: %q, %v", got, err)
	}
	f.override = func(w http.ResponseWriter, _ *http.Request) bool {
		w.WriteHeader(http.StatusBadGateway)
		return true
	}
	if got, _, _, err := newAppClient(t, f).PullFiles(context.Background(), repo, 12, events.PullState{Head: sha1, ChangedFiles: 1}); err == nil || got != nil {
		t.Errorf("unreadable: %q, %v", got, err)
	}
}
