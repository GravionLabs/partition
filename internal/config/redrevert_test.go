package config

import (
	"strings"
	"testing"
	"time"
)

func TestRedBaseRevertIsOffByDefaultWithADefaultLimit(t *testing.T) {
	minutes := func(n int) *int { return &n }
	for _, c := range []struct {
		repo  Repo
		after time.Duration
		err   string
	}{
		{Repo{}, 0, ""},
		{Repo{RedBaseRevert: true}, time.Hour, ""},
		{Repo{RedBaseRevert: true, RedBaseRevertAfter: minutes(90)}, 90 * time.Minute, ""},
		{Repo{RedBaseRevertAfter: minutes(90)}, 0, "has no effect without red_base_revert: true"},
		{Repo{RedBaseRevert: true, RedBaseRevertAfter: minutes(0)}, 0, "must be 1 to 10080 minutes"},
		{Repo{RedBaseRevert: true, RedBaseRevertAfter: minutes(10081)}, 0, "must be 1 to 10080 minutes"},
	} {
		c.repo.Repo, c.repo.Base, c.repo.User = "o/r", "main", "owner"
		f, err := new(File).WithStored(Stored{Repos: []Repo{c.repo}})
		if c.err != "" {
			if err == nil || !strings.Contains(err.Error(), c.err) {
				t.Errorf("%+v: %v", c.repo, err)
			}
			continue
		}
		if err != nil {
			t.Errorf("%+v: %v", c.repo, err)
			continue
		}
		after, on := f.RedBaseRevert("O/R")
		if on != (c.after != 0) || after != c.after || len(f.RedBaseRevertRepositories()) != map[bool]int{true: 1}[on] {
			t.Errorf("%+v: %v, %v", c.repo, after, on)
		}
	}
}
