// The rhythm of a kind of task in a repository: how often the dispatcher starts
// one by itself.

package config

import (
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
	"time"

	"github.com/GravionLabs/partition/internal/flow"
)

// MaxRhythmWeeks and MaxRhythmDays are the longest rhythms in weeks and in
// days; a longer one in days is one in weeks.
const (
	MaxRhythmWeeks = 26
	MaxRhythmDays  = 6
)

// rhythmKinds are the kinds of task that can have a rhythm.
var rhythmKinds = []string{flow.KindProjectReview, flow.KindObserve, flow.KindLearn}

// Rhythm says how often a task of a kind starts.
type Rhythm struct {
	// A rhythm has one of EveryDays, from 1 to MaxRhythmDays, and EveryWeeks,
	// from 1 to MaxRhythmWeeks. A project review has weeks only.
	EveryDays  int `yaml:"every_days" json:"every_days,omitempty"`
	EveryWeeks int `yaml:"every_weeks" json:"every_weeks,omitempty"`
	// At is the time of day, HH:MM, of TimeZone.
	At string `yaml:"at" json:"at"`
	// TimeZone is the IANA name of the zone of At.
	TimeZone string `yaml:"time_zone" json:"time_zone"`
}

// RepoRhythm is the rhythm of one kind in one repository.
type RepoRhythm struct {
	Repo string
	Rhythm
}

// Days is the length of the rhythm in days.
func (r Rhythm) Days() int { return r.EveryDays + 7*r.EveryWeeks }

// checkEvery checks the unit and number of a rhythm; days says that the kind
// can have a rhythm in days.
func (r Rhythm) checkEvery(key string, days bool) error {
	switch {
	case r.EveryDays != 0 && !days:
		return fmt.Errorf("%s.every_days: this kind has a rhythm in weeks only", key)
	case r.EveryDays != 0 && r.EveryWeeks != 0:
		return fmt.Errorf("%s.every_days: a rhythm has every_days or every_weeks, not both", key)
	case days && r.EveryDays == 0 && r.EveryWeeks == 0:
		return fmt.Errorf("%s.every_days: a rhythm needs every_days or every_weeks", key)
	case r.EveryDays != 0 && (r.EveryDays < 1 || r.EveryDays > MaxRhythmDays):
		return fmt.Errorf("%s.every_days: %d is not between 1 and %d", key, r.EveryDays, MaxRhythmDays)
	case r.EveryDays == 0 && (r.EveryWeeks < 1 || r.EveryWeeks > MaxRhythmWeeks):
		return fmt.Errorf("%s.every_weeks: %d is not between 1 and %d", key, r.EveryWeeks, MaxRhythmWeeks)
	}
	return nil
}

func (r Rhythm) check(key string, days bool) error {
	if err := r.checkEvery(key, days); err != nil {
		return err
	}
	if _, err := clock(r.At, false); err != nil {
		return fmt.Errorf("%s.at: %w", key, err)
	}
	switch r.TimeZone {
	case "":
		return fmt.Errorf("%s.time_zone: is required", key)
	// Local would make the times depend on the machine.
	case "Local":
		return errors.New(key + ".time_zone: name a time zone such as Europe/Berlin, not Local")
	}
	if _, err := time.LoadLocation(r.TimeZone); err != nil {
		return fmt.Errorf("%s.time_zone: %w", key, err)
	}
	return nil
}

func checkRhythms(key string, rhythms map[string]Rhythm) error {
	for _, kind := range slices.Sorted(maps.Keys(rhythms)) {
		if !slices.Contains(rhythmKinds, kind) {
			return fmt.Errorf("%s.rhythms: %q has no rhythm; those that have one are %s", key, kind, strings.Join(rhythmKinds, ", "))
		}
		if err := rhythms[kind].check(key+".rhythms."+kind, kind != flow.KindProjectReview); err != nil {
			return err
		}
	}
	return nil
}

// on is the time of day of the rhythm on the date of day, moved by days. A
// time the change to summer time skips is the one an hour later.
func (r Rhythm) on(day time.Time, days int) time.Time {
	// Both were checked.
	location, _ := time.LoadLocation(r.TimeZone)
	minutes, _ := clock(r.At, false)
	year, month, date := day.In(location).Date()
	return time.Date(year, month, date+days, minutes/60, minutes%60, 0, 0, location).UTC()
}

// First is the next time of day of the rhythm at or after since.
func (r Rhythm) First(since time.Time) time.Time {
	if t := r.on(since, 0); !t.Before(since) {
		return t
	}
	return r.on(since, 1)
}

// Last is the latest time of day of the rhythm at or before at: the one a start
// at that time served.
func (r Rhythm) Last(at time.Time) time.Time {
	if t := r.on(at, 0); !t.After(at) {
		return t
	}
	return r.on(at, -1)
}

// After is when the rhythm is due next, counted from a review or a skip at
// from: its time of day Days days after the date of from.
func (r Rhythm) After(from time.Time) time.Time { return r.on(from, r.Days()) }

// Rhythms are the rhythms of a kind, of the repositories that start new tasks,
// by repository.
func (f *File) Rhythms(kind string) []RepoRhythm {
	var out []RepoRhythm
	for _, r := range f.Repos {
		if rhythm, ok := r.Rhythms[kind]; ok && !r.Off {
			out = append(out, RepoRhythm{Repo: r.Repo, Rhythm: rhythm})
		}
	}
	slices.SortFunc(out, func(a, b RepoRhythm) int { return strings.Compare(a.Repo, b.Repo) })
	return out
}
