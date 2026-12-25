package github

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"github.com/GravionLabs/partition/internal/events"
)

// pictured serves the files of pull request 12 and its description.
func pictured(t *testing.T, body string, list ...m) *fake {
	t.Helper()
	f := newFake(t)
	files(f, list)
	listed := f.override
	f.override = func(w http.ResponseWriter, r *http.Request) bool {
		if r.URL.RequestURI() == "/repos/"+repo+"/pulls/12" {
			_ = json.NewEncoder(w).Encode(m{"body": body})
			return true
		}
		return listed(w, r)
	}
	return f
}

func missingPictures(t *testing.T, f *fake, changed int) (string, error) {
	t.Helper()
	return newAppClient(t, f).MissingPictures(context.Background(), repo, 12,
		events.PullState{Head: sha1, ChangedFiles: changed}, []string{"web/"})
}

func TestAPullRequestThatChangesAPageNeedsAPicture(t *testing.T) {
	link := "![a](https://github.com/" + repo + "/blob/partition/pictures/12/home.png?raw=true)"
	page := file("modified", "web/home.ts", "", sha1)
	for name, c := range map[string]struct {
		body  string
		files []m
		want  string
	}{
		"no picture":         {"Closes #7", []m{page}, "`web/home.ts`"},
		"a picture":          {link, []m{page}, ""},
		"another path":       {"", []m{file("modified", "main.go", "", sha1)}, ""},
		"a page removed":     {"", []m{file("removed", "web/old.ts", "", sha1)}, "`web/old.ts`"},
		"a page renamed out": {"", []m{file("renamed", "docs/home.ts", "web/home.ts", sha1)}, "`web/home.ts`"},
	} {
		t.Run(name, func(t *testing.T) {
			why, err := missingPictures(t, pictured(t, c.body, c.files...), len(c.files))
			if err != nil {
				t.Fatal(err)
			}
			if (c.want == "") != (why == "") || !strings.Contains(why, c.want) {
				t.Errorf("why %q, want one with %q", why, c.want)
			}
		})
	}
}

// What cannot be read gives no answer, and what GitHub does not list counts
// as a change.
func TestMissingPicturesOfAListThatCannotBeHadWhole(t *testing.T) {
	stale := pictured(t, "", file("modified", "web/home.ts", "", sha2))
	if why, err := missingPictures(t, stale, 1); err == nil {
		t.Errorf("the files of another commit: %q and no error", why)
	}
	short := pictured(t, "", file("modified", "main.go", "", sha1))
	if why, err := missingPictures(t, short, 2); err == nil {
		t.Errorf("a list that lacks a file: %q and no error", why)
	}
	many := pictured(t, "")
	why, err := missingPictures(t, many, maxFiles+1)
	if err != nil || why == "" {
		t.Errorf("more files than GitHub lists: %q, %v", why, err)
	}
	if n := many.count("GET /repos/" + repo + "/pulls/12/files"); n != 0 {
		t.Errorf("%d reads of a list that cannot be whole", n)
	}
}
