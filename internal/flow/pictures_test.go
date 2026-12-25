package flow_test

import (
	"strings"
	"testing"

	"github.com/GravionLabs/partition/internal/flow"
)

func TestNeedsPictures(t *testing.T) {
	paths := []string{"web/", "site/pages", "logo.svg"}
	for file, want := range map[string]bool{
		"web/a.ts": true, "web/src/a.ts": true, "site/pages/a.md": true, "site/pages": true, "logo.svg": true,
		"webapp/a.ts": false, "docs/web/a.md": false, "site/pages.mjs": false, "Web/a.ts": false, "": false,
	} {
		if got := flow.NeedsPictures(paths, file); got != want {
			t.Errorf("%q: %v, want %v", file, got, want)
		}
	}
	if flow.NeedsPictures(nil, "web/a.ts") || flow.NeedsPictures([]string{""}, "web/a.ts") {
		t.Error("no path names a file")
	}
}

func TestLinksPicture(t *testing.T) {
	const branch = "partition/pictures"
	for body, want := range map[string]bool{
		"![x](https://github.com/o/r/blob/" + branch + "/1/a.png)":                   true,
		"![x](https://github.com/O/R/raw/" + branch + "/a.JPG?raw=true)":             true,
		"https://raw.githubusercontent.com/o/r/" + branch + "/a.webp":                true,
		"see https://raw.githubusercontent.com/o/r/refs/heads/" + branch + "/a.gif.": true,
		`<img src="https://github.com/o/r/blob/` + branch + `/a.jpeg">`:              true,
		"":                          false,
		"pictures are on " + branch: false,
		"https://github.com/o/other/blob/" + branch + "/a.png":                false,
		"https://github.com/o/r/blob/main/a.png":                              false,
		"https://github.com/o/r/blob/" + branch + "/notes.md":                 false,
		"https://github.com/o/r/blob/" + branch + "/a.png.txt":                false,
		"https://github.com/o/r/blob/" + branch + "/<file>.png":               false,
		"<!-- https://github.com/o/r/blob/" + branch + "/a.png -->":           false,
		"<!--\nhttps://github.com/o/r/blob/" + branch + "/a.png":              false,
		"https://example.com/github.com/o/r/blob/" + branch + "/a.png is not": false,
	} {
		if got := flow.LinksPicture("o/r", body); got != want {
			t.Errorf("%q: %v, want %v", body, got, want)
		}
	}
}

func TestMissingPicturesNamesTheFiles(t *testing.T) {
	changed := []string{"web/a", "web/a", "web/b", "web/`c\n", "web/d", "web/e", "main.go"}
	why := flow.MissingPictures("o/r", 3, []string{"web/"}, changed, "")
	want := "pull request #3 changes `web/a`, `web/b`, `web/'c\\n` and 2 more, which needs pictures"
	if !strings.HasPrefix(why, want) || strings.Contains(why, "\n") {
		t.Errorf("why %q, want it to start with %q", why, want)
	}
	if why := flow.MissingPictures("o/r", 3, nil, changed, ""); why != "" {
		t.Errorf("without a path: %q", why)
	}
}
