package report

import (
	"strings"
	"testing"

	"github.com/GravionLabs/partition/internal/events"
	"github.com/GravionLabs/partition/internal/store"
)

func TestTheMergesOfTheReportAreSplitByTheirWay(t *testing.T) {
	at := func(m int) *Item {
		requested, merged := minute(0), minute(m)
		return &Item{Repo: "o/r", Outcome: Merged, inPeriod: true, requestedAt: &requested, MergedAt: &merged}
	}
	direct, first, second := at(4), at(20), at(30)
	direct.Number, first.Number, second.Number = 1, 2, 3
	first.byTrain, second.byTrain = true, true
	var records store.Records
	for number, pull := range map[int]string{1: "11", 2: "12", 3: "13"} {
		ref := store.ItemRef{Repo: "o/r", Number: number}
		records.Reviews = append(records.Reviews, store.ReviewEvent{Event: store.Event{
			Item: &ref, Type: events.PullOpened, Payload: []byte(`{"pull":` + pull + `,"head":"a"}`),
		}})
	}
	records.RepoEvents = []store.Event{
		{Type: events.TrainFailed, Payload: []byte(`{"repo":"o/r","pulls":[12,13]}`)},
		{Type: events.TrainPassed, Payload: []byte(`{"repo":"o/r","pulls":[12]}`)},
		{Type: events.TrainPassed, Payload: []byte(`{"repo":"o/r","pulls":[13],"flaky":true}`)},
		{Type: events.TrainFailed, Payload: []byte(`{"repo":"o/r","pulls":[13],"known_from":1}`)},
	}
	got, err := buildMerges(records, []Item{*direct, *first, *second})
	if err != nil || len(got) != 2 {
		t.Fatalf("%+v, %v", got, err)
	}
	// Direct: a head and the merge. Train: that, a share of the run that failed
	// twice, one run by itself and two of the flaky one; none for the known tree.
	if m := got[0]; m.Mode != "direct" || m.Items != 1 || *m.MedianToMerge != minutes(4) || m.CIRunsPerItem != 2 {
		t.Errorf("direct %+v", m)
	}
	if m := got[1]; m.Mode != "train" || m.Items != 2 || m.CIRunsPerItem != (2+1+1+2+1+2)/2.0 {
		t.Errorf("train %+v", m)
	}
	// The first of them was the end of a train whose tree is that of the base: no push of it is tested again.
	records.RepoEvents = append(records.RepoEvents, store.Event{Type: events.TrainMerged, Payload: []byte(`{"repo":"o/r","pulls":[12]}`)},
		store.Event{Type: events.TrainMerged, Payload: []byte(`{"repo":"o/other","pulls":[13]}`)},
		store.Event{Type: events.TrainMerged, Payload: []byte(`{"repo":"o/r"}`)})
	spared, err := buildMerges(records, []Item{*direct, *first, *second})
	if err != nil || len(spared) != 2 || spared[0].CIRunsPerItem != 2 || spared[1].CIRunsPerItem != (1+1+1+2+1+2)/2.0 {
		t.Errorf("with a merged train %+v, %v", spared, err)
	}
	var b strings.Builder
	Report{Merges: got}.mergesMarkdown(&b)
	if !strings.Contains(b.String(), "| train | 2 |") {
		t.Errorf("markdown %q", b.String())
	}
	b.Reset()
	without := Report{Merges: got[:1]}
	without.mergesMarkdown(&b)
	if b.Len() != 0 {
		t.Errorf("without a train: %q", b.String())
	}
}
