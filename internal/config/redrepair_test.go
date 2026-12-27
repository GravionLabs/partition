package config

import (
	"strings"
	"testing"
)

func TestRedBaseRepairsIsOffByDefaultAndNeedsRedBaseIssues(t *testing.T) {
	for _, c := range []struct {
		repo Repo
		on   bool
		err  string
	}{
		{Repo{RedBaseIssues: true}, false, ""},
		{Repo{RedBaseIssues: true, RedBaseRepairs: true}, true, ""},
		{Repo{RedBaseRepairs: true}, false, "red_base_repairs: has no effect without red_base_issues: true"},
	} {
		c.repo.Repo, c.repo.Base, c.repo.User = "o/r", "main", "owner"
		f, err := new(File).WithStored(Stored{Repos: []Repo{c.repo}})
		switch {
		case c.err != "":
			if err == nil || !strings.Contains(err.Error(), c.err) {
				t.Errorf("%+v: %v", c.repo, err)
			}
		case err != nil:
			t.Errorf("%+v: %v", c.repo, err)
		case f.RedBaseRepairs("O/R") != c.on:
			t.Errorf("%+v: on %v", c.repo, !c.on)
		}
	}
}
