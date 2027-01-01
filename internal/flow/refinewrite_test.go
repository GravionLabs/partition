package flow

import (
	"testing"

	"github.com/GravionLabs/partition/internal/protocol"
)

func TestWhatBecomesOfAVersionWithoutAPerson(t *testing.T) {
	t.Parallel()
	clear := RefinedVersion{Verdict: protocol.RefinementChanged, Write: true, Split: true}
	with := func(change func(*RefinedVersion)) RefinedVersion {
		v := clear
		change(&v)
		return v
	}
	for name, c := range map[string]struct {
		v            RefinedVersion
		what, reason string
	}{
		"changed":                                {clear, RefinedWrite, ""},
		"fine":                                   {with(func(v *RefinedVersion) { v.Verdict = protocol.RefinementFine }), RefinedWrite, ""},
		"a split":                                {with(func(v *RefinedVersion) { v.Parts = 2 }), RefinedSplit, ""},
		"no result":                              {with(func(v *RefinedVersion) { v.Verdict = "" }), RefinedNothing, ""},
		"found closed":                           {with(func(v *RefinedVersion) { v.Verdict = protocol.RefinementClosed }), RefinedNothing, ""},
		"a question":                             {with(func(v *RefinedVersion) { v.Verdict, v.Questions = protocol.RefinementQuestions, 1 }), RefinedWait, ""},
		"a split with a question":                {with(func(v *RefinedVersion) { v.Parts, v.Questions = 2, 1 }), RefinedWait, ""},
		"too many parts":                         {with(func(v *RefinedVersion) { v.Parts = 7 }), RefinedWait, ""},
		"shown":                                  {with(func(v *RefinedVersion) { v.Shown = true }), RefinedWait, ""},
		"writing off":                            {with(func(v *RefinedVersion) { v.Write = false }), RefinedWait, ""},
		"a split, writing off":                   {with(func(v *RefinedVersion) { v.Write, v.Parts = false, 2 }), RefinedWait, ""},
		"a split, splitting off":                 {with(func(v *RefinedVersion) { v.Split, v.Parts = false, 2 }), RefinedWait, ""},
		"no split, splitting off":                {with(func(v *RefinedVersion) { v.Split = false }), RefinedWrite, ""},
		"gone":                                   {with(func(v *RefinedVersion) { v.Gone = true }), RefinedLeft, "the issue is gone"},
		"closed since":                           {with(func(v *RefinedVersion) { v.Closed = true }), RefinedLeft, "it is closed"},
		"accepted since":                         {with(func(v *RefinedVersion) { v.Accepted = true }), RefinedLeft, "it is accepted"},
		"in work since":                          {with(func(v *RefinedVersion) { v.InWork = true }), RefinedLeft, "it is in work"},
		"another text":                           {with(func(v *RefinedVersion) { v.Changed = true }), RefinedLeft, "its title or text is not the one its version was made from"},
		"a split of a changed issue":             {with(func(v *RefinedVersion) { v.Parts, v.Changed = 2, true }), RefinedLeft, "its title or text is not the one its version was made from"},
		"a question of a closed issue":           {with(func(v *RefinedVersion) { v.Questions, v.Closed = 1, true }), RefinedWait, ""},
		"started, then writing off and accepted": {with(func(v *RefinedVersion) { v.Started, v.Write, v.Accepted, v.InWork = true, false, true, true }), RefinedWrite, ""},
		"a started split, then splitting off":    {with(func(v *RefinedVersion) { v.Started, v.Split, v.Parts = true, false, 2 }), RefinedSplit, ""},
		"started, then gone":                     {with(func(v *RefinedVersion) { v.Started, v.Gone = true, true }), RefinedLeft, "the issue is gone"},
		"started, then closed":                   {with(func(v *RefinedVersion) { v.Started, v.Closed = true, true }), RefinedLeft, "it is closed"},
		"started, then changed, writing off":     {with(func(v *RefinedVersion) { v.Started, v.Changed, v.Write = true, true, false }), RefinedLeft, "its title or text was changed after it was written"},
	} {
		if what, reason := DecideRefined(c.v); what != c.what || reason != c.reason {
			t.Errorf("%s: %s %q, want %s %q", name, what, reason, c.what, c.reason)
		}
	}
}
