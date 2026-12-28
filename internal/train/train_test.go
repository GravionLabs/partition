package train_test

import (
	"encoding/json"
	"flag"
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/GravionLabs/partition/internal/train"
)

var update = flag.Bool("update", false, "write the decisions and states of testdata/train from the code")

const fixtures = "../../testdata/train"

// cases are the fixtures the folder has to hold.
var cases = []string{
	"green", "flaky", "red-one-of-two", "red-one-of-three", "two-at-fault", "conflict", "moved-base",
	"changed-head", "withdrawn", "leaves-by-wait", "all-left-out", "merge-under-way", "merge-refused",
	"known-tree", "known-tree-of-several",
}

type fixture struct {
	About string      `json:"about"`
	State train.State `json:"state"`
	Steps []step      `json:"steps"`
}

type step struct {
	Event     train.Event      `json:"event"`
	Decisions []train.Decision `json:"decisions,omitempty"`
	State     train.State      `json:"state"`
}

func load(t *testing.T, path string) fixture {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var f fixture
	d := json.NewDecoder(strings.NewReader(string(data)))
	d.DisallowUnknownFields()
	if err := d.Decode(&f); err != nil {
		t.Fatalf("%s: %v", path, err)
	}
	return f
}

func paths(t *testing.T) []string {
	t.Helper()
	all, err := filepath.Glob(filepath.Join(fixtures, "*.json"))
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, p := range all {
		names = append(names, strings.TrimSuffix(filepath.Base(p), ".json"))
	}
	for _, want := range cases {
		if !slices.Contains(names, want) {
			t.Errorf("there is no fixture %q", want)
		}
	}
	return all
}

func encode(t *testing.T, v any) string {
	t.Helper()
	data, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

// readBack writes a value as JSON and reads it, and fails when that loses
// anything.
func readBack[T any](t *testing.T, v T) T {
	t.Helper()
	var back T
	if err := json.Unmarshal([]byte(encode(t, v)), &back); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(back, v) {
		t.Fatalf("read back as %+v, want %+v", back, v)
	}
	return back
}

func TestFixtures(t *testing.T) {
	for _, path := range paths(t) {
		t.Run(filepath.Base(path), func(t *testing.T) {
			f := load(t, path)
			state := f.State
			for i, s := range f.Steps {
				before := encode(t, state)
				next, decisions := train.Decide(state, readBack(t, s.Event))
				if encode(t, state) != before {
					t.Fatalf("step %d: the state that came in was changed", i)
				}
				for _, d := range decisions {
					readBack(t, d)
					sound(t, d)
				}
				if *update {
					f.Steps[i].Decisions, f.Steps[i].State = decisions, next
				} else {
					if got, want := encode(t, decisions), encode(t, s.Decisions); got != want {
						t.Fatalf("step %d, %s:\n got %s\nwant %s", i, s.Event.Kind, got, want)
					}
					if got, want := encode(t, next), encode(t, s.State); got != want {
						t.Fatalf("step %d, %s, state:\n got %s\nwant %s", i, s.Event.Kind, got, want)
					}
				}
				state = readBack(t, next)
			}
			if *update {
				data, err := json.MarshalIndent(f, "", " ")
				if err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(path, append(data, '\n'), 0o644); err != nil {
					t.Fatal(err)
				}
			}
		})
	}
}

// sound checks what every decision carries.
func sound(t *testing.T, d train.Decision) {
	t.Helper()
	if !slices.Contains(train.Codes(), d.Code) {
		t.Errorf("%s has the code %q, which is not listed", d.Kind, d.Code)
	}
	if !strings.HasSuffix(d.Reason, ".") || len(strings.Fields(d.Reason)) < 3 {
		t.Errorf("%s %s has the reason %q, want a sentence", d.Kind, d.Code, d.Reason)
	}
}

// TestAnEventThatComesTwiceChangesNothing gives every event of the fixtures
// once more, right after it and after all that follow.
func TestAnEventThatComesTwiceChangesNothing(t *testing.T) {
	for _, path := range paths(t) {
		f := load(t, path)
		state := f.State
		var seen []train.Event
		for i, s := range f.Steps {
			state, _ = train.Decide(state, s.Event)
			seen = append(seen, s.Event)
			for _, ev := range seen {
				next, decisions := train.Decide(state, ev)
				if len(decisions) > 0 || encode(t, next) != encode(t, state) {
					t.Errorf("%s: after step %d the event %s again decides %s", path, i, encode(t, ev), encode(t, decisions))
				}
			}
		}
	}
}

// TestANewEventNeedsALaterTime holds what a driver keeps: an event with the
// time of the one before it may be taken for one that comes again, and the
// least later time makes it count.
func TestANewEventNeedsALaterTime(t *testing.T) {
	at := time.Date(2030, 1, 2, 8, 0, 0, 0, time.UTC)
	later := at.Add(time.Nanosecond)
	run := func(state train.State, events ...train.Event) train.State {
		for _, ev := range events {
			state, _ = train.Decide(state, ev)
		}
		return state
	}
	ignored := func(state train.State, ev train.Event) {
		t.Helper()
		next, decisions := train.Decide(state, ev)
		if len(decisions) > 0 || encode(t, next) != encode(t, state) {
			t.Errorf("%s decides %s", encode(t, ev), encode(t, decisions))
		}
	}
	empty := train.State{Base: "main", Head: "base", Size: 1}

	// The base moves in the same second as a merge of the train.
	two := empty
	two.Size, two.WaitSeconds = 2, 600
	merged := run(two,
		train.Event{Kind: train.EventBoard, Time: at.Add(-3 * time.Minute), Pull: 1, Head: "a"},
		train.Event{Kind: train.EventBoard, Time: at.Add(-3 * time.Minute).Add(time.Nanosecond), Pull: 2, Head: "b"},
		train.Event{Kind: train.EventBuilt, Time: at.Add(-2 * time.Minute), Train: 1, Commit: "tree"},
		train.Event{Kind: train.EventChecked, Time: at.Add(-time.Minute), Train: 1, Commit: "tree", Attempt: 1, Green: true},
		train.Event{Kind: train.EventMerged, Time: at, Train: 1, Pull: 1, Commit: "m1"},
	)
	moved := train.Event{Kind: train.EventBaseMoved, Time: at, Commit: "other"}
	ignored(merged, moved)
	moved.Time = later
	state := run(merged, moved, train.Event{Kind: train.EventMergeFailed, Time: at.Add(time.Second), Train: 1, Pull: 2})
	if state.Head != "other" || state.Train == nil || state.Train.Number != 2 || len(state.Train.Groups[0]) != 1 {
		t.Errorf("after the move: %s", encode(t, state))
	}

	// A pull request gets on again in the same second as its head changed.
	changed := run(empty,
		train.Event{Kind: train.EventBoard, Time: at.Add(-time.Minute), Pull: 1, Head: "a"},
		train.Event{Kind: train.EventHeadChanged, Time: at, Pull: 1, Head: "b"},
	)
	board := train.Event{Kind: train.EventBoard, Time: at, Pull: 1, Head: "b"}
	ignored(changed, board)
	board.Time = later
	state = run(changed, board)
	if state.Train == nil || state.Train.Groups[0][0].Head != "b" {
		t.Errorf("after getting on again: %s", encode(t, state))
	}
}

// TestAnEventAboutATrainThatEndedChangesNothing also holds late events of a
// build that was replaced, long after the waiting time.
func TestAnEventAboutATrainThatEndedChangesNothing(t *testing.T) {
	at := time.Date(2030, 1, 2, 8, 0, 0, 0, time.UTC)
	state := train.State{Base: "main", Head: "base", Size: 2, WaitSeconds: 600}
	for _, ev := range []train.Event{
		{Kind: train.EventBoard, Time: at, Pull: 1, Head: "a"},
		{Kind: train.EventBoard, Time: at, Pull: 2, Head: "b"},
		{Kind: train.EventBaseMoved, Time: at.Add(time.Minute), Commit: "other"},
		{Kind: train.EventBoard, Time: at.Add(time.Minute), Pull: 3, Head: "c"},
	} {
		state, _ = train.Decide(state, ev)
	}
	if state.Train == nil || state.Train.Number != 2 || len(state.Waiting) != 1 {
		t.Fatalf("state %s", encode(t, state))
	}
	late := at.Add(time.Hour)
	for _, ev := range []train.Event{
		{Kind: train.EventBuilt, Time: late, Train: 1, Commit: "tree"},
		{Kind: train.EventChecked, Time: late, Train: 1, Commit: "tree", Attempt: 1, Green: true},
		{Kind: train.EventMerged, Time: late, Train: 1, Pull: 1, Commit: "m"},
		{Kind: train.EventMergeFailed, Time: late, Train: 1, Pull: 1},
		{Kind: train.EventWithdraw, Time: late, Pull: 9},
		{Kind: train.EventHeadChanged, Time: late, Pull: 1, Head: "a"},
		{Kind: train.EventBaseMoved, Time: late, Commit: "other"},
		{Kind: "unknown", Time: late},
	} {
		next, decisions := train.Decide(state, ev)
		if len(decisions) > 0 || encode(t, next) != encode(t, state) {
			t.Errorf("%s decides %s", encode(t, ev), encode(t, decisions))
		}
	}
}

func TestEveryCodeIsListedAndDecided(t *testing.T) {
	declared := map[train.Code]bool{}
	file, err := parser.ParseFile(token.NewFileSet(), "train.go", nil, 0)
	if err != nil {
		t.Fatal(err)
	}
	ast.Inspect(file, func(n ast.Node) bool {
		v, ok := n.(*ast.ValueSpec)
		if ok && len(v.Names) == 1 && strings.HasPrefix(v.Names[0].Name, "Code") && len(v.Values) == 1 {
			text, err := strconv.Unquote(v.Values[0].(*ast.BasicLit).Value)
			if err != nil {
				t.Fatal(err)
			}
			declared[train.Code(text)] = true
		}
		return true
	})
	decided := map[train.Code]bool{}
	for _, path := range paths(t) {
		for _, s := range load(t, path).Steps {
			for _, d := range s.Decisions {
				decided[d.Code] = true
			}
		}
	}
	for _, code := range train.Codes() {
		if !declared[code] {
			t.Errorf("%q is listed and not declared", code)
		}
		if !decided[code] {
			t.Errorf("no fixture has a decision with the code %q", code)
		}
	}
	if len(declared) != len(train.Codes()) {
		t.Errorf("%d codes are declared and %d listed", len(declared), len(train.Codes()))
	}
}

// TestThePackageImportsNothingOfTheRepositoryAndReadsNoClock holds the rules to
// no I/O: they import only these packages of the standard library.
func TestThePackageImportsNothingOfTheRepositoryAndReadsNoClock(t *testing.T) {
	allowed := []string{"fmt", "maps", "slices", "strconv", "strings", "time"}
	clock := []string{"Now", "Since", "Until", "Sleep", "After", "AfterFunc", "Tick", "NewTimer", "NewTicker"}
	files, err := filepath.Glob("*.go")
	if err != nil {
		t.Fatal(err)
	}
	checked := 0
	for _, name := range files {
		if strings.HasSuffix(name, "_test.go") {
			continue
		}
		checked++
		file, err := parser.ParseFile(token.NewFileSet(), name, nil, 0)
		if err != nil {
			t.Fatal(err)
		}
		for _, imp := range file.Imports {
			path, err := strconv.Unquote(imp.Path.Value)
			if err != nil {
				t.Fatal(err)
			}
			if !slices.Contains(allowed, path) {
				t.Errorf("%s imports %s", name, path)
			}
		}
		ast.Inspect(file, func(n ast.Node) bool {
			if s, ok := n.(*ast.SelectorExpr); ok {
				if x, ok := s.X.(*ast.Ident); ok && x.Name == "time" && slices.Contains(clock, s.Sel.Name) {
					t.Errorf("%s reads a clock: time.%s", name, s.Sel.Name)
				}
			}
			return true
		})
	}
	if checked == 0 {
		t.Fatal("no source was checked")
	}
}
