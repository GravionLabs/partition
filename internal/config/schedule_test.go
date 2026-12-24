package config

import (
	"context"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/GravionLabs/partition/internal/flow"
)

func loadWorkers(t *testing.T, workers string) (*File, error) {
	t.Helper()
	return LoadMoved(writeFile(t, validFile+"workers:\n"+workers), flow.Builtin())
}

func schedule(t *testing.T, entries string) *Schedule {
	t.Helper()
	f, err := loadWorkers(t, "  - user: alice\n    worker: laptop\n    time_zone: Europe/Berlin\n    schedule:\n"+entries)
	if err != nil {
		t.Fatal(err)
	}
	return f.Workers[0].Schedule
}

func TestTheScheduleOfAWorker(t *testing.T) {
	s := schedule(t, `      - {days: [mon, tue, wed, thu, fri], from: "08:00", to: "18:00", slots: 1}
      - {days: [fri, sun], from: "22:00", to: "06:00", slots: 0}
      - {days: [sat], from: "12:00", to: "24:00", slots: 9}
`)
	berlin, err := time.LoadLocation("Europe/Berlin")
	if err != nil {
		t.Fatal(err)
	}
	const max = 4
	// 2026-12-21 is a Monday.
	at := func(day, hour, minute int) time.Time { return time.Date(2026, 12, day, hour, minute, 0, 0, berlin) }
	for name, tc := range map[string]struct {
		at      time.Time
		slots   int
		covered bool
		until   time.Time
	}{
		"before the day":          {at(21, 7, 59), max, false, at(21, 8, 0)},
		"from counts":             {at(21, 8, 0), 1, true, at(21, 18, 0)},
		"to does not":             {at(21, 18, 0), max, false, at(22, 8, 0)},
		"before midnight":         {at(25, 23, 0), 0, true, at(26, 6, 0)},
		"after midnight":          {at(26, 5, 59), 0, true, at(26, 6, 0)},
		"the night is over":       {at(26, 6, 0), max, false, at(26, 12, 0)},
		"above the maximum":       {at(26, 13, 0), max, true, at(27, 0, 0)},
		"a whole evening is over": {at(27, 0, 0), max, false, at(27, 22, 0)},
		"from Sunday to Monday":   {at(28, 3, 0), 0, true, at(28, 6, 0)},
		"the first Monday night":  {at(21, 0, 0), 0, true, at(21, 6, 0)},
	} {
		n, covered := s.At(tc.at)
		if !covered {
			n = max
		}
		if got := min(n, max); got != tc.slots || covered != tc.covered {
			t.Errorf("%s: %d slots, covered %v, want %d, %v", name, got, covered, tc.slots, tc.covered)
		}
		if until := s.Until(tc.at, max); !until.Equal(tc.until) {
			t.Errorf("%s: until %v, want %v", name, until.In(berlin), tc.until)
		}
	}
}

func TestTheScheduleOverTheChangesOfSummerTime(t *testing.T) {
	s := schedule(t, `      - {days: [sat], from: "22:00", to: "06:00", slots: 0}
      - {days: [sun], from: "12:00", to: "13:00", slots: 1}
`)
	short := schedule(t, `      - {days: [sun], from: "02:15", to: "02:45", slots: 0}
`)
	utc := func(month time.Month, day, hour, minute int) time.Time {
		return time.Date(2026, month, day, hour, minute, 0, 0, time.UTC)
	}
	for name, tc := range map[string]struct {
		s       *Schedule
		at      time.Time
		covered bool
		until   time.Time
	}{
		// In Berlin the clock goes from 02:00 to 03:00 on 2026-03-29 and from
		// 03:00 to 02:00 on 2026-10-25.
		"to summer time: the night is an hour short": {s, utc(3, 28, 21, 0), true, utc(3, 29, 4, 0)},
		"to summer time: noon is at UTC+2":           {s, utc(3, 29, 10, 0), true, utc(3, 29, 11, 0)},
		"back: the night is an hour long":            {s, utc(10, 24, 20, 0), true, utc(10, 25, 5, 0)},
		"back: noon is at UTC+1":                     {s, utc(10, 25, 11, 0), true, utc(10, 25, 12, 0)},
		"a skipped time is not reached":              {short, utc(3, 29, 0, 59), false, utc(4, 5, 0, 15)},
		"a repeated time counts the first time":      {short, utc(10, 25, 0, 30), true, utc(10, 25, 0, 45)},
		"between the two":                            {short, utc(10, 25, 0, 50), false, utc(10, 25, 1, 15)},
		"and the second time":                        {short, utc(10, 25, 1, 30), true, utc(10, 25, 1, 45)},
	} {
		if _, covered := tc.s.At(tc.at); covered != tc.covered {
			t.Errorf("%s: covered %v", name, covered)
		}
		if until := tc.s.Until(tc.at, 4); !until.Equal(tc.until) {
			t.Errorf("%s: until %v, want %v", name, until, tc.until)
		}
	}
}

func TestAScheduleThatNeverChanges(t *testing.T) {
	s := schedule(t, `      - {days: [mon, tue, wed, thu, fri, sat, sun], from: "00:00", to: "24:00", slots: 1}
`)
	if until := s.Until(time.Now(), 2); !until.IsZero() {
		t.Errorf("until %v", until)
	}
}

func TestWorkersAreChecked(t *testing.T) {
	one := `{days: [mon], from: "08:00", to: "18:00", slots: 1}`
	worker := func(zone string, entries ...string) string {
		out := "  - user: alice\n    worker: laptop\n    time_zone: " + zone + "\n    schedule:\n"
		for _, e := range entries {
			out += "      - " + e + "\n"
		}
		return out
	}
	entry := func(days, from, to, slots string) string {
		return worker("UTC", "{days: ["+days+"], from: \""+from+"\", to: \""+to+"\", slots: "+slots+"}")
	}
	for name, tc := range map[string]struct{ workers, want string }{
		"overlap":                  {worker("UTC", one, `{days: [mon], from: "17:59", to: "19:00", slots: 0}`), "overlaps"},
		"overlap past midnight":    {worker("UTC", one, `{days: [sun], from: "23:00", to: "08:01", slots: 0}`), "overlaps"},
		"a day twice":              {entry("mon, mon", "08:00", "09:00", "1"), "overlaps"},
		"a worker twice":           {worker("UTC", one) + worker("UTC", one), "listed twice"},
		"wrong zone":               {worker("Mars/Olympus", one), "time_zone"},
		"local zone":               {worker("Local", one), "not Local"},
		"no zone":                  {worker(`""`, one), "time_zone: is required"},
		"below 0":                  {entry("mon", "08:00", "09:00", "-1"), "below 0"},
		"no slots":                 {worker("UTC", `{days: [mon], from: "08:00", to: "09:00"}`), "slots: is required"},
		"no day":                   {entry("", "08:00", "09:00", "1"), "names no day"},
		"wrong day":                {entry("monday", "08:00", "09:00", "1"), "is not one of"},
		"wrong from":               {entry("mon", "24:00", "09:00", "1"), "from"},
		"wrong to":                 {entry("mon", "08:00", "9:00", "1"), "to"},
		"same from and to":         {entry("mon", "08:00", "08:00", "1"), "are the same"},
		"no entry":                 {"  - {user: alice, worker: laptop, time_zone: UTC}\n", "names no entry"},
		"no user":                  {"  - {worker: laptop, time_zone: UTC}\n", "user: is required"},
		"no worker":                {"  - {user: alice, time_zone: UTC}\n", "worker: is required"},
		"neighbors do not overlap": {worker("UTC", one, `{days: [mon], from: "18:00", to: "19:00", slots: 0}`), ""},
		"a number above any":       {entry("mon", "08:00", "09:00", "99"), ""},
	} {
		_, err := loadWorkers(t, tc.workers)
		if tc.want == "" && err != nil || tc.want != "" && (err == nil || !strings.Contains(err.Error(), tc.want)) {
			t.Errorf("%s: err = %v, want %q", name, err, tc.want)
		}
	}
}

func TestUnknownWorkersAreRefused(t *testing.T) {
	f, err := loadWorkers(t, "  - {user: alice, worker: typo, time_zone: UTC, schedule: [{days: [mon], from: \"08:00\", to: \"09:00\", slots: 1}]}\n")
	if err != nil {
		t.Fatal(err)
	}
	err = f.CheckWorkers(context.Background(), func(context.Context, string, string) (bool, error) { return false, nil })
	if err == nil || !strings.Contains(err.Error(), `no worker "typo" of user "alice"`) {
		t.Errorf("err = %v", err)
	}
	if err := f.CheckWorkers(context.Background(), func(context.Context, string, string) (bool, error) { return true, nil }); err != nil {
		t.Error(err)
	}
}

func TestWorkersIsAMovedKey(t *testing.T) {
	// An empty list and a key without a value are there too.
	for _, section := range []string{
		"workers: [{user: a, worker: b, time_zone: UTC, schedule: [{days: [mon], from: \"08:00\", to: \"09:00\", slots: 1}]}]\n",
		"workers: []\n", "workers:\n",
	} {
		path := writeFile(t, validFile+section)
		_, err := Load(path, flow.Builtin())
		if err == nil || !strings.Contains(err.Error(), "workers, repos: is kept in the store") {
			t.Errorf("%q: err = %v", section, err)
		}
		f, err := LoadMoved(path, flow.Builtin())
		if err != nil || !slices.Equal(f.MovedKeys(), []string{"workers", "repos"}) {
			t.Errorf("%q: moved %v", section, err)
		}
	}
}
