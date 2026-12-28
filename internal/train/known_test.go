package train_test

import (
	"slices"
	"testing"
	"time"

	"github.com/GravionLabs/partition/internal/train"
)

// afterSplit is a train of #1 and #2 whose tree "both" failed twice in train 1
// and whose first half is merged: train 3, of #2 alone, is to be built.
func afterSplit(t *testing.T) (train.State, []train.Decision) {
	t.Helper()
	return tell(t, train.State{Base: "main", Head: "base", Size: 2, WaitSeconds: 600},
		train.Event{Kind: train.EventBoard, Pull: 1, Head: "a"},
		train.Event{Kind: train.EventBoard, Pull: 2, Head: "b"},
		train.Event{Kind: train.EventBuilt, Train: 1, Commit: "c1", Tree: "both"},
		train.Event{Kind: train.EventChecked, Train: 1, Commit: "c1", Attempt: 1, Failed: []string{"unit"}},
		train.Event{Kind: train.EventChecked, Train: 1, Commit: "c1", Attempt: 2, Failed: []string{"verify"}},
		train.Event{Kind: train.EventBuilt, Train: 2, Commit: "c2", Tree: "first"},
		train.Event{Kind: train.EventChecked, Train: 2, Commit: "c2", Attempt: 1, Green: true},
		train.Event{Kind: train.EventMerged, Train: 2, Pull: 1, Commit: "m1"},
	)
}

// tell hands over the events, each a minute after the one before, and returns
// what the last one decided. The state is stored and read after each.
func tell(t *testing.T, s train.State, events ...train.Event) (train.State, []train.Decision) {
	t.Helper()
	at := time.Date(2030, 1, 2, 8, 0, 0, 0, time.UTC)
	if s.HeadAt.After(at) {
		at = s.HeadAt
	}
	var out []train.Decision
	for _, ev := range events {
		at = at.Add(time.Minute)
		ev.Time = at
		s, out = train.Decide(s, ev)
		s = readBack(t, s)
	}
	return s, out
}

func kinds(decisions []train.Decision) []string {
	var out []string
	for _, d := range decisions {
		out = append(out, d.Kind)
	}
	return out
}

func TestTheBuildAfterASplitNamesTheTreesThatFailed(t *testing.T) {
	_, decisions := afterSplit(t)
	i := slices.IndexFunc(decisions, func(d train.Decision) bool { return d.Kind == train.DecisionBuild })
	if i < 0 || !slices.Equal(decisions[i].Known, []string{"both"}) {
		t.Fatalf("decided %s, want a build that knows the tree", encode(t, decisions))
	}
}

func TestAKnownTreeLeavesThePullRequestOutWithTheChecksOfTheSecondRun(t *testing.T) {
	s, _ := afterSplit(t)
	s, decisions := tell(t, s, train.Event{Kind: train.EventBuilt, Train: 3, Commit: "c3", Tree: "both"})
	if got := kinds(decisions); !slices.Equal(got, []string{train.DecisionKnown, train.DecisionLeftOut, train.DecisionClose}) {
		t.Fatalf("decided %s", encode(t, decisions))
	}
	if d := decisions[0]; d.Train != 3 || d.From != 1 || !slices.Equal(d.Checks, []string{"verify"}) {
		t.Errorf("known: %s", encode(t, d))
	}
	if d := decisions[1]; d.Pull != 2 || d.Code != train.CodeRed || !slices.Equal(d.Checks, []string{"verify"}) {
		t.Errorf("left out: %s", encode(t, d))
	}
	if s.Train != nil {
		t.Errorf("the train and its trees are kept: %s", encode(t, s))
	}
}

func TestATreeThatIsNotKnownIsTested(t *testing.T) {
	for name, tree := range map[string]string{
		"another tree":              "other",
		"the tree of the green one": "first",
		"a tree nobody named":       "",
	} {
		s, _ := afterSplit(t)
		s, decisions := tell(t, s, train.Event{Kind: train.EventBuilt, Train: 3, Commit: "c3", Tree: tree})
		if got := kinds(decisions); !slices.Equal(got, []string{train.DecisionCheck}) || s.Train.Phase != train.PhaseTesting {
			t.Errorf("%s: decided %s", name, encode(t, decisions))
		}
	}
}

// The next train tests the same tree: what failed is forgotten with the train.
func TestAChangedHeadIsTestedAlsoWithTheTreeThatFailed(t *testing.T) {
	s, _ := afterSplit(t)
	s, _ = tell(t, s,
		train.Event{Kind: train.EventHeadChanged, Pull: 2, Head: "b2"},
		train.Event{Kind: train.EventBoard, Pull: 2, Head: "b2"},
		train.Event{Kind: train.EventBoard, Pull: 3, Head: "c"},
	)
	if s.Train == nil || len(s.Train.Known) != 0 {
		t.Fatalf("state %s, want a new train that knows no tree", encode(t, s))
	}
	_, decisions := tell(t, s, train.Event{Kind: train.EventBuilt, Train: s.Train.Number, Commit: "c4", Tree: "both"})
	if got := kinds(decisions); !slices.Equal(got, []string{train.DecisionCheck}) {
		t.Errorf("decided %s, want the checks", encode(t, decisions))
	}
}

// The version before stored no tree of the build under test: no tree is known
// then, and none matches a build without one.
func TestAStateWithoutTreesGoesOnAsBefore(t *testing.T) {
	at := time.Date(2030, 1, 2, 7, 0, 0, 0, time.UTC)
	s := train.State{Base: "main", Head: "base", Size: 2, Last: 1, Train: &train.Train{
		Number: 1, Phase: train.PhaseTesting, Commit: "c1", Attempt: 2, Failed: []string{"verify"},
		Groups: [][]train.Car{{{Pull: 1, Head: "a", Boarded: at}, {Pull: 2, Head: "b", Boarded: at}}},
	}}
	s, _ = tell(t, s, train.Event{Kind: train.EventChecked, Train: 1, Commit: "c1", Attempt: 2, Failed: []string{"verify"}})
	if s.Train == nil || s.Train.Number != 2 || len(s.Train.Known) != 0 {
		t.Fatalf("state %s, want the first half and no known tree", encode(t, s))
	}
	_, decisions := tell(t, s, train.Event{Kind: train.EventBuilt, Train: 2, Commit: "c2"})
	if got := kinds(decisions); !slices.Equal(got, []string{train.DecisionCheck}) {
		t.Errorf("decided %s, want the checks", encode(t, decisions))
	}
}
