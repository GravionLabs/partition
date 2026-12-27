package events_test

import (
	"testing"

	"github.com/GravionLabs/partition/internal/events"
)

func TestTheMarkOfAFaultIsReadAsItWasWritten(t *testing.T) {
	t.Parallel()
	for text, want := range map[string]events.FaultMark{
		"<!-- partition:fault release=4 fault=2/3 -->": {Release: 4, Candidate: 2, Fault: 3},
		"<!-- partition:fault item=7 fault=120/1 -->":  {Item: 7, Write: 120, Fault: 1},
		"<!-- partition:fault item=7 fault=120/0 -->":  {Item: 7, Write: 120},
	} {
		if got, ok := events.ParseFaultMark(text + "\nmore"); !ok || got != want || want.String() != text {
			t.Errorf("%s: read %+v, %t; written %s", text, got, ok, want)
		}
	}
	for _, text := range []string{"", "a\n<!-- partition:fault item=7 fault=1/1 -->", "<!-- partition:fault task=7 fault=1/1 -->"} {
		if got, ok := events.ParseFaultMark(text); ok {
			t.Errorf("%q is read as %+v", text, got)
		}
	}
}

func TestTheFaultsOfAReleaseAndOfAnItemOfOneNumberAreApart(t *testing.T) {
	t.Parallel()
	release, item := events.FaultMark{Release: 7, Candidate: 1, Fault: 1}, events.FaultMark{Item: 7, Write: 1, Fault: 1}
	if release.SameSource(item) || !item.SameSource(events.FaultMark{Item: 7}) || item.SameSource(events.FaultMark{Item: 8}) {
		t.Error("the sources are mixed up")
	}
}
