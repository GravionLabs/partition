package report

import (
	"fmt"
	"slices"
	"testing"

	"github.com/GravionLabs/partition/internal/events"
	"github.com/GravionLabs/partition/internal/store"
)

// A bug issue goes with its cause when that is stored, else with its
// repository.
func TestTheBugIssuesAReaderGetsGoWithTheirCause(t *testing.T) {
	const seen, unseen = "o/seen", "o/unseen"
	bug := func(position int64, repo string, item int) store.Event {
		return store.Event{Position: position, Type: events.DefectReported,
			Payload: fmt.Appendf(nil, `{"repo":%q,"item":%d}`, repo, item)}
	}
	records := store.Records{
		Flows: map[store.ItemRef]store.ItemFlow{
			{Repo: seen, Number: 1}: {}, {Repo: seen, Number: 2}: {}, {Repo: unseen, Number: 3}: {},
		},
		Defects: []store.Event{
			bug(1, seen, 1),   // caused by an item of the reader
			bug(2, seen, 2),   // by an item of another, in a repository of the reader
			bug(3, unseen, 3), // by an item of the reader, in a repository of another
			bug(4, seen, 99),  // by no stored item
			bug(5, seen, 0),   // without a cause
			bug(6, unseen, 99),
			bug(7, unseen, 0),
		},
	}
	items := map[store.ItemRef]bool{{Repo: seen, Number: 1}: true, {Repo: unseen, Number: 3}: true}
	got, err := ofReader(records, items, func(repo string) bool { return repo == seen })
	if err != nil {
		t.Fatal(err)
	}
	var positions []int64
	for _, ev := range got.Defects {
		positions = append(positions, ev.Position)
	}
	if want := []int64{1, 3, 4, 5}; !slices.Equal(positions, want) {
		t.Errorf("defects %v, want %v", positions, want)
	}
	if len(records.Defects) != 7 {
		t.Errorf("the records changed: %d defects", len(records.Defects))
	}
	records.RepoEvents = []store.Event{{Payload: []byte(`[`)}}
	if _, err := ofReader(records, items, func(string) bool { return true }); err == nil {
		t.Error("an event that cannot be read is passed over")
	}
}

// The codes of the handovers come the most frequent first, not by name.
func TestTheHandoverCodesComeTheMostFrequentFirst(t *testing.T) {
	got := rates(Report{Items: []Item{
		{codes: []string{"rounds_exhausted", "merge_failed"}},
		{codes: []string{"rounds_exhausted", "budget_used"}},
	}}).HandoverCodes
	want := []CodeCount{{"rounds_exhausted", 2}, {"budget_used", 1}, {"merge_failed", 1}}
	if !slices.Equal(got, want) {
		t.Errorf("codes %v, want %v", got, want)
	}
}
