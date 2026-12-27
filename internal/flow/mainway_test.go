package flow_test

import (
	"slices"
	"strconv"
	"testing"

	"github.com/GravionLabs/partition/internal/flow"
)

// TestMainWayLeadsFromTheStartToAnEnd holds the main way of every flow and
// version to one chain without a gap: from its start to an end, or to handover
// where the flow leads to no other end without a disturbance.
func TestMainWayLeadsFromTheStartToAnEnd(t *testing.T) {
	for _, f := range flow.Builtin().All() {
		t.Run(f.Name()+"-v"+strconv.Itoa(f.Version()), func(t *testing.T) {
			d := f.(flow.Describer).Describe()
			kinds := map[string]flow.StepKind{}
			var at string
			for _, s := range d.Steps {
				kinds[s.Name] = s.Kind
				if s.Kind == flow.StepKindStart {
					at = s.Name
				}
			}
			next := map[string]string{}
			endReached := false
			for _, tr := range d.Transitions {
				if !tr.Disturbance && kinds[tr.To] == flow.StepKindEnd {
					endReached = true
				}
				if !tr.Main {
					continue
				}
				if tr.Disturbance {
					t.Errorf("%s to %s: a disturbance is a main way", tr.From, tr.To)
				}
				if to, ok := next[tr.From]; ok {
					t.Errorf("%s has two main ways: to %s and %s", tr.From, to, tr.To)
				}
				next[tr.From] = tr.To
			}
			walked := []string{at}
			for next[at] != "" && !slices.Contains(walked, next[at]) {
				at = next[at]
				walked = append(walked, at)
			}
			if len(walked) != len(next)+1 {
				t.Errorf("main ways %v are not one chain from the start: walked %v", next, walked)
			}
			if kinds[at] != flow.StepKindEnd && (at != flow.StepHandover || endReached) {
				t.Errorf("the main way %v ends at %s", walked, at)
			}
		})
	}
}
