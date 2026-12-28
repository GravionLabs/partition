package report

import (
	"strings"
	"testing"
	"time"

	"github.com/GravionLabs/partition/internal/events"
	"github.com/GravionLabs/partition/internal/flow"
	"github.com/GravionLabs/partition/internal/store"
)

func TestFigureOf(t *testing.T) {
	for named, want := range map[string]string{
		"handovers":                            "handovers_per_merged_item",
		"Conflicts per merged item":            "conflicts_per_merged_item",
		"cost_usd_per_merged_item":             "cost_usd_per_merged_item",
		"`median_lead_seconds`":                "median_lead_seconds",
		"Lost leases":                          "lease_losses_per_merged_item",
		"merged_items":                         "",
		"":                                     "",
		"conflicts_with_files_per_merged_item": "",
	} {
		if got, ok := FigureOf(named); got != want || ok != (want != "") {
			t.Errorf("%q: %q %v, want %q", named, got, ok, want)
		}
	}
}

// The observe prompt names the figures a session may give.
func TestThePromptOfAnObservationNamesTheFigures(t *testing.T) {
	prompt := flow.Policy{PromptsAtJob: true}.Prompt("observe")
	for _, f := range effectFigures {
		if !strings.Contains(prompt, "`"+f.key+"`") {
			t.Errorf("the prompt lacks %s", f.key)
		}
	}
}

// merges merges n items at a minute, each with the given number of handovers
// before.
func (w *world) merges(m, from, n, handovers int) {
	w.t.Helper()
	for i := range n {
		item := store.ItemRef{Repo: repo, Number: from + i}
		w.accept(m, item)
		for range handovers {
			w.step(m, item, "handover")
			w.step(m, item, "implement")
		}
		w.at(m, item, events.SourceGitHub, events.PullMerged, `{"pull":1}`)
		w.step(m, item, "merged")
	}
}

func (w *world) effect(q EffectQuery) Effect {
	w.t.Helper()
	q.Repo, q.Before, q.After, q.Span = repo, minute(100), minute(200), 100*time.Minute
	got, err := w.effectOf(q)
	w.must(err)
	return got
}

func TestTheEffectOnAFigureNeedsEnoughMergedItems(t *testing.T) {
	for name, c := range map[string]struct {
		before, after int
		direction     string
		want          string
	}{
		"fewer handovers, down": {1, 0, DirectionDown, EffectBetter},
		"fewer handovers, up":   {1, 0, DirectionUp, EffectWorse},
		"more handovers, down":  {0, 1, DirectionDown, EffectWorse},
		"more handovers, up":    {0, 1, DirectionUp, EffectBetter},
		"nothing moved":         {1, 1, DirectionDown, EffectWorse},
	} {
		t.Run(name, func(t *testing.T) {
			w := newWorld(t)
			w.merges(10, 100, 10, c.before)
			w.periodEndsHere(100)
			w.merges(210, 200, 10, c.after)
			got := w.effect(EffectQuery{Figure: "handovers_per_merged_item", Direction: c.direction})
			if got.Result != c.want || got.Before.Merged != 10 || got.After.Merged != 10 ||
				*got.Before.Value != float64(c.before) || *got.After.Value != float64(c.after) {
				t.Fatalf("%+v", got)
			}
		})
	}
	for name, n := range map[string][2]int{"before": {9, 10}, "after": {10, 9}, "both empty": {0, 0}} {
		t.Run("too few "+name, func(t *testing.T) {
			w := newWorld(t)
			w.merges(10, 100, n[0], 1)
			w.periodEndsHere(100)
			w.merges(210, 200, n[1], 0)
			got := w.effect(EffectQuery{Figure: "handovers_per_merged_item", Direction: DirectionDown})
			if got.Result != EffectTooFew || got.Before.Merged != n[0] || got.After.Merged != n[1] {
				t.Fatalf("%+v", got)
			}
			if text := got.Markdown(); !strings.Contains(text, "**too few items to tell**") ||
				!strings.Contains(text, "at least 10 merged items") {
				t.Errorf("%s", text)
			}
		})
	}
}

func TestTheEffectOnTheConflictsWithAFile(t *testing.T) {
	w := newWorld(t)
	one := store.ItemRef{Repo: repo, Number: 1}
	w.accept(0, one)
	w.solve(5, one, `{"conflict_files":["a.go"]}`)
	w.solve(6, one, `{"conflict_files":["b.go","a.go"]}`)
	w.solve(7, one, `{"conflict_files":["other.go"]}`)
	w.merges(10, 100, 10, 0)
	w.periodEndsHere(100)
	w.solve(205, one, `{"conflict_files":["a.go"]}`)
	w.merges(210, 200, 10, 0)
	w.periodEndsHere(300)
	w.solve(305, one, `{"conflict_files":["a.go"]}`)

	got := w.effect(EffectQuery{Figure: FigureFileConflicts, Files: []string{"a.go"}, Direction: DirectionDown})
	if got.Result != EffectBetter || *got.Before.Value != 0.2 || *got.After.Value != 0.1 {
		t.Fatalf("%+v before %v after %v", got, *got.Before.Value, *got.After.Value)
	}
	for _, want := range []string{"| Merged items | 10 | 10 |", "| Conflicts with the files per merged item | 0.20 | 0.10 |",
		"Files: `a.go`", "Expected direction: down. Result: **better**.", "Other changes of the same time also count"} {
		if !strings.Contains(got.Markdown(), want) {
			t.Errorf("lacks %q:\n%s", want, got.Markdown())
		}
	}
}
