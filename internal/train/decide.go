package train

import (
	"fmt"
	"maps"
	"slices"
	"strings"
	"time"
)

// Decide returns the state after the event and what follows from it. It leaves
// s as it is. An event that comes twice, one about a train that is over and one
// of an unknown kind change nothing.
func Decide(s State, ev Event) (State, []Decision) {
	m := machine{s: clone(s), now: ev.Time}
	if !m.apply(ev) {
		return s, nil
	}
	m.depart()
	// An empty list is none, so that a state reads back as it was written.
	if len(m.s.Waiting) == 0 {
		m.s.Waiting = nil
	}
	if at, ok := alarm(m.s); ok {
		if before, had := alarm(s); !had || !before.Equal(at) {
			m.say(Decision{Kind: DecisionWait, Code: CodeWaiting, At: at,
				Reason: "The train is not full, so it waits for more until its time to leave."})
		}
	}
	return m.s, m.out
}

// alarm is when the waiting pull requests leave by their waiting time.
func alarm(s State) (time.Time, bool) {
	if s.Train != nil || len(s.Waiting) == 0 {
		return time.Time{}, false
	}
	return s.Waiting[0].Boarded.Add(time.Duration(s.WaitSeconds) * time.Second), true
}

func clone(s State) State {
	s.Waiting = slices.Clone(s.Waiting)
	s.Ended = maps.Clone(s.Ended)
	if s.Train != nil {
		t := *s.Train
		t.Failed = slices.Clone(t.Failed)
		t.Known = slices.Clone(t.Known)
		t.Groups = slices.Clone(t.Groups)
		for i := range t.Groups {
			t.Groups[i] = slices.Clone(t.Groups[i])
		}
		s.Train = &t
	}
	return s
}

type machine struct {
	s   State
	now time.Time
	out []Decision
}

func (m *machine) say(d Decision) { m.out = append(m.out, d) }

// apply takes in the event and reports whether it counts.
func (m *machine) apply(ev Event) bool {
	switch ev.Kind {
	case EventBoard:
		return m.board(ev)
	case EventTime:
		at, ok := alarm(m.s)
		return ok && !ev.Time.Before(at)
	case EventBuilt:
		return m.built(ev)
	case EventChecked:
		return m.checked(ev)
	case EventMerged:
		return m.merged(ev)
	case EventMergeFailed:
		return m.mergeFailed(ev)
	case EventHeadChanged:
		return m.off(ev, CodeHeadChanged)
	case EventWithdraw:
		return m.off(ev, CodeWithdrawn)
	case EventBaseMoved:
		return m.baseMoved(ev)
	}
	return false
}

func (m *machine) board(ev Event) bool {
	if ev.Pull <= 0 || ev.Head == "" {
		return false
	}
	on := false
	waiting := m.waiting(ev.Pull)
	if waiting >= 0 {
		c := m.s.Waiting[waiting]
		if c.Head == ev.Head || ev.Time.Before(c.Boarded) {
			return false
		}
		on = true
	}
	if g, i := m.aboard(ev.Pull); g >= 0 {
		c := m.s.Train.Groups[g][i]
		switch {
		case ev.Time.Before(c.Boarded):
			return false
		case c.Leaving != "" && !ev.Time.After(c.Boarded):
			return false
		case c.Leaving == "" && c.Head == ev.Head:
			return false
		}
		on = true
	}
	if ended, ok := m.s.Ended[ev.Pull]; !on && ok && !ev.Time.After(ended) {
		return false
	}
	// A pull request that is on with another head has changed it.
	m.off(Event{Kind: EventHeadChanged, Time: ev.Time, Pull: ev.Pull, Head: ev.Head}, CodeHeadChanged)
	m.s.Waiting = append(m.s.Waiting, Car{Pull: ev.Pull, Head: ev.Head, Boarded: ev.Time})
	return true
}

// off takes a pull request off that was withdrawn or changed its head.
func (m *machine) off(ev Event, code Code) bool {
	stays := func(c Car) bool {
		return ev.Time.Before(c.Boarded) || code == CodeHeadChanged && (ev.Head == "" || c.Head == ev.Head)
	}
	counted := false
	if i := m.waiting(ev.Pull); i >= 0 && !stays(m.s.Waiting[i]) {
		c := m.s.Waiting[i]
		m.s.Waiting = slices.Delete(m.s.Waiting, i, i+1)
		m.end(c, code)
		counted = true
	}
	g, i := m.aboard(ev.Pull)
	if g < 0 {
		return counted
	}
	t := m.s.Train
	c := t.Groups[g][i]
	if c.Leaving != "" || stays(c) {
		return counted
	}
	if t.Phase == PhaseMerging {
		// A merge is under way: what came of it is known with its answer.
		if t.Drop == "" {
			t.Drop = code
		}
		if g == 0 && i == 0 {
			t.Groups[0][0].Leaving = code
			return true
		}
		t.Groups[g] = slices.Delete(t.Groups[g], i, i+1)
		m.end(c, code)
		return true
	}
	t.Groups[g] = slices.Delete(t.Groups[g], i, i+1)
	m.end(c, code)
	m.drop(code)
	return true
}

func (m *machine) baseMoved(ev Event) bool {
	if ev.Commit == "" || ev.Commit == m.s.Head || !ev.Time.After(m.s.HeadAt) {
		return false
	}
	m.s.Head, m.s.HeadAt = ev.Commit, ev.Time
	switch t := m.s.Train; {
	case t == nil:
	case t.Phase == PhaseMerging:
		t.Moved = true
		if t.Drop == "" {
			t.Drop = CodeBaseMoved
		}
	default:
		m.drop(CodeBaseMoved)
	}
	return true
}

func (m *machine) built(ev Event) bool {
	t := m.s.Train
	if t == nil || t.Number != ev.Train || t.Phase != PhaseBuilding {
		return false
	}
	var kept, conflicts []Car
	for _, c := range t.Groups[0] {
		if slices.Contains(ev.Conflicts, c.Pull) {
			conflicts = append(conflicts, c)
		} else {
			kept = append(kept, c)
		}
	}
	if len(kept) > 0 && ev.Commit == "" {
		return false
	}
	for _, c := range conflicts {
		m.end(c, CodeConflict)
	}
	t.Groups[0] = kept
	if len(kept) == 0 {
		m.close(CodeConflict)
		m.next(CodeNextHalf)
		return true
	}
	if known, ok := t.known(ev.Tree); ok {
		m.say(Decision{Kind: DecisionKnown, Code: CodeKnown, Train: t.Number, Commit: ev.Commit,
			Cars: heads(kept), Checks: slices.Clone(known.Checks), From: known.Train,
			Reason: fmt.Sprintf("Its tree failed the checks twice in train %d, so it is not tested again.", known.Train)})
		m.failedTwice(known.Checks, known.Train)
		return true
	}
	t.Phase, t.Commit, t.Tree, t.Attempt = PhaseTesting, ev.Commit, ev.Tree, 1
	m.check(CodeBuilt, "The train is built.")
	return true
}

func (m *machine) checked(ev Event) bool {
	t := m.s.Train
	if t == nil || t.Number != ev.Train || t.Phase != PhaseTesting || t.Commit != ev.Commit || t.Attempt != ev.Attempt {
		return false
	}
	switch {
	case ev.Green:
		if t.Attempt > 1 {
			m.say(Decision{Kind: DecisionFlaky, Code: CodeFlaky, Train: t.Number, Commit: t.Commit,
				Checks: append([]string(nil), t.Failed...),
				Reason: "The checks failed and passed on the same commit."})
		}
		t.Phase = PhaseMerging
		m.merge()
	case t.Attempt == 1:
		t.Attempt, t.Failed = 2, append([]string(nil), ev.Failed...)
		m.check(CodeRepeat, "The checks failed, so they run once more on the same commit.")
	default:
		if t.Tree != "" {
			t.Known = append(t.Known, FailedTree{Tree: t.Tree, Train: t.Number, Checks: slices.Clone(ev.Failed)})
		}
		m.failedTwice(ev.Failed, 0)
	}
	return true
}

func (m *machine) merged(ev Event) bool {
	t := m.s.Train
	if !m.answers(ev) || ev.Commit == "" {
		return false
	}
	c := t.Groups[0][0]
	t.Groups[0] = t.Groups[0][1:]
	// A move by another hand that came during the merge is newer than it.
	if !t.Moved {
		m.s.Head, m.s.HeadAt = ev.Commit, ev.Time
	}
	// What got on again during the merge is merged with it.
	if i := m.waiting(c.Pull); i >= 0 {
		m.s.Waiting = slices.Delete(m.s.Waiting, i, i+1)
	}
	m.end(c, CodeMerged)
	switch {
	case t.Drop != "":
		m.drop(t.Drop)
	case len(t.Groups[0]) > 0:
		m.merge()
	default:
		m.close(CodeMerged)
		m.next(CodeNextHalf)
	}
	return true
}

func (m *machine) mergeFailed(ev Event) bool {
	t := m.s.Train
	if !m.answers(ev) {
		return false
	}
	c, code := t.Groups[0][0], t.Drop
	switch {
	case c.Leaving != "":
		t.Groups[0] = t.Groups[0][1:]
		m.end(c, c.Leaving)
	case code == "":
		// Nothing else explains it: the host refuses this pull request.
		code = CodeRefused
		t.Groups[0] = t.Groups[0][1:]
		reason := "The host refused the merge."
		if ev.Error != "" {
			reason = "The host refused the merge: " + strings.TrimSuffix(ev.Error, ".") + "."
		}
		m.say(Decision{Kind: DecisionLeftOut, Code: CodeRefused, Pull: c.Pull, Head: c.Head, Reason: reason})
		m.remember(c.Pull)
	}
	m.drop(code)
	return true
}

// answers reports whether the event answers the merge under way.
func (m *machine) answers(ev Event) bool {
	t := m.s.Train
	return t != nil && t.Number == ev.Train && t.Phase == PhaseMerging && t.Groups[0][0].Pull == ev.Pull
}

// depart starts a train when none runs and one is full or has waited.
func (m *machine) depart() {
	at, ok := alarm(m.s)
	if !ok {
		return
	}
	size := max(m.s.Size, 1)
	code, reason := CodeFull, "The train is full."
	if len(m.s.Waiting) < size {
		if m.now.Before(at) {
			return
		}
		code, reason = CodeWaited, "The first one has waited long enough."
	}
	n := min(size, len(m.s.Waiting))
	m.s.Train = &Train{Groups: [][]Car{slices.Clone(m.s.Waiting[:n])}}
	m.s.Waiting = slices.Delete(m.s.Waiting, 0, n)
	m.build(code, reason)
}

// build asks for a build of the first group, as a train with a new number.
func (m *machine) build(code Code, reason string) {
	t := m.s.Train
	m.s.Last++
	t.Number, t.Phase = m.s.Last, PhaseBuilding
	t.Commit, t.Tree, t.Attempt, t.Failed, t.Drop, t.Moved = "", "", 0, nil, "", false
	var known []string
	for _, k := range t.Known {
		known = append(known, k.Tree)
	}
	m.say(Decision{Kind: DecisionBuild, Code: code, Reason: reason, Train: t.Number,
		Branch: Branch(m.s.Base, t.Number), BaseCommit: m.s.Head, Cars: heads(t.Groups[0]), Known: known})
}

func heads(cars []Car) []Head {
	var out []Head
	for _, c := range cars {
		out = append(out, Head{c.Pull, c.Head})
	}
	return out
}

func (m *machine) check(code Code, reason string) {
	t := m.s.Train
	m.say(Decision{Kind: DecisionCheck, Code: code, Reason: reason, Train: t.Number,
		Branch: Branch(m.s.Base, t.Number), Commit: t.Commit, Attempt: t.Attempt})
}

func (m *machine) merge() {
	t := m.s.Train
	c := t.Groups[0][0]
	m.say(Decision{Kind: DecisionMerge, Code: CodeGreen, Train: t.Number, Pull: c.Pull, Head: c.Head,
		BaseCommit: m.s.Head, Commit: t.Commit, Reason: "The train it is on passed the checks."})
}

var closed = map[Code]string{
	CodeMerged:      "All of the train is merged.",
	CodeSplit:       "The checks failed twice, so the train is split.",
	CodeRed:         "The pull request of the train is at fault.",
	CodeConflict:    "Every pull request of the train conflicts.",
	CodeHeadChanged: "A head on the train changed, so it is dropped.",
	CodeWithdrawn:   "A pull request on the train was withdrawn, so it is dropped.",
	CodeBaseMoved:   "Another hand moved the base, so the train is dropped.",
	CodeRefused:     "The host refused a merge, so the train is dropped.",
}

func (m *machine) close(code Code) {
	t := m.s.Train
	m.say(Decision{Kind: DecisionClose, Code: code, Reason: closed[code], Train: t.Number,
		Branch: Branch(m.s.Base, t.Number)})
}

// next goes on with the group that follows the first one, which is done.
func (m *machine) next(code Code) {
	t := m.s.Train
	t.Groups = slices.DeleteFunc(t.Groups, func(g []Car) bool { return len(g) == 0 })
	if len(t.Groups) == 0 {
		m.s.Train = nil
		return
	}
	m.build(code, "The part before is done, so the next one is built on the base as it is now.")
}

// drop ends the train and builds those still on it anew, in their places.
func (m *machine) drop(code Code) {
	m.close(code)
	cars := slices.Concat(m.s.Train.Groups...)
	if len(cars) == 0 {
		m.s.Train = nil
		return
	}
	m.s.Train.Groups = [][]Car{cars}
	m.build(CodeRebuilt, "The train was dropped, so those still on it are built anew.")
}

// end says what became of a car that is off for another reason than its checks.
func (m *machine) end(c Car, code Code) {
	d := Decision{Kind: DecisionLeftOut, Code: code, Pull: c.Pull, Head: c.Head}
	switch code {
	case CodeMerged:
		d.Kind, d.Reason = DecisionMerged, "The pull request is merged."
	case CodeWithdrawn:
		d.Kind, d.Reason = DecisionWithdrawn, "The pull request was withdrawn."
	case CodeHeadChanged:
		d.Reason = "Its head changed, so it has to get on again."
	case CodeConflict:
		d.Reason = "It conflicts with the base or with a pull request before it."
	}
	m.say(d)
	m.remember(c.Pull)
}

func (m *machine) remember(pull int) {
	if m.s.Ended == nil {
		m.s.Ended = map[int]time.Time{}
	}
	m.s.Ended[pull] = m.now
}

func (m *machine) waiting(pull int) int {
	return slices.IndexFunc(m.s.Waiting, func(c Car) bool { return c.Pull == pull })
}

// aboard returns the group and the place of the pull request on the train, or
// -1. A pull request is on the train once at most.
func (m *machine) aboard(pull int) (int, int) {
	if m.s.Train != nil {
		for g, cars := range m.s.Train.Groups {
			if i := slices.IndexFunc(cars, func(c Car) bool { return c.Pull == pull }); i >= 0 {
				return g, i
			}
		}
	}
	return -1, -1
}
