package flow

import (
	"testing"
	"time"
)

func TestASettingOfTheAcceptedLabelIsJudged(t *testing.T) {
	t.Parallel()
	at := time.Date(2030, 1, 2, 10, 0, 0, 0, time.UTC)
	for name, c := range map[string]struct {
		change func(*LabelSetting)
		want   string
	}{
		"a person with write access":   {func(*LabelSetting) {}, ""},
		"edited and renamed before":    {func(s *LabelSetting) { s.EditedAt, s.RenamedAt = at.Add(-time.Second), at.Add(-time.Hour) }, ""},
		"an app or a bot":              {func(s *LabelSetting) { s.Person = false }, WhyNotPerson},
		"no write access":              {func(s *LabelSetting) { s.WriteAccess = false }, WhyNoAccess},
		"edited in the same second":    {func(s *LabelSetting) { s.EditedAt = at }, WhyTextChanged},
		"edited later":                 {func(s *LabelSetting) { s.EditedAt = at.Add(time.Second) }, WhyTextChanged},
		"renamed in the same second":   {func(s *LabelSetting) { s.RenamedAt = at }, WhyTextChanged},
		"renamed later":                {func(s *LabelSetting) { s.RenamedAt = at.Add(time.Hour) }, WhyTextChanged},
		"no event of the setting":      {func(s *LabelSetting) { *s = LabelSetting{} }, WhyUnknownSetting},
		"set before the switch":        {func(s *LabelSetting) { s.Since = at.Add(time.Hour) }, WhySetBefore},
		"set in the same second":       {func(s *LabelSetting) { s.Since = at.Add(time.Millisecond) }, WhySetBefore},
		"set after the switch":         {func(s *LabelSetting) { s.Since = at.Add(-time.Millisecond) }, ""},
		"a collecting issue, edited":   {func(s *LabelSetting) { s.Kind, s.EditedAt, s.RenamedAt = LabeledCollecting, at, at }, ""},
		"a collecting issue, by a bot": {func(s *LabelSetting) { s.Kind, s.Person = LabeledCollecting, false }, WhyNotPerson},
		"a collecting issue, no write": {func(s *LabelSetting) { s.Kind, s.WriteAccess = LabeledCollecting, false }, WhyNoAccess},
		"of a run that is over":        {func(s *LabelSetting) { s.Kind = LabeledOver }, WhyRunOver},
		"of no known run":              {func(s *LabelSetting) { s.Kind = LabeledNoRun }, WhyCollecting},
		"a pull request":               {func(s *LabelSetting) { s.Kind = LabeledPull }, WhyPull},
		"without access and changed":   {func(s *LabelSetting) { s.WriteAccess, s.EditedAt = false, at }, WhyNoAccess},
	} {
		s := LabelSetting{At: at, Person: true, WriteAccess: true}
		c.change(&s)
		if got := JudgeLabel(s); got != c.want {
			t.Errorf("%s: %q, want %q", name, got, c.want)
		}
	}
}
