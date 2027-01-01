package flow

import (
	"testing"

	"github.com/GravionLabs/partition/internal/protocol"
)

func TestWhenACollectingIssueIsDueAndWhenARunEnds(t *testing.T) {
	t.Parallel()
	version := func(change func(*RefinedVersion)) RunIssue {
		v := RefinedVersion{Verdict: protocol.RefinementChanged, Write: true, Split: true}
		if change != nil {
			change(&v)
		}
		return RunIssue{Version: v, Listed: true}
	}
	clear := version(nil)
	written := clear
	written.Settled = true
	question := version(func(v *RefinedVersion) { v.Questions = 1 })
	off := version(func(v *RefinedVersion) { v.Write = false })
	split := version(func(v *RefinedVersion) { v.Parts, v.Split = 2, false })
	failed := RunIssue{}
	left := question
	left.Settled = true
	closed := version(func(v *RefinedVersion) { v.Questions, v.Closed = 1, true })
	gone := version(func(v *RefinedVersion) { v.Write, v.Gone = false, true })
	unlisted := question
	unlisted.Listed = false
	for name, c := range map[string]struct {
		collecting, comments bool
		issues               []RunIssue
		want                 string
	}{
		"all written":                        {false, false, []RunIssue{written, written}, RunOver},
		"written and failed":                 {false, false, []RunIssue{written, failed}, RunOver},
		"a write is due":                     {false, false, []RunIssue{clear}, RunOpen},
		"a question":                         {false, false, []RunIssue{clear, question, failed}, RunCollect},
		"writing off":                        {false, false, []RunIssue{off}, RunCollect},
		"a split, splitting off":             {false, false, []RunIssue{split}, RunCollect},
		"closed or gone":                     {false, false, []RunIssue{closed, gone}, RunOver},
		"a comment without collecting":       {false, true, []RunIssue{written}, RunOver},
		"a listed question":                  {true, false, []RunIssue{written, question}, RunOpen},
		"a listed version held":              {true, false, []RunIssue{off}, RunOpen},
		"all listed settled":                 {true, false, []RunIssue{written, left, closed, gone, failed}, RunOver},
		"a comment holds the end":            {true, true, []RunIssue{written}, RunOpen},
		"a write holds the end":              {true, false, []RunIssue{written, clear}, RunOpen},
		"what is not listed does not":        {true, false, []RunIssue{written, unlisted}, RunOver},
		"a run that was discarded elsewhere": {true, false, nil, RunOver},
	} {
		if got := DecideRun(c.collecting, c.issues, c.comments); got != c.want {
			t.Errorf("%s: %s, want %s", name, got, c.want)
		}
	}
}
