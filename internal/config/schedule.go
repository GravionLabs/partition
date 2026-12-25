package config

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"
)

const (
	minutesPerDay  = 24 * 60
	minutesPerWeek = 7 * minutesPerDay
)

// weekdays are the names of days of a schedule entry, from Monday on.
var weekdays = []string{"mon", "tue", "wed", "thu", "fri", "sat", "sun"}

// Worker is one entry of workers: the times at which a worker uses fewer
// slots. The key is moved: the schedules are in the store (ADR 0010).
type Worker struct {
	User           string `yaml:"user"`
	Worker         string `yaml:"worker"`
	WorkerSchedule `yaml:",inline"`
}

// WorkerSchedule is the schedule of one worker as it is written: in a file and,
// as JSON, as the setting of the store.
type WorkerSchedule struct {
	// TimeZone is the IANA name of the zone the times of Entries are of.
	TimeZone string          `yaml:"time_zone" json:"time_zone"`
	Entries  []ScheduleEntry `yaml:"schedule" json:"schedule"`
	// Schedule is that of TimeZone and Entries; Check sets it.
	Schedule *Schedule `yaml:"-" json:"-"`
}

// ScheduleEntry is one entry of the schedule of a worker.
type ScheduleEntry struct {
	// Days are the days the entry starts on, mon to sun.
	Days []string `yaml:"days,flow" json:"days"`
	// From and To are times of day, HH:MM. To at or before From is on the next
	// day; To may be 24:00.
	From string `yaml:"from" json:"from"`
	To   string `yaml:"to" json:"to"`
	// Slots is how many sessions the worker may run; 0 is none.
	Slots *int `yaml:"slots" json:"slots"`
}

// Schedule says how many slots a worker may use at a time. It goes by the wall
// clock of its zone: a time the change to summer time skips is not reached, and
// one the change back repeats counts both times.
type Schedule struct {
	location *time.Location
	spans    []span
}

// span is a part of the week, in minutes from Monday 00:00, without to.
type span struct {
	from, to, slots int
	entry           int
}

// At returns the slots of the entry that covers t; ok is false outside every
// entry, where the maximum of the worker counts.
func (s *Schedule) At(t time.Time) (slots int, ok bool) {
	local := t.In(s.location)
	m := (int(local.Weekday())+6)%7*minutesPerDay + local.Hour()*60 + local.Minute()
	for _, p := range s.spans {
		if m >= p.from && m < p.to {
			return p.slots, true
		}
	}
	return 0, false
}

// Until returns when what holds at t changes for a worker of max slots: the
// number, or whether an entry covers the time. Zero is never.
func (s *Schedule) Until(t time.Time, max int) time.Time {
	holds := func(t time.Time) (int, bool) {
		n, ok := s.At(t)
		if !ok {
			return max, false
		}
		return min(n, max), true
	}
	n, ok := holds(t)
	// Every minute is asked, so the changes of the clock need no rule of their
	// own. The schedule repeats after a week.
	next := t.Truncate(time.Minute)
	for range minutesPerWeek + minutesPerDay {
		next = next.Add(time.Minute)
		if m, covered := holds(next); m != n || covered != ok {
			return next.UTC()
		}
	}
	return time.Time{}
}

// clock reads HH:MM as minutes of a day; 24:00 is allowed where end is set.
func clock(text string, end bool) (int, error) {
	if end && text == "24:00" {
		return minutesPerDay, nil
	}
	t, err := time.Parse("15:04", text)
	if err != nil || len(text) != 5 {
		return 0, fmt.Errorf("%q is not a time HH:MM", text)
	}
	return t.Hour()*60 + t.Minute(), nil
}

// DayTime is a time of day in a time zone.
type DayTime struct {
	Hour, Minute int
	Location     *time.Location
}

// ParseDayTime reads "HH:MM" and the IANA name of a time zone, separated by a
// space.
func ParseDayTime(text string) (DayTime, error) {
	at, zone, _ := strings.Cut(text, " ")
	minutes, err := clock(at, false)
	if err != nil {
		return DayTime{}, err
	}
	switch zone {
	case "":
		return DayTime{}, fmt.Errorf("%q names no time zone; write it as \"07:00 Europe/Berlin\"", text)
	// Local would make the time depend on the machine.
	case "Local":
		return DayTime{}, errors.New("name a time zone such as Europe/Berlin, not Local")
	}
	location, err := time.LoadLocation(zone)
	if err != nil {
		return DayTime{}, fmt.Errorf("time zone %q: %w", zone, err)
	}
	return DayTime{Hour: minutes / 60, Minute: minutes % 60, Location: location}, nil
}

// On returns the time on the day of t in the zone, shifted by days.
func (d DayTime) On(t time.Time, days int) time.Time {
	year, month, day := t.In(d.Location).Date()
	return time.Date(year, month, day+days, d.Hour, d.Minute, 0, 0, d.Location)
}

func (w *Worker) check(key string) error {
	switch {
	case w.User == "":
		return fmt.Errorf("%s.user: is required", key)
	case w.Worker == "":
		return fmt.Errorf("%s.worker: is required", key)
	}
	return w.WorkerSchedule.check(key + ".")
}

// Check refuses a schedule that is not one and sets Schedule.
func (w *WorkerSchedule) Check() error { return w.check("") }

// check is Check; prefix is what an error names before a key.
func (w *WorkerSchedule) check(prefix string) error {
	switch {
	case w.TimeZone == "":
		return fmt.Errorf("%stime_zone: is required", prefix)
	// Local would make the times depend on the machine.
	case w.TimeZone == "Local":
		return fmt.Errorf("%stime_zone: name a time zone such as Europe/Berlin, not Local", prefix)
	case len(w.Entries) == 0:
		return fmt.Errorf("%sschedule: names no entry", prefix)
	}
	location, err := time.LoadLocation(w.TimeZone)
	if err != nil {
		return fmt.Errorf("%stime_zone: %w", prefix, err)
	}
	s := &Schedule{location: location}
	for i, e := range w.Entries {
		at := fmt.Sprintf("%sschedule[%d]", prefix, i)
		from, err := clock(e.From, false)
		if err != nil {
			return fmt.Errorf("%s.from: %w", at, err)
		}
		to, err := clock(e.To, true)
		if err != nil {
			return fmt.Errorf("%s.to: %w", at, err)
		}
		switch {
		case from == to:
			return fmt.Errorf("%s: from and to are the same; a whole day is from 00:00 to 24:00", at)
		case to < from:
			to += minutesPerDay
		}
		if e.Slots == nil {
			return fmt.Errorf("%s.slots: is required", at)
		}
		if *e.Slots < 0 {
			return fmt.Errorf("%s.slots: %d is below 0", at, *e.Slots)
		}
		if len(e.Days) == 0 {
			return fmt.Errorf("%s.days: names no day", at)
		}
		for _, name := range e.Days {
			day := slices.Index(weekdays, name)
			if day < 0 {
				return fmt.Errorf("%s.days: %q is not one of %s", at, name, strings.Join(weekdays, ", "))
			}
			p := span{from: day*minutesPerDay + from, to: day*minutesPerDay + to, slots: *e.Slots, entry: i}
			parts := []span{p}
			// The night of Sunday goes on at the start of the week.
			if p.to > minutesPerWeek {
				rest := p
				rest.from, rest.to = 0, p.to-minutesPerWeek
				parts[0].to = minutesPerWeek
				parts = append(parts, rest)
			}
			for _, part := range parts {
				for _, other := range s.spans {
					if part.from < other.to && other.from < part.to {
						return fmt.Errorf("%s: overlaps %sschedule[%d] on %s", at, prefix, other.entry, name)
					}
				}
				s.spans = append(s.spans, part)
			}
		}
	}
	w.Schedule = s
	return nil
}

func (f *File) checkWorkers() error {
	seen := map[[2]string]bool{}
	for i := range f.Workers {
		w := &f.Workers[i]
		key := fmt.Sprintf("workers[%d]", i)
		if err := w.check(key); err != nil {
			return err
		}
		name := [2]string{w.User, w.Worker}
		if seen[name] {
			return fmt.Errorf("%s: worker %q of user %q is listed twice", key, w.Worker, w.User)
		}
		seen[name] = true
	}
	return nil
}

// CheckWorkers checks that every worker of workers exists.
func (f *File) CheckWorkers(ctx context.Context, exists func(context.Context, string, string) (bool, error)) error {
	var errs []error
	for i, w := range f.Workers {
		ok, err := exists(ctx, w.User, w.Worker)
		if err != nil {
			return fmt.Errorf("config %s: workers[%d]: %w", f.path, i, err)
		}
		if !ok {
			errs = append(errs, fmt.Errorf("config %s: workers[%d]: there is no worker %q of user %q; add it with partition token create", f.path, i, w.Worker, w.User))
		}
	}
	return errors.Join(errs...)
}
