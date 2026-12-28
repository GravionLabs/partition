package report

import (
	"strings"
	"testing"
	"time"

	"github.com/GravionLabs/partition/internal/events"
	"github.com/GravionLabs/partition/internal/store"
)

func TestBuildTrainsCountsOnlyThePeriod(t *testing.T) {
	from := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	ev := func(at time.Duration, typ, payload string) store.Event {
		return store.Event{Type: typ, Time: from.Add(at), Payload: []byte(payload)}
	}
	got, err := buildTrains([]store.Event{
		ev(-time.Hour, events.TrainCreated, `{"repo":"o/r","pulls":[1],"waited":[9000]}`),
		ev(1, events.TrainCreated, `{"repo":"o/r","pulls":[2,3],"waited":[60,180]}`),
		ev(2, events.TrainFailed, `{"repo":"o/r","pulls":[2,3]}`),
		ev(3, events.TrainCreated, `{"repo":"o/r","pulls":[2]}`),
		ev(4, events.TrainPassed, `{"repo":"o/r","pulls":[2],"flaky":true}`),
		ev(5, events.TrainFailed, `{"repo":"o/r","pulls":[3]}`),
		ev(6, events.TrainFailed, `{"repo":"o/r","pulls":[3]}`),
		ev(6, events.TrainFailed, `{"repo":"o/r","pulls":[5],"known_from":1}`),
		ev(7, events.TrainFailed, `{"repo":"o/r","mismatch":true}`),
		ev(8, events.TrainPassed, `{"repo":"o/r","pulls":[4]}`),
		ev(9, events.TrainMerged, `{"repo":"o/r"}`),
	}, span{from, from.Add(time.Hour)})
	if err != nil {
		t.Fatal(err)
	}
	if got.Trains != 2 || got.Repeats != 4 || got.Splits != 1 || got.PullsAtFault != 2 ||
		time.Duration(*got.MedianWait) != 2*time.Minute {
		t.Errorf("figures %+v, wait %v", got, time.Duration(*got.MedianWait))
	}
	none, err := buildTrains(nil, span{from, from.Add(time.Hour)})
	if err != nil || none != nil {
		t.Errorf("without a train %+v %v", none, err)
	}
	var b strings.Builder
	Report{Trains: got}.trainsMarkdown(&b)
	if !strings.Contains(b.String(), "| 2 | 4 | 1 | 2 |") {
		t.Errorf("markdown %q", b.String())
	}
	b.Reset()
	Report{}.trainsMarkdown(&b)
	if b.Len() != 0 {
		t.Errorf("without a train: %q", b.String())
	}
}
