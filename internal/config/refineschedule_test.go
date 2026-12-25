package config

import (
	"strings"
	"testing"
	"time"
)

func TestTheTimeOfARefineRunIsATimeOfDayInAZone(t *testing.T) {
	for text, want := range map[string]string{
		"07:00 Europe/Berlin": "", "23:59 UTC": "",
		"07:00":                "names no time zone",
		"07:00 Local":          "not Local",
		"07:00 Europe/Nowhere": "time zone",
		"24:00 UTC":            "is not a time HH:MM",
		"7:00 UTC":             "is not a time HH:MM",
		"":                     "is not a time HH:MM",
	} {
		r := Repo{Repo: "o/r", Base: "main", User: "u", RefineAt: &text}
		f, err := new(File).WithStored(Stored{Repos: []Repo{r}})
		if want != "" {
			if err == nil || !strings.Contains(err.Error(), "repository o/r.refine_at: ") || !strings.Contains(err.Error(), want) {
				t.Errorf("%q: %v", text, err)
			}
			continue
		}
		if err != nil {
			t.Errorf("%q: %v", text, err)
			continue
		}
		if trigger, ok := f.RefineTrigger("O/R"); !ok || trigger.At == nil || trigger.OnLabel {
			t.Errorf("%q: %+v, %v", text, trigger, ok)
		}
	}
}

func TestADayTimeGoesByTheClockOfItsZone(t *testing.T) {
	d, err := ParseDayTime("07:30 Europe/Berlin")
	if err != nil {
		t.Fatal(err)
	}
	// 23:30 UTC is the next day in Berlin.
	now := time.Date(2030, 7, 1, 23, 30, 0, 0, time.UTC)
	for days, want := range map[int]time.Time{
		0: time.Date(2030, 7, 2, 5, 30, 0, 0, time.UTC),
		1: time.Date(2030, 7, 3, 5, 30, 0, 0, time.UTC),
	} {
		if got := d.On(now, days); !got.Equal(want) {
			t.Errorf("%d days: %s, want %s", days, got.UTC(), want)
		}
	}
}

func TestTheSettingsOfRunsByThemselvesStayWhileRefineRunsAreOff(t *testing.T) {
	at, label := "07:00 UTC", "todo:refine"
	f, err := new(File).WithStored(Stored{Repos: []Repo{
		{Repo: "o/off-runs", Base: "main", User: "u", RefineAt: &at, RefineOnLabel: true},
		{Repo: "o/own", Base: "main", User: "u", RefineIssues: true, RefineLabel: &label, RefineOnLabel: true},
		{Repo: "o/off", Base: "main", User: "u", RefineOnLabel: true, Off: true},
		{Repo: "o/none", Base: "main", User: "u", RefineIssues: true},
	}})
	if err != nil {
		t.Fatal(err)
	}
	for repo, want := range map[string]string{"o/off-runs": DefaultRefineLabel, "o/own": label, "o/off": "", "o/none": "", "o/unknown": ""} {
		if got, ok := f.RefineOnLabel(repo); got != want || ok != (want != "") {
			t.Errorf("%s: %q, %v", repo, got, ok)
		}
	}
	if _, ok := f.RefineTrigger("o/none"); ok {
		t.Error("a repository without both has a trigger")
	}
	if trigger, ok := f.RefineTrigger("o/off-runs"); !ok || trigger.At == nil || !trigger.OnLabel {
		t.Errorf("%+v", trigger)
	}
}
