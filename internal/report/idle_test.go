package report

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/GravionLabs/partition/internal/store"
)

func TestTheIdleTimeOfAPeriod(t *testing.T) {
	at := func(hour int) time.Time { return time.Date(2026, 12, 26, hour, 0, 0, 0, time.UTC) }
	started := func(since int) store.Event {
		payload, err := json.Marshal(store.Idle{Since: at(since)})
		if err != nil {
			t.Fatal(err)
		}
		return store.Event{Type: store.EventIdleStarted, Payload: payload, Time: at(since).Add(15 * time.Minute)}
	}
	ended := func(hour int) store.Event {
		return store.Event{Type: store.EventIdleEnded, Payload: json.RawMessage(`{}`), Time: at(hour)}
	}
	period := span{at(2), at(10)}
	for name, c := range map[string]struct {
		events []store.Event
		want   IdleTime
	}{
		"none":                 {nil, IdleTime{}},
		"before the period":    {[]store.Event{started(0), ended(1)}, IdleTime{}},
		"over the start":       {[]store.Event{started(1), ended(3)}, IdleTime{1, Seconds(time.Hour)}},
		"two, the second open": {[]store.Event{started(3), ended(4), started(8)}, IdleTime{2, Seconds(3 * time.Hour)}},
		"open since before":    {[]store.Event{started(0)}, IdleTime{1, Seconds(8 * time.Hour)}},
		"an end without begin": {[]store.Event{ended(4)}, IdleTime{}},
	} {
		got, err := buildIdle(c.events, period)
		if err != nil || got != c.want {
			t.Errorf("%s: %+v, %v, want %+v", name, got, err, c.want)
		}
	}
	if got := (IdleTime{2, Seconds(3 * time.Hour)}).String(); got != length(Seconds(3*time.Hour))+" in 2 times" {
		t.Errorf("string %q", got)
	}
}
