package train_test

import (
	"fmt"
	"math/rand/v2"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/GravionLabs/partition/internal/train"
)

// host is a simulated code host with the driver of a train: it holds the pull
// requests and the base, carries out the decisions and reports the events in
// the order in which things happened.
type host struct {
	t   *testing.T
	rnd *rand.Rand
	now time.Time

	base  string
	trees map[string][]string // what a commit holds, in the order it came in
	green [][]string          // the trees with a green run
	heads map[int]int         // the number of the head of a pull request
	open  map[int]bool
	twice map[string]bool // the trees whose checks failed twice
	bad   map[string]bool // heads that fail the checks by themselves
	pair  map[string]bool // heads that fail the checks only together with another of these
	no    map[string]bool // heads the host refuses to merge
	n     int

	queue []train.Event    // not yet told to the train
	told  []train.Event    // told, to be told again
	tasks []train.Decision // not yet carried out
	wake  time.Time        // the newest DecisionWait

	state   train.State
	running int // the number of the open train
	codes   map[train.Code]int
}

func newHost(t *testing.T, seed uint64, codes map[train.Code]int) *host {
	rnd := rand.New(rand.NewPCG(seed, 3))
	return &host{
		t: t, rnd: rnd, now: time.Date(2030, 1, 2, 8, 0, 0, 0, time.UTC), codes: codes,
		base: "base0", trees: map[string][]string{"base0": nil},
		twice: map[string]bool{}, heads: map[int]int{}, open: map[int]bool{}, bad: map[string]bool{}, pair: map[string]bool{}, no: map[string]bool{},
		state: train.State{Base: "main", Head: "base0", Size: 1 + rnd.IntN(4), WaitSeconds: int64(rnd.IntN(600))},
	}
}

func (h *host) commit(holds []string) string {
	h.n++
	id := fmt.Sprintf("c%d", h.n)
	h.trees[id] = holds
	return id
}

// tree names what a commit holds, in whatever order it came in.
func (h *host) tree(commit string) string {
	return strings.Join(slices.Sorted(slices.Values(h.trees[commit])), " ")
}

func (h *host) head(pull int) string { return fmt.Sprintf("p%d@%d", pull, h.heads[pull]) }

func (h *host) newHead(pull int) {
	h.heads[pull]++
	switch head := h.head(pull); {
	case h.rnd.IntN(8) == 0:
		h.bad[head] = true
	case h.rnd.IntN(8) == 0:
		h.pair[head] = true
	case h.rnd.IntN(20) == 0:
		h.no[head] = true
	}
}

func (h *host) happens(ev train.Event) {
	h.now = h.now.Add(time.Duration(1+h.rnd.IntN(90)) * time.Second)
	ev.Time = h.now
	h.queue = append(h.queue, ev)
}

// external is something a person or another hand does.
func (h *host) external() {
	pull := 1 + h.rnd.IntN(12)
	switch k := h.rnd.IntN(10); {
	case k < 6:
		if _, known := h.heads[pull]; !known {
			h.newHead(pull)
			h.open[pull] = true
		}
		if h.open[pull] {
			h.happens(train.Event{Kind: train.EventBoard, Pull: pull, Head: h.head(pull)})
		}
	case k == 6:
		if h.open[pull] {
			h.newHead(pull)
			h.happens(train.Event{Kind: train.EventHeadChanged, Pull: pull, Head: h.head(pull)})
		}
	case k == 7:
		if h.open[pull] {
			h.happens(train.Event{Kind: train.EventWithdraw, Pull: pull})
		}
	case k == 8:
		h.n++
		h.base = h.commit(append(slices.Clone(h.trees[h.base]), fmt.Sprintf("other%d", h.n)))
		h.happens(train.Event{Kind: train.EventBaseMoved, Commit: h.base})
	}
}

// carryOut does one of the tasks.
func (h *host) carryOut() {
	i := h.rnd.IntN(len(h.tasks))
	d := h.tasks[i]
	h.tasks = slices.Delete(h.tasks, i, i+1)
	switch d.Kind {
	case train.DecisionBuild:
		holds := slices.Clone(h.trees[d.BaseCommit])
		var conflicts []int
		for _, c := range d.Cars {
			if h.rnd.IntN(10) == 0 {
				conflicts = append(conflicts, c.Pull)
				continue
			}
			holds = append(holds, c.Head)
		}
		ev := train.Event{Kind: train.EventBuilt, Train: d.Train, Conflicts: conflicts}
		if len(conflicts) < len(d.Cars) {
			ev.Commit = h.commit(holds)
			ev.Tree = h.tree(ev.Commit)
		}
		h.happens(ev)
	case train.DecisionCheck:
		holds := h.trees[d.Commit]
		together, red := 0, h.rnd.IntN(10) == 0 // flaky
		for _, x := range holds {
			red = red || h.bad[x]
			if h.pair[x] {
				together++
			}
		}
		red = red || together > 1
		ev := train.Event{Kind: train.EventChecked, Train: d.Train, Commit: d.Commit, Attempt: d.Attempt, Green: !red}
		if red {
			ev.Failed = []string{"verify"}
			if d.Attempt == 2 {
				h.twice[h.tree(d.Commit)] = true
			}
		} else {
			h.green = append(h.green, holds)
		}
		h.happens(ev)
	case train.DecisionMerge:
		if d.BaseCommit != h.base || !h.open[d.Pull] || h.head(d.Pull) != d.Head || h.no[d.Head] {
			h.happens(train.Event{Kind: train.EventMergeFailed, Train: d.Train, Pull: d.Pull, Error: "refused"})
			return
		}
		lands := append(slices.Clone(h.trees[h.base]), d.Head)
		if !slices.ContainsFunc(h.green, func(tree []string) bool {
			return len(tree) >= len(lands) && slices.Equal(tree[:len(lands)], lands)
		}) {
			h.t.Fatalf("%s is merged into %v without a green run of that tree", d.Head, h.trees[h.base])
		}
		h.base = h.commit(lands)
		h.open[d.Pull] = false
		h.happens(train.Event{Kind: train.EventMerged, Train: d.Train, Pull: d.Pull, Commit: h.base})
	}
}

type boarding struct {
	pull int
	at   time.Time
}

func boardings(s train.State) []boarding {
	cars := slices.Clone(s.Waiting)
	if s.Train != nil {
		cars = append(cars, slices.Concat(s.Train.Groups...)...)
	}
	var all []boarding
	for _, c := range cars {
		all = append(all, boarding{c.Pull, c.Boarded})
	}
	return all
}

// tell hands the event to the train and holds what it decides to the rules.
func (h *host) tell(ev train.Event) {
	t := h.t
	next, decisions := train.Decide(h.state, ev)

	// Every pull request that got on is still on, or is said to be off.
	after := boardings(next)
	gone, off := map[int]bool{}, map[int]bool{}
	for _, b := range boardings(h.state) {
		if !slices.Contains(after, b) {
			gone[b.pull] = true
		}
	}
	for _, d := range decisions {
		sound(t, d)
		h.codes[d.Code]++
		switch d.Kind {
		case train.DecisionMerged, train.DecisionLeftOut, train.DecisionWithdrawn:
			if off[d.Pull] {
				t.Fatalf("#%d ends twice: %s", d.Pull, encode(t, decisions))
			}
			off[d.Pull] = true
		case train.DecisionBuild:
			if h.running != 0 {
				t.Fatalf("train %d is built while train %d runs", d.Train, h.running)
			}
			h.running = d.Train
			h.tasks = append(h.tasks, d)
		case train.DecisionCheck, train.DecisionMerge:
			if d.Train != h.running {
				t.Fatalf("%s for train %d while train %d runs", d.Kind, d.Train, h.running)
			}
			h.tasks = append(h.tasks, d)
		case train.DecisionClose:
			if d.Train != h.running {
				t.Fatalf("train %d is closed while train %d runs", d.Train, h.running)
			}
			h.running = 0
		case train.DecisionKnown:
			if !h.twice[h.tree(d.Commit)] {
				t.Fatalf("the tree %q never failed twice: %s", h.tree(d.Commit), encode(t, d))
			}
		case train.DecisionWait:
			h.wake = d.At
		}
	}
	for pull := range gone {
		if !off[pull] {
			t.Fatalf("#%d is lost by %s: %s", pull, encode(t, ev), encode(t, h.state))
		}
	}
	for pull := range off {
		if !gone[pull] {
			t.Fatalf("#%d ends and was not on: %s", pull, encode(t, ev))
		}
	}
	if (next.Train == nil) != (h.running == 0) {
		t.Fatalf("train %d is open, the state has %s", h.running, encode(t, next))
	}
	h.state = readBack(t, next)
}

func (h *host) deliver() {
	ev := h.queue[0]
	h.queue = h.queue[1:]
	h.tell(ev)
	h.told = append(h.told, ev)
}

func TestRandomRuns(t *testing.T) {
	codes := map[train.Code]int{}
	for seed := range uint64(400) {
		h := newHost(t, seed, codes)
		for range 400 {
			switch k := h.rnd.IntN(20); {
			case k < 6 && len(h.queue) > 0:
				h.deliver()
			case k < 11 && len(h.tasks) > 0:
				h.carryOut()
			case k == 11 && len(h.told) > 0:
				ev := h.told[h.rnd.IntN(len(h.told))]
				next, decisions := train.Decide(h.state, ev)
				if len(decisions) > 0 || encode(t, next) != encode(t, h.state) {
					t.Fatalf("seed %d: %s again decides %s in %s", seed, encode(t, ev), encode(t, decisions), encode(t, h.state))
				}
			case k == 12:
				h.happens(train.Event{Kind: train.EventTime})
			case k > 12:
				h.external()
			}
			if t.Failed() {
				t.Fatalf("seed %d", seed)
			}
		}
		// Nothing more happens from outside, so every train ends.
		for i := 0; ; i++ {
			if i > 2000 {
				t.Fatalf("seed %d: the train does not end: %s", seed, encode(t, h.state))
			}
			switch {
			case len(h.queue) > 0:
				h.deliver()
			case len(h.tasks) > 0:
				h.carryOut()
			case h.state.Train == nil && len(h.state.Waiting) > 0:
				// Only the newest wait of the train wakes it.
				if h.wake.After(h.now) {
					h.now = h.wake
				}
				h.happens(train.Event{Kind: train.EventTime})
				h.deliver()
				if h.state.Train == nil {
					t.Fatalf("seed %d: nothing leaves at %s: %s", seed, h.wake, encode(t, h.state))
				}
			default:
				i = -1
			}
			if i < 0 {
				break
			}
		}
		if h.state.Train != nil || len(h.state.Waiting) > 0 {
			t.Fatalf("seed %d: left over: %s", seed, encode(t, h.state))
		}
	}
	for _, code := range train.Codes() {
		if codes[code] == 0 {
			t.Errorf("no random run decides %q", code)
		}
	}
}
