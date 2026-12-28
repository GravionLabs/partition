package store

import (
	"slices"
	"testing"
)

func TestTheItemsBelowTheOldestVersionOfTheirFlow(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	task := ItemRef{Repo: issueRef(1).Repo, Number: 1, Kind: KindTask}
	elsewhere := ItemRef{Repo: "o/elsewhere", Number: 1}
	e.put(Item{Ref: issueRef(1), FlowName: "default", FlowVersion: 1, Step: "merged"})
	e.put(Item{Ref: issueRef(2), FlowName: "default", FlowVersion: 16, Step: "review"})
	e.put(Item{Ref: issueRef(3), FlowName: "default", FlowVersion: 17, Step: "review"})
	e.put(Item{Ref: issueRef(4), FlowName: "other", FlowVersion: 1, Step: "review"})
	e.put(Item{Ref: task, FlowName: "default", FlowVersion: 2, Step: "running"})
	e.put(Item{Ref: elsewhere, FlowName: "default", FlowVersion: 1, Step: "review"})

	got, err := e.store.ItemsBelow(e.ctx, []string{issueRef(1).Repo}, map[string]int{"default": 17})
	if err != nil {
		t.Fatal(err)
	}
	want := []VersionedItem{
		{Ref: issueRef(1), FlowName: "default", FlowVersion: 1, Step: "merged"},
		{Ref: task, FlowName: "default", FlowVersion: 2, Step: "running"},
		{Ref: issueRef(2), FlowName: "default", FlowVersion: 16, Step: "review"},
	}
	if !slices.Equal(got, want) {
		t.Errorf("items %+v, want %+v", got, want)
	}
	for _, repos := range [][]string{nil, {"o/none"}} {
		if got, err := e.store.ItemsBelow(e.ctx, repos, map[string]int{"default": 17}); err != nil || len(got) != 0 {
			t.Errorf("of %v: %+v, %v", repos, got, err)
		}
	}
	if got, err := e.store.ItemsBelow(e.ctx, []string{issueRef(1).Repo}, nil); err != nil || len(got) != 0 {
		t.Errorf("without versions: %+v, %v", got, err)
	}
}
