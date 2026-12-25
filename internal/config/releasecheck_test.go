package config

import (
	"strings"
	"testing"

	"github.com/GravionLabs/partition/internal/flow"
)

func TestTheReleaseSectionNamesTheCheckAfterARelease(t *testing.T) {
	f, err := LoadMoved(writeFile(t, withRelease(t, "{release_check: docs/release-check.md}")), flow.Builtin())
	if err != nil {
		t.Fatal(err)
	}
	repo := f.Repos[0].Repo
	if p, err := f.ReleasePolicy(repo); err != nil || p.Release.Check != "docs/release-check.md" {
		t.Errorf("policy %+v, %v", p.Release, err)
	}
	// The check of a release that ended is done although the repository was
	// switched off meanwhile.
	f.Repos[0].Off = true
	if _, err := f.TaskPolicy(repo, flow.KindReleaseCheck); err != nil {
		t.Errorf("switched off: %v", err)
	}
	for _, file := range []string{"/etc/passwd", "../x.md", "docs/../../x.md", "docs/", "a b.md", "'a`b'", "."} {
		_, err := LoadMoved(writeFile(t, withRelease(t, `{release_check: "`+file+`"}`)), flow.Builtin())
		if err == nil || !strings.Contains(err.Error(), "release.release_check") {
			t.Errorf("%q: %v", file, err)
		}
	}
}
