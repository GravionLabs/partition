package demo

import (
	"testing"
	"time"
)

func TestClock(t *testing.T) {
	if at, err := Clock(""); err != nil || !at.IsZero() {
		t.Errorf("empty: %v, %v", at, err)
	}
	if _, err := Clock("yesterday"); err == nil {
		t.Error("yesterday is no time")
	}
	at, err := Clock("2026-01-15T15:30:00+01:00")
	if err != nil || !at.Equal(time.Date(2026, 1, 15, 14, 30, 0, 0, time.UTC)) {
		t.Fatalf("%v, %v", at, err)
	}
	got := Options{SinceMidnight: time.Minute, Account: "a"}.At(at)
	if want := (Options{Now: at, SinceMidnight: 14*time.Hour + 30*time.Minute, Account: "a"}); got != want {
		t.Errorf("%+v, want %+v", got, want)
	}
	if got := (Options{SinceMidnight: time.Minute}).At(time.Time{}); got != (Options{SinceMidnight: time.Minute}) {
		t.Errorf("without a clock: %+v", got)
	}
}
