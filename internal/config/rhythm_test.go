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
		"shortest":  {Rhythm{1, "00:00", "UTC"}, ""},
		"longest":   {Rhythm{26, "23:59", "Europe/Berlin"}, ""},
		"no weeks":  {Rhythm{0, "02:00", "UTC"}, "rhythms.project-review.every_weeks"},
		"too long":  {Rhythm{27, "02:00", "UTC"}, "rhythms.project-review.every_weeks"},
		"no time":   {Rhythm{4, "", "UTC"}, "rhythms.project-review.at"},
		"24:00":     {Rhythm{4, "24:00", "UTC"}, "rhythms.project-review.at"},
		"no zone":   {Rhythm{4, "02:00", ""}, "rhythms.project-review.time_zone"},
		"local":     {Rhythm{4, "02:00", "Local"}, "not Local"},
		"not known": {Rhythm{4, "02:00", "Mars/Base"}, "rhythms.project-review.time_zone"},
	} {
		_, err := new(File).WithStored(Stored{Repos: []Repo{rhythmRepo(test.rhythm)}})
		if test.want == "" && err != nil || test.want != "" && (err == nil || !strings.Contains(err.Error(), test.want)) {
			t.Errorf("%s: %v, want %q", name, err, test.want)
		}
	}
	repo := rhythmRepo(Rhythm{4, "02:00", "UTC"})
	repo.Rhythms = map[string]Rhythm{flow.KindObserve: {4, "02:00", "UTC"}}
	if _, err := new(File).WithStored(Stored{Repos: []Repo{repo}}); err == nil || !strings.Contains(err.Error(), "has no rhythm") {
		t.Errorf("another kind: %v", err)
	}
}

func TestTheRhythmsOfARepositoryThatIsOnAreListed(t *testing.T) {
	on := rhythmRepo(Rhythm{4, "02:00", "UTC"})
	off := rhythmRepo(Rhythm{4, "02:00", "UTC"})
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
	r := Rhythm{4, "02:00", "Europe/Berlin"}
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
		"after a review":       {r.After(at("2026-03-10T23:30:00Z")), at("2026-04-08T00:00:00Z")},
		"of the same date":     {r.After(at("2026-01-10T22:00:00Z")), at("2026-02-07T01:00:00Z")},
	} {
		if !test.got.Equal(test.want) {
			t.Errorf("%s: %s, want %s", name, test.got, test.want)
		}
	}
}
