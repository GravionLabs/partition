// What the driver of a merge train decides besides internal/train, whose rules
// say who gets on, when a train leaves and what follows from its checks: what a
// change of a pull request, an answer to a merge and the end of a build mean.
// Nothing here reads or writes.

package dispatcher

import (
	"encoding/json"
	"fmt"
	"slices"
	"strconv"
	"time"

	"github.com/GravionLabs/partition/internal/events"
	"github.com/GravionLabs/partition/internal/flow"
	"github.com/GravionLabs/partition/internal/store"
	"github.com/GravionLabs/partition/internal/train"
)

func carKey(pull int, head string) string { return strconv.Itoa(pull) + "/" + head }

// apply hands an event at the time to the rules and queues what follows.
func (d *trainData) apply(now time.Time, ev train.Event) {
	ev.Time = now.UTC().Truncate(time.Microsecond)
	if !ev.Time.After(d.Time) {
		ev.Time = d.Time.Add(time.Microsecond)
	}
	before := d.State
	state, decisions := train.Decide(d.State, ev)
	// The rules name no train for what became of a pull request: it is the
	// one the pull request was on until this event.
	for i, q := range decisions {
		switch q.Kind {
		case train.DecisionMerged, train.DecisionLeftOut, train.DecisionWithdrawn:
			if t := before.Train; t != nil && onCars(t, q.Pull) {
				decisions[i].Train = t.Number
			}
		}
	}
	d.State, d.Time = state, ev.Time
	d.Queue = append(d.Queue, decisions...)
	// What only says what became of something goes first: an outcome left
	// behind a running check could meet a newer request of the same head.
	slices.SortStableFunc(d.Queue, func(a, b train.Decision) int { return waits(a) - waits(b) })
}

func onCars(t *train.Train, pull int) bool {
	return slices.ContainsFunc(t.Groups, func(g []train.Car) bool {
		return slices.ContainsFunc(g, func(c train.Car) bool { return c.Pull == pull })
	})
}

// waits is 1 for a decision that asks the host for something and may take a
// while, else 0.
func waits(d train.Decision) int {
	switch d.Kind {
	case train.DecisionBuild, train.DecisionCheck, train.DecisionMerge:
		return 1
	}
	return 0
}

func (d *trainData) record(typ string, p events.Train) {
	p.Repo, p.Base = d.repo, d.State.Base
	d.news = append(d.news, trainNews{typ, p})
}

// events are the train events of the step under way as the log takes them.
func (d *trainData) events() ([]store.NewEvent, error) {
	out := make([]store.NewEvent, len(d.news))
	for i, n := range d.news {
		payload, err := json.Marshal(n.payload)
		if err != nil {
			return nil, err
		}
		key := fmt.Sprintf("%s#0/%s/%d/%s", d.repo, d.State.Base, n.payload.Train, n.typ)
		out[i] = store.NewEvent{Source: store.SourceDispatcher, Key: key, Type: n.typ, Payload: payload}
	}
	return out, nil
}

// trainOf is the train of the base of the repository, a new one when it has
// none.
func trainOf(trains []*trainData, repo, base string) *trainData {
	for _, t := range trains {
		if t.repo == repo && t.State.Base == base {
			return t
		}
	}
	return &trainData{repo: repo, State: train.State{Base: base}}
}

// hasCar reports whether the merge request is on one of the trains or waits for
// it.
func hasCar(trains []*trainData, repo string, m pendingMerge) bool {
	return slices.ContainsFunc(trains, func(d *trainData) bool {
		c, ok := d.Cars[carKey(m.Pull, m.Head)]
		return ok && d.repo == repo && c.Key == m.key
	})
}

// laterRequest returns the car of two whose request the flow asked for last,
// and the other one.
func laterRequest(a, b trainCar) (later, older trainCar) {
	if a.Request.Request > b.Request.Request {
		return a, b
	}
	return b, a
}

// idle reports whether there is nothing to go on with.
func (d *trainData) idle() bool {
	return d.State.Train == nil && len(d.State.Waiting) == 0 && len(d.Queue) == 0
}

// watched are the pull requests that wait or are on the train, without the one
// whose merge is under way: it is left to that merge.
func (d *trainData) watched() []train.Car {
	cars := slices.Clone(d.State.Waiting)
	if t := d.State.Train; t != nil {
		on := slices.Concat(t.Groups...)
		if t.Phase == train.PhaseMerging && len(t.Groups[0]) > 0 {
			on = on[1:]
		}
		cars = append(cars, on...)
	}
	return cars
}

// carChange is what happened to a pull request since it got on.
type carChange int

const (
	carSame carChange = iota
	// carEnded: it is merged or closed.
	carEnded
	// carRetargeted: it goes into another branch.
	carRetargeted
	carHeadChanged
)

// changeOf compares a pull request with the base and the head it got on with.
func changeOf(state events.PullState, base, head string) carChange {
	switch {
	case state.State != events.StateOpen:
		return carEnded
	case retargeted(state, base):
		return carRetargeted
	case state.Head != head:
		return carHeadChanged
	}
	return carSame
}

// retargeted reports whether an open pull request goes into another branch
// than the base of its train.
func retargeted(state events.PullState, base string) bool {
	return state.State == events.StateOpen && state.BaseRef != "" && state.BaseRef != base
}

// leaves takes a car off and notes why, with the train it was on.
func (d *trainData) leaves(car trainCar, why string, now time.Time) {
	number := 0
	if t := d.State.Train; t != nil && onCars(t, car.Request.Pull) {
		number = t.Number
	}
	d.note(car.Request.Pull, car.Request.Head, number, why, now)
	delete(d.Cars, carKey(car.Request.Pull, car.Request.Head))
}

// built takes in the build a decision asked for.
func (d *trainData) built(q train.Decision, built events.TrainBuild, now time.Time) train.Event {
	pulls := pullsIn(q.Cars)
	var conflicts []int
	for _, i := range built.Conflicts {
		conflicts = append(conflicts, pulls[i])
	}
	d.First, d.Tested, d.Last, d.Flaky, d.Tries, d.Merged = pulls[0], "", "", false, 0, nil
	created := events.Train{Train: q.Train, Commit: built.Commit, Pulls: pulls}
	// Only a departure ends a wait: a build anew or a half has left before.
	if q.Code == train.CodeFull || q.Code == train.CodeWaited {
		created.Waited = d.waited(q.Cars, now)
		d.FailedRuns = nil
	}
	d.record(events.TrainCreated, created)
	return train.Event{Kind: train.EventBuilt, Train: q.Train, Commit: built.Commit, Tree: built.Tree, Conflicts: conflicts}
}

// checked takes in how the run of the checks stands that a decision asked for;
// nothing happened while it is not done.
func (d *trainData) checked(q train.Decision, checks events.TrainChecks) []train.Event {
	if checks.URL != "" {
		d.RunTrain, d.RunURL = q.Train, checks.URL
	}
	switch {
	case !checks.Done:
		return nil
	case checks.Green:
		d.Tested, d.Flaky = q.Commit, q.Attempt > 1
		passed := events.Train{Train: q.Train, Commit: q.Commit, Pulls: pullsOf(d), Flaky: d.Flaky}
		if d.Flaky {
			passed.Checks = slices.Clone(d.State.Train.Failed)
		}
		d.record(events.TrainPassed, passed)
	case q.Attempt > 1:
		if d.FailedRuns == nil {
			d.FailedRuns = map[int]string{}
		}
		d.FailedRuns[q.Train] = checks.URL
		d.record(events.TrainFailed, events.Train{Train: q.Train, Commit: q.Commit, Pulls: pullsOf(d), Checks: checks.Failed})
	}
	return []train.Event{{
		Kind: train.EventChecked, Train: q.Train, Commit: q.Commit, Attempt: q.Attempt,
		Green: checks.Green, Failed: checks.Failed,
	}}
}

// pullsOf are the pull requests of the group that is built and tested.
func pullsOf(d *trainData) []int {
	var out []int
	if t := d.State.Train; t != nil && len(t.Groups) > 0 {
		for _, c := range t.Groups[0] {
			out = append(out, c.Pull)
		}
	}
	return out
}

func pullsIn(cars []train.Head) []int {
	pulls := make([]int, len(cars))
	for i, c := range cars {
		pulls[i] = c.Pull
	}
	return pulls
}

// knownTree takes in that a build failed without a run of its checks. The run
// to look at is the one of the train that failed.
func (d *trainData) knownTree(q train.Decision) {
	d.RunTrain, d.RunURL = q.Train, d.FailedRuns[q.From]
	d.record(events.TrainFailed, events.Train{Train: q.Train, Commit: q.Commit, Pulls: pullsIn(q.Cars), Checks: q.Checks, KnownFrom: q.From})
}

// waited is how long each of the cars of the build under way has waited.
func (d *trainData) waited(cars []train.Head, now time.Time) []int64 {
	out := make([]int64, len(cars))
	if t := d.State.Train; t != nil && len(t.Groups) > 0 {
		for i, c := range cars {
			for _, on := range t.Groups[0] {
				if on.Pull == c.Pull {
					out[i] = int64(max(now.Sub(on.Boarded), 0).Round(time.Second) / time.Second)
				}
			}
		}
	}
	return out
}

// mergeAnswer is what came of the try to merge a pull request of a train.
type mergeAnswer struct {
	typ     string
	outcome flow.MergeOutcome
	// movedTo is the commit of a base that is not the one the train names,
	// otherBase the branch the pull request goes into instead.
	movedTo, otherBase string
}

// mergeNext is what follows from a mergeAnswer.
type mergeNext int

const (
	// mergeOpen: there is no outcome, as during a pause; mergeAgain: the
	// failure may pass, so the next pass tries again.
	mergeOpen mergeNext = iota
	mergeAgain
	// mergeOffBase, mergeOffTarget and mergeOffHead: it was not merged as the
	// base moved, as it goes into another branch, or as its head changed.
	mergeOffBase
	mergeOffTarget
	mergeOffHead
	// mergeRefused: the host does not merge it, or failed too often.
	mergeRefused
	mergeIsDone
)

// next decides after tries failed calls of the same merge before this one.
func (a mergeAnswer) next(tries int) mergeNext {
	switch {
	case a.otherBase != "":
		return mergeOffTarget
	case a.movedTo != "":
		return mergeOffBase
	case a.typ == "":
		return mergeOpen
	case a.typ == flow.EventMergeFailed && tries+1 < mergeTries:
		return mergeAgain
	case a.typ == flow.EventMergeDone:
		return mergeIsDone
	case a.outcome.Reason == flow.RefusedHeadChanged:
		return mergeOffHead
	}
	return mergeRefused
}

// why is what the train is told about a merge that was not done.
func (a mergeAnswer) why() string {
	switch a.typ {
	case flow.EventMergeFailed:
		return a.outcome.Error
	case flow.EventMergeRefused:
		return a.outcome.Reason
	}
	return ""
}

// dropped reports whether a build closed with the code was given up before its
// end, so that its checks may still run. The others have their result, or were
// never pushed.
func dropped(code train.Code) bool {
	switch code {
	case train.CodeHeadChanged, train.CodeWithdrawn, train.CodeBaseMoved, train.CodeRefused:
		return true
	}
	return false
}

// ended takes in the end of a build of which something was merged, by the trees
// of the base and of the tested commit. It reports whether all of it is merged
// and the base has another tree. The last commit of one that was dropped before
// its end stays a step, unless it has the tested tree.
func (d *trainData) ended(q train.Decision, base, tested string) (mismatch bool) {
	p := events.Train{Train: q.Train, Commit: d.Last, Mismatch: base != tested}
	whole := q.Code == train.CodeMerged
	switch {
	case !whole:
	case p.Mismatch:
		d.record(events.TrainFailed, p)
	default:
		p.Pulls = d.Merged
		d.record(events.TrainMerged, p)
	}
	if whole || !p.Mismatch {
		d.lastIsNoStep()
	}
	return whole && p.Mismatch
}

// outcomeOf is the outcome of the request of a pull request that is off; one
// without a reason is none. State is the pull request as it is now, for one
// that is red or conflicts. One that conflicts only with a pull request before
// it gets no outcome: it gets on again, and conflicts with the base once that
// one is merged.
func (d *trainData) outcomeOf(q train.Decision, car trainCar, state events.PullState) flow.MergeOutcome {
	o := flow.MergeOutcome{Request: car.Request.Request, Pull: q.Pull, Head: q.Head, BaseRef: d.State.Base}
	switch q.Code {
	case train.CodeWithdrawn:
		o.Reason = flow.RefusedWithdrawn
	case train.CodeHeadChanged:
		o.Reason = flow.RefusedHeadChanged
	case train.CodeRed:
		o.Reason, o.Error, o.TrainRun = flow.RefusedChecksFailed, q.Reason, d.failedRun(q)
		o.BaseChecks, o.BaseFailedChecks = state.BaseChecks, state.BaseFailedChecks
		// The train names workflows, the base names its checks: on a red base
		// none of the first can be told apart from a failure of the base.
		if state.BaseChecks != events.ConclusionFailure {
			o.FailedChecks = slices.Clone(q.Checks)
		}
	case train.CodeConflict:
		if state.Mergeable == events.Conflicting || q.Pull == d.First {
			o.Reason = flow.RefusedConflict
		}
	}
	return o
}
