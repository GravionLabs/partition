package config

import (
	"strings"
	"testing"
	"time"

	"github.com/GravionLabs/partition/internal/flow"
)

func rhythmRepo(r Rhythm) Repo {
	return Repo{Repo: "acme/website", Base: "main", User: "anna", Rhythms: map[string]Rhythm{flow.KindProjectReview: r}}
}

func TestARhythmIsChecked(t *testing.T) {
	for name, test := range map[string]struct {
		rhythm Rhythm
		want   string
	}{
		"shortest":  {Rhythm{0, 1, "00:00", "UTC"}, ""},
		"longest":   {Rhythm{0, 26, "23:59", "Europe/Berlin"}, ""},
		"no weeks":  {Rhythm{0, 0, "02:00", "UTC"}, "rhythms.project-review.every_weeks"},
		"too long":  {Rhythm{0, 27, "02:00", "UTC"}, "rhythms.project-review.every_weeks"},
		"no time":   {Rhythm{0, 4, "", "UTC"}, "rhythms.project-review.at"},
		"24:00":     {Rhythm{0, 4, "24:00", "UTC"}, "rhythms.project-review.at"},
		"no zone":   {Rhythm{0, 4, "02:00", ""}, "rhythms.project-review.time_zone"},
		"local":     {Rhythm{0, 4, "02:00", "Local"}, "not Local"},
		"not known": {Rhythm{0, 4, "02:00", "Mars/Base"}, "rhythms.project-review.time_zone"},
	} {
		_, err := new(File).WithStored(Stored{Repos: []Repo{rhythmRepo(test.rhythm)}})
		if test.want == "" && err != nil || test.want != "" && (err == nil || !strings.Contains(err.Error(), test.want)) {
			t.Errorf("%s: %v, want %q", name, err, test.want)
		}
	}
	repo := rhythmRepo(Rhythm{0, 4, "02:00", "UTC"})
	repo.Rhythms = map[string]Rhythm{flow.KindAcceptance: {0, 4, "02:00", "UTC"}}
	if _, err := new(File).WithStored(Stored{Repos: []Repo{repo}}); err == nil || !strings.Contains(err.Error(), "has no rhythm") {
		t.Errorf("another kind: %v", err)
	}
}

func TestTheUnitsOfARhythm(t *testing.T) {
	for _, kind := range []string{flow.KindObserve, flow.KindLearn} {
		for name, test := range map[string]struct {
			days, weeks int
			want        string
		}{
			"a day":    {1, 0, ""},
			"six days": {6, 0, ""},
			"weeks":    {0, 26, ""},
			"both":     {1, 1, ".every_days: a rhythm has every_days or every_weeks, not both"},
			"none":     {0, 0, ".every_days: a rhythm needs every_days or every_weeks"},
			"a week":   {7, 0, ".every_days: 7 is not between 1 and 6"},
			"negative": {-1, 0, ".every_days: -1 is not between 1 and 6"},
			"too long": {0, 27, ".every_weeks: 27 is not between 1 and 26"},
		} {
			repo := rhythmRepo(Rhythm{})
			repo.Rhythms = map[string]Rhythm{kind: {test.days, test.weeks, "02:00", "UTC"}}
			_, err := new(File).WithStored(Stored{Repos: []Repo{repo}})
			if test.want == "" && err != nil || test.want != "" && (err == nil || !strings.Contains(err.Error(), "rhythms."+kind+test.want)) {
				t.Errorf("%s %s: %v, want %q", kind, name, err, test.want)
			}
		}
	}
	_, err := new(File).WithStored(Stored{Repos: []Repo{rhythmRepo(Rhythm{1, 0, "02:00", "UTC"})}})
	if err == nil || !strings.Contains(err.Error(), "rhythms.project-review.every_days") {
		t.Errorf("a project review in days: %v", err)
	}
	if got := (Rhythm{3, 0, "02:00", "UTC"}).After(time.Date(2026, 1, 10, 9, 0, 0, 0, time.UTC)); !got.Equal(time.Date(2026, 1, 13, 2, 0, 0, 0, time.UTC)) {
		t.Errorf("after, in days: %s", got)
	}
}

func TestTheRhythmsOfARepositoryThatIsOnAreListed(t *testing.T) {
	on := rhythmRepo(Rhythm{0, 4, "02:00", "UTC"})
	off := rhythmRepo(Rhythm{0, 4, "02:00", "UTC"})
	off.Repo, off.Off = "acme/off", true
	none := Repo{Repo: "acme/none", Base: "main", User: "anna"}
	f, err := new(File).WithStored(Stored{Repos: []Repo{on, off, none}})
	if err != nil {
		t.Fatal(err)
	}
	got := f.Rhythms(flow.KindProjectReview)
	if len(got) != 1 || got[0].Repo != "acme/website" || got[0].EveryWeeks != 4 {
		t.Errorf("rhythms %+v", got)
	}
}

func TestWhenARhythmIsDue(t *testing.T) {
	r := Rhythm{0, 4, "02:00", "Europe/Berlin"}
	at := func(text string) time.Time {
		v, err := time.Parse(time.RFC3339, text)
		if err != nil {
			t.Fatal(err)
		}
		return v
	}
	for name, test := range map[string]struct{ got, want time.Time }{
		"before the time of day": {r.First(at("2026-01-10T00:00:00Z")), at("2026-01-10T01:00:00Z")},
		"at it":                  {r.First(at("2026-01-10T01:00:00Z")), at("2026-01-10T01:00:00Z")},
		"after it":               {r.First(at("2026-01-10T01:00:01Z")), at("2026-01-11T01:00:00Z")},
		// The date of the zone counts, and the time of day stays in summer.
		"served at it":         {r.Last(at("2026-01-10T01:00:00Z")), at("2026-01-10T01:00:00Z")},
		"served after it":      {r.Last(at("2026-01-10T05:00:00Z")), at("2026-01-10T01:00:00Z")},
		"served past midnight": {r.Last(at("2026-01-11T00:10:00Z")), at("2026-01-10T01:00:00Z")},
		"after a review":       {r.After(at("2026-03-10T23:30:00Z")), at("2026-04-08T00:00:00Z")},
		"of the same date":     {r.After(at("2026-01-10T22:00:00Z")), at("2026-02-07T01:00:00Z")},
	} {
		if !test.got.Equal(test.want) {
			t.Errorf("%s: %s, want %s", name, test.got, test.want)
		}
	}
}
