package github

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"github.com/GravionLabs/partition/internal/events"
)

// carried serves a repository with the branch of the pictures at sha2, whose
// history shares the commit shared with the head of pull request 12, none when
// empty; status says where that commit stands to the base.
func carried(t *testing.T, shared, status, blob string, list ...m) *fake {
	t.Helper()
	f := newFake(t)
	files(f, list)
	listed := f.override
	f.override = func(w http.ResponseWriter, r *http.Request) bool {
		var out any
		switch r.URL.RequestURI() {
		case "/repos/" + repo + "/git/ref/heads/partition/pictures":
			out = m{"object": m{"sha": sha2}}
		case "/repos/" + repo + "/compare/" + sha2 + "..." + sha1 + "?per_page=1":
			if shared == "" {
				w.WriteHeader(http.StatusNotFound)
				return true
			}
			out = m{"merge_base_commit": m{"sha": shared}}
		case "/repos/" + repo + "/pulls/12":
			out = m{"base": m{"ref": "main"}}
		case "/repos/" + repo + "/compare/main..." + shared + "?per_page=1":
			out = m{"status": status}
		case "/repos/" + repo + "/git/trees/" + sha2 + "?recursive=1":
			out = m{"tree": []m{{"type": "blob", "sha": blob}}}
		default:
			return listed(w, r)
		}
		_ = json.NewEncoder(w).Encode(out)
		return true
	}
	return f
}

func TestAPullRequestThatCarriesTheBranchOfThePictures(t *testing.T) {
	added := func(name, blob string) m {
		f := file("added", name, "", sha1)
		f["sha"] = blob
		return f
	}
	const picture, other = "1111111111111111111111111111111111111111", "2222222222222222222222222222222222222222"
	for name, c := range map[string]struct {
		shared, status string
		files          []m
		want           string
	}{
		"nothing of it":             {"", "", []m{added("web/logo.png", other)}, ""},
		"its history":               {sha2, "diverged", nil, "holds commits"},
		"its history ahead":         {sha2, "ahead", nil, "holds commits"},
		"a commit the base has":     {sha1, "behind", nil, ""},
		"the base itself":           {sha1, "identical", nil, ""},
		"one of its pictures":       {"", "", []m{added("docs/a.PNG", picture)}, "adds `docs/a.PNG`"},
		"the same text, no picture": {"", "", []m{added("docs/a.md", picture)}, ""},
		"a picture removed":         {"", "", []m{file("removed", "docs/a.png", "", sha1)}, ""},
	} {
		t.Run(name, func(t *testing.T) {
			why, err := pullsOf(newAppClient(t, carried(t, c.shared, c.status, picture, c.files...))).
				CarriesPictures(context.Background(), repo, 12, events.PullState{Head: sha1, ChangedFiles: len(c.files)})
			if err != nil {
				t.Fatal(err)
			}
			if (c.want == "") != (why == "") || !strings.Contains(why, c.want) {
				t.Errorf("why %q, want one with %q", why, c.want)
			}
		})
	}
	// A repository without the branch costs one request.
	none := newFake(t)
	why, err := pullsOf(newAppClient(t, none)).CarriesPictures(context.Background(), repo, 12, events.PullState{Head: sha1, ChangedFiles: 1})
	if err != nil || why != "" {
		t.Errorf("without the branch: %q, %v", why, err)
	}
	if n := none.count("GET /repos/" + repo + "/compare"); n != 0 {
		t.Errorf("%d comparisons without the branch", n)
	}
}
