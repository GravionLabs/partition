// The driver of the merge train (docs/flow.md#merge-train). The rules are
// those of internal/train; here its decisions are carried out and what came of
// them is handed back as events. The state and the decisions that are not
// carried out yet are stored after every step, and every step may be done
// again, so a restart goes on where it stopped.

package dispatcher

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"time"

	"github.com/GravionLabs/partition/internal/events"
	"github.com/GravionLabs/partition/internal/flow"
	"github.com/GravionLabs/partition/internal/store"
	"github.com/GravionLabs/partition/internal/train"
)

// TrainHost is what a merge train asks of the code host on top of CodeHost.
type TrainHost interface {
	// BranchHead returns the commit a branch is at.
	BranchHead(ctx context.Context, repo, branch string) (string, error)
	// BuildTrain merges the heads one after the other onto the commit base and
	// puts the branch at the result; one that is there is replaced. A result
	// whose tree is one of known gets no branch.
	BuildTrain(ctx context.Context, repo, branch, base string, heads, known []string) (events.TrainBuild, error)
	// TrainChecks says how the checks of the commit on the branch stand. With
	// attempt 2 it starts those again that failed in the first.
	TrainChecks(ctx context.Context, repo, branch, commit string, attempt int) (events.TrainChecks, error)
	// CommitTree returns the tree of a commit.
	CommitTree(ctx context.Context, repo, commit string) (string, error)
	// DeleteTrainBranch deletes the branch of a train; one that is gone is no
	// error.
	DeleteTrainBranch(ctx context.Context, repo, branch string) error
	// TrainCI reports whether a workflow at the ref runs on a push to the
	// branches of trains.
	TrainCI(ctx context.Context, repo, ref string) (bool, error)
}

// errNoTrainCI is why a train is refused for a repository.
var errNoTrainCI = errors.New("merge: train is refused: no workflow runs on a push to " + train.BranchPrefix +
	"**; add it to the CI of the repository or set merge: direct")

const (
	// mergeTries is how often a merge that failed is tried before the train
	// takes it as refused.
	mergeTries = 3
	// trainCIKept is how long the answer of TrainCI is kept.
	trainCIKept = 10 * time.Minute
	// trainSteps bounds the decisions of one pass.
	trainSteps = 50
)

// trainCar is the merge request of a pull request on the train or waiting.
type trainCar struct {
	Item    store.ItemRef `json:"item"`
	Key     string        `json:"key"`
	Request mergeRequest  `json:"request"`
}

// trainData is what is stored of the train of a base.
type trainData struct {
	State train.State `json:"state"`
	// Queue are the decisions that are not carried out yet, oldest first.
	Queue []train.Decision `json:"queue,omitempty"`
	// Cars are the requests by carKey.
	Cars map[string]trainCar `json:"cars,omitempty"`
	// Time is that of the newest event; the times strictly increase.
	Time time.Time `json:"time,omitzero"`
	// First is the first pull request of the newest build.
	First int `json:"first,omitempty"`
	// Tested is the commit whose checks passed, Last that of the newest merge.
	Tested string `json:"tested,omitempty"`
	Last   string `json:"last,omitempty"`
	Flaky  bool   `json:"flaky,omitempty"`
	// Merged are the pull requests of the newest build that are merged.
	Merged []int `json:"merged,omitempty"`
	// Steps are the newest commits merged inside a train, see TrainSteps.
	Steps []string `json:"steps,omitempty"`
	// Tries counts the failed calls of the merge under way.
	Tries int `json:"tries,omitempty"`

	// RunURL is the run of CI of build RunTrain.
	RunTrain int    `json:"run_train,omitempty"`
	RunURL   string `json:"run_url,omitempty"`
	// FailedRuns are the runs of CI that failed twice since the train left, by
	// the number of the build: a build with a known tree has none of its own.
	FailedRuns map[int]string `json:"failed_runs,omitempty"`
	// Notes are why pull requests are on no train, or left it, by number.
	Notes map[int]trainNote `json:"notes,omitempty"`

	repo string
	// news are the train events of the step under way.
	news []trainNews
}

type trainNews struct {
	typ     string
	payload events.Train
}

func carKey(pull int, head string) string { return strconv.Itoa(pull) + "/" + head }

// apply hands an event to the rules and queues what follows.
func (r *Reactor) apply(d *trainData, ev train.Event) {
	ev.Time = r.now().UTC().Truncate(time.Microsecond)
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

func (r *Reactor) loadTrains(ctx context.Context) ([]*trainData, error) {
	rows, err := r.store.Trains(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]*trainData, len(rows))
	for i, row := range rows {
		out[i] = &trainData{repo: row.Repo}
		if err := json.Unmarshal(row.Data, out[i]); err != nil {
			return nil, fmt.Errorf("train of %s %s: %w", row.Repo, row.Base, err)
		}
	}
	return out, nil
}

// saveTrain stores the train together with the events of the step.
func (r *Reactor) saveTrain(ctx context.Context, d *trainData) error {
	data, err := json.Marshal(d)
	if err != nil {
		return err
	}
	err = r.store.InTx(context.WithoutCancel(ctx), func(ctx context.Context, tx store.Tx) error {
		for _, n := range d.news {
			payload, err := json.Marshal(n.payload)
			if err != nil {
				return err
			}
			key := fmt.Sprintf("%s#0/%s/%d/%s", d.repo, d.State.Base, n.payload.Train, n.typ)
			if _, _, err := r.store.AppendEventTx(ctx, tx, store.NewEvent{
				Source: store.SourceDispatcher, Key: key, Type: n.typ, Payload: payload,
			}); err != nil {
				return err
			}
		}
		return r.store.SaveTrainTx(ctx, tx, store.TrainRow{Repo: d.repo, Base: d.State.Base, Data: data})
	})
	if err == nil {
		d.news = nil
	}
	return err
}

// onTrain reports whether the merge request is on a train or waits for one, so
// that it is not looked at again here.
func (r *Reactor) onTrain(ctx context.Context, ref store.ItemRef, merges []pendingMerge) ([]pendingMerge, error) {
	if !slices.ContainsFunc(merges, func(m pendingMerge) bool { return m.Train != nil }) {
		return merges, nil
	}
	trains, err := r.loadTrains(ctx)
	if err != nil {
		return nil, err
	}
	return slices.DeleteFunc(merges, func(m pendingMerge) bool {
		return slices.ContainsFunc(trains, func(d *trainData) bool {
			c, ok := d.Cars[carKey(m.Pull, m.Head)]
			return ok && d.repo == ref.Repo && c.Key == m.key
		})
	}), nil
}

// trainRefused says why the repository gets no train, nil when it does.
func (r *Reactor) trainRefused(ctx context.Context, repo, base string) error {
	if r.trains == nil {
		return errors.New("merge: train needs a code host that builds trains")
	}
	key := repo + " " + base
	r.mu.Lock()
	until, ok := r.trainCI[key]
	r.mu.Unlock()
	if ok && r.now().Before(until) {
		return nil
	}
	runs, err := r.trains.TrainCI(ctx, repo, base)
	if err != nil {
		return err
	}
	if !runs {
		return errNoTrainCI
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	r.trainCI[key] = r.now().Add(trainCIKept)
	return nil
}

// boardTrain lets a merge request on, whose checks of a merge all passed.
func (r *Reactor) boardTrain(ctx context.Context, ref store.ItemRef, m pendingMerge, base string) error {
	r.trainMu.Lock()
	defer r.trainMu.Unlock()
	trains, err := r.loadTrains(ctx)
	if err != nil {
		return err
	}
	d := &trainData{repo: ref.Repo, State: train.State{Base: base}}
	if i := slices.IndexFunc(trains, func(t *trainData) bool { return t.repo == ref.Repo && t.State.Base == base }); i >= 0 {
		d = trains[i]
	}
	d.State.Size, d.State.WaitSeconds = m.Train.Size, int64(m.Train.WaitMinutes)*60
	// A base without a train may have moved by the merges of others since.
	if d.State.Train == nil {
		head, err := r.trains.BranchHead(ctx, ref.Repo, base)
		if err != nil {
			return err
		}
		r.apply(d, train.Event{Kind: train.EventBaseMoved, Commit: head})
	}
	if d.Cars == nil {
		d.Cars = map[string]trainCar{}
	}
	if err := r.putAboard(ctx, d, trainCar{Item: ref, Key: m.key, Request: m.mergeRequest}); err != nil {
		return err
	}
	r.apply(d, train.Event{Kind: train.EventBoard, Pull: m.Pull, Head: m.Head})
	r.log.Info("merge boards the train", "item", ref.String(), "pull", m.Pull, "head", m.Head, "base", base)
	return r.saveTrain(ctx, d)
}

// putAboard makes the request the car of its pull request and head. The flow
// may ask again while the request before is still open, and a car answers one
// request: the older one gets its outcome, or the passes of the item would
// board the two by turns without an end. The outcome is recorded before the
// train is saved, so a restart in between does no harm.
func (r *Reactor) putAboard(ctx context.Context, d *trainData, car trainCar) error {
	key := carKey(car.Request.Pull, car.Request.Head)
	if on, ok := d.Cars[key]; ok && on.Key != car.Key {
		older := on
		if on.Request.Request > car.Request.Request {
			older, car = car, on
		}
		// The flow takes only the outcome of the request it asked for last.
		if err := r.recordMerge(ctx, older, flow.EventMergeFailed, flow.MergeOutcome{
			Request: older.Request.Request, Pull: older.Request.Pull, Head: older.Request.Head,
			Error: "a later request for the same head is on the train",
		}); err != nil {
			return err
		}
	}
	d.Cars[key] = car
	delete(d.Notes, car.Request.Pull)
	return nil
}

// runTrains goes on with every train.
func (r *Reactor) runTrains(ctx context.Context) error {
	r.trainMu.Lock()
	defer r.trainMu.Unlock()
	trains, err := r.loadTrains(ctx)
	if err != nil || len(trains) == 0 {
		return err
	}
	pauses, err := r.store.Pauses(ctx)
	if err != nil {
		return err
	}
	var failed []error
	for _, d := range trains {
		if _, paused := pauses.Covering(d.repo); paused || r.trains == nil || r.host == nil {
			continue
		}
		if d.State.Train == nil && len(d.State.Waiting) == 0 && len(d.Queue) == 0 {
			continue
		}
		if err := r.runTrain(ctx, d); err != nil {
			failed = append(failed, fmt.Errorf("train of %s %s: %w", d.repo, d.State.Base, err))
		}
	}
	return errors.Join(failed...)
}

func (r *Reactor) runTrain(ctx context.Context, d *trainData) error {
	ctx, _ = r.pin(ctx)
	if err := r.watchTrain(ctx, d); err != nil {
		return err
	}
	if len(d.State.Waiting) > 0 {
		r.apply(d, train.Event{Kind: train.EventTime})
	}
	if err := r.saveTrain(ctx, d); err != nil {
		return err
	}
	for range trainSteps {
		if len(d.Queue) == 0 {
			return nil
		}
		done, happened, err := r.carryOut(ctx, d, d.Queue[0])
		if err != nil {
			// What was counted is kept.
			return errors.Join(err, r.saveTrain(ctx, d))
		}
		if !done {
			return r.saveTrain(ctx, d)
		}
		d.Queue = d.Queue[1:]
		for _, ev := range happened {
			r.apply(d, ev)
		}
		if err := r.saveTrain(ctx, d); err != nil {
			return err
		}
	}
	return nil
}

// watchTrain tells the rules what happened without them: a base another hand
// moved, a head that changed, a request that was taken back, a pull request
// that is not open any more or one that goes into another branch now. The pull
// request whose merge is under way is left to that merge.
func (r *Reactor) watchTrain(ctx context.Context, d *trainData) error {
	merging := d.State.Train != nil && d.State.Train.Phase == train.PhaseMerging
	// Those that wait leave on the head of the base as it is then.
	if !merging && (d.State.Train != nil || len(d.State.Waiting) > 0) {
		head, err := r.trains.BranchHead(ctx, d.repo, d.State.Base)
		if err != nil {
			return err
		}
		if head != d.State.Head {
			r.apply(d, train.Event{Kind: train.EventBaseMoved, Commit: head})
		}
	}
	cars := slices.Clone(d.State.Waiting)
	if t := d.State.Train; t != nil {
		for g, group := range t.Groups {
			for i, c := range group {
				if !merging || g > 0 || i > 0 {
					cars = append(cars, c)
				}
			}
		}
	}
	for _, c := range cars {
		car, ok := d.Cars[carKey(c.Pull, c.Head)]
		if !ok {
			continue
		}
		withdrawn := false
		err := r.store.HoldItem(ctx, car.Item, func(ctx context.Context, held store.Held) error {
			var err error
			withdrawn, err = r.withdrawnSince(ctx, held, car.Item, car.Request.Request)
			return err
		})
		if err != nil {
			return err
		}
		if withdrawn {
			r.apply(d, train.Event{Kind: train.EventWithdraw, Pull: c.Pull})
			continue
		}
		state, err := r.host.PullFacts(ctx, d.repo, c.Pull)
		if err != nil {
			return err
		}
		switch {
		case state.State != events.StateOpen:
			// Merged or closed by another hand: the request has its outcome
			// now, and the pull request leaves.
			o := flow.MergeOutcome{Request: car.Request.Request, Pull: c.Pull}
			if typ, decided := judge(state, car.Request, &o); decided {
				if err := r.recordMerge(ctx, car, typ, o); err != nil {
					return err
				}
			}
			number := 0
			if t := d.State.Train; t != nil && onCars(t, c.Pull) {
				number = t.Number
			}
			d.note(c.Pull, c.Head, number, "Another hand merged or closed the pull request.", r.now())
			delete(d.Cars, carKey(c.Pull, c.Head))
			r.apply(d, train.Event{Kind: train.EventWithdraw, Pull: c.Pull})
		case retargeted(state, d.State.Base):
			if err := r.offRetargeted(ctx, d, car, state.BaseRef); err != nil {
				return err
			}
			r.apply(d, train.Event{Kind: train.EventWithdraw, Pull: c.Pull})
		case state.Head != c.Head:
			r.apply(d, train.Event{Kind: train.EventHeadChanged, Pull: c.Pull, Head: state.Head})
		}
	}
	return nil
}

// retargeted reports whether an open pull request goes into another branch
// than the base of its train.
func retargeted(state events.PullState, base string) bool {
	return state.State == events.StateOpen && state.BaseRef != "" && state.BaseRef != base
}

// offRetargeted ends the request of a car whose pull request goes into another
// branch now, so that it is not merged there untested. The flow asks again, and
// the pull request then gets on the train of its new base.
func (r *Reactor) offRetargeted(ctx context.Context, d *trainData, car trainCar, base string) error {
	why := fmt.Sprintf("the base of pull request #%d is now %s, not %s of its train", car.Request.Pull, base, d.State.Base)
	if err := r.recordMerge(ctx, car, flow.EventMergeFailed, flow.MergeOutcome{
		Request: car.Request.Request, Pull: car.Request.Pull, Head: car.Request.Head, BaseRef: base,
		Error: why,
	}); err != nil {
		return err
	}
	number := 0
	if t := d.State.Train; t != nil && onCars(t, car.Request.Pull) {
		number = t.Number
	}
	d.note(car.Request.Pull, car.Request.Head, number, why, r.now())
	delete(d.Cars, carKey(car.Request.Pull, car.Request.Head))
	return nil
}

// recordMerge records the outcome of a merge request on its item. The same
// outcome is recorded once.
func (r *Reactor) recordMerge(ctx context.Context, car trainCar, typ string, o flow.MergeOutcome) error {
	prefix := map[string]string{
		flow.EventMergeDone: keyMergeDone, flow.EventMergeRefused: keyMergeRefused, flow.EventMergeFailed: keyMergeFailed,
	}[typ]
	data, err := json.Marshal(o)
	if err != nil {
		return err
	}
	r.log.Info("merge", "item", car.Item.String(), "pull", o.Pull, "outcome", typ, "reason", o.Reason, "error", o.Error)
	return r.store.HoldItem(ctx, car.Item, func(ctx context.Context, held store.Held) error {
		return held.InTx(context.WithoutCancel(ctx), func(ctx context.Context, tx store.Tx) error {
			return r.appendTx(ctx, tx, car.Item, typ, prefix+car.Key, data)
		})
	})
}

// carryOut does what a decision asks for. It reports false while that waits,
// and returns what happened. A decision about a build that is over is done.
func (r *Reactor) carryOut(ctx context.Context, d *trainData, q train.Decision) (bool, []train.Event, error) {
	under := func(phase string) bool {
		t := d.State.Train
		return t != nil && t.Number == q.Train && t.Phase == phase
	}
	switch q.Kind {
	case train.DecisionBuild:
		if !under(train.PhaseBuilding) {
			return true, nil, nil
		}
		return r.buildTrain(ctx, d, q)
	case train.DecisionCheck:
		if !under(train.PhaseTesting) || d.State.Train.Attempt != q.Attempt {
			return true, nil, nil
		}
		checks, err := r.trains.TrainChecks(ctx, d.repo, q.Branch, q.Commit, q.Attempt)
		if err != nil {
			return false, nil, err
		}
		if checks.URL != "" {
			d.RunTrain, d.RunURL = q.Train, checks.URL
		}
		if !checks.Done {
			return false, nil, nil
		}
		switch {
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
		return true, []train.Event{{
			Kind: train.EventChecked, Train: q.Train, Commit: q.Commit, Attempt: q.Attempt,
			Green: checks.Green, Failed: checks.Failed,
		}}, nil
	case train.DecisionMerge:
		if !under(train.PhaseMerging) {
			return true, nil, nil
		}
		return r.mergeCar(ctx, d, q)
	case train.DecisionKnown:
		r.knownTree(d, q)
	case train.DecisionClose:
		return r.closeTrain(ctx, d, q)
	case train.DecisionMerged:
		delete(d.Cars, carKey(q.Pull, q.Head))
		d.note(q.Pull, q.Head, q.Train, q.Reason, r.now())
	case train.DecisionLeftOut, train.DecisionWithdrawn:
		if err := r.leftOut(ctx, d, q); err != nil {
			return false, nil, err
		}
	}
	return true, nil, nil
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

func (r *Reactor) buildTrain(ctx context.Context, d *trainData, q train.Decision) (bool, []train.Event, error) {
	heads := make([]string, len(q.Cars))
	pulls := make([]int, len(q.Cars))
	for i, c := range q.Cars {
		heads[i], pulls[i] = c.Head, c.Pull
	}
	built, err := r.trains.BuildTrain(ctx, d.repo, q.Branch, q.BaseCommit, heads, q.Known)
	if err != nil {
		return false, nil, err
	}
	var conflicts []int
	for _, i := range built.Conflicts {
		conflicts = append(conflicts, pulls[i])
	}
	d.First, d.Tested, d.Last, d.Flaky, d.Tries, d.Merged = pulls[0], "", "", false, 0, nil
	created := events.Train{Train: q.Train, Commit: built.Commit, Pulls: pulls}
	// Only a departure ends a wait: a build anew or a half has left before.
	if q.Code == train.CodeFull || q.Code == train.CodeWaited {
		created.Waited = d.waited(q.Cars, r.now())
		d.FailedRuns = nil
	}
	d.record(events.TrainCreated, created)
	return true, []train.Event{{Kind: train.EventBuilt, Train: q.Train, Commit: built.Commit, Tree: built.Tree, Conflicts: conflicts}}, nil
}

// knownTree says that a build failed without a run of its checks. The run to
// look at is the one of the train that failed.
func (r *Reactor) knownTree(d *trainData, q train.Decision) {
	pulls := make([]int, len(q.Cars))
	for i, c := range q.Cars {
		pulls[i] = c.Pull
	}
	d.RunTrain, d.RunURL = q.Train, d.FailedRuns[q.From]
	r.log.Info("the tree of the train failed twice already, so it is not tested", "repo", d.repo, "base", d.State.Base,
		"train", q.Train, "known_from", q.From, "pulls", pulls, "checks", q.Checks)
	d.record(events.TrainFailed, events.Train{Train: q.Train, Commit: q.Commit, Pulls: pulls, Checks: q.Checks, KnownFrom: q.From})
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

// mergeCar merges a pull request of a train that passed, with every check of a
// single merge, and only while it goes into the base of the train and that is
// at the commit the train names.
func (r *Reactor) mergeCar(ctx context.Context, d *trainData, q train.Decision) (bool, []train.Event, error) {
	failed := train.Event{Kind: train.EventMergeFailed, Train: q.Train, Pull: q.Pull}
	car, ok := d.Cars[carKey(q.Pull, q.Head)]
	if !ok {
		return true, []train.Event{failed}, nil
	}
	var typ string
	var o flow.MergeOutcome
	// movedTo is the commit of a base that is not the one the train names.
	movedTo := ""
	// otherBase is the branch the pull request goes into instead.
	otherBase := ""
	err := r.store.HoldItem(ctx, car.Item, func(ctx context.Context, held store.Held) error {
		m := r.guarded(held, car.Item, pendingMerge{mergeRequest: car.Request, key: car.Key})
		m.trainRun = d.testedBy(q)
		m.moved = func(ctx context.Context) (bool, error) {
			state, err := r.host.PullFacts(ctx, d.repo, q.Pull)
			if err != nil {
				return false, err
			}
			if retargeted(state, d.State.Base) {
				otherBase = state.BaseRef
				return true, nil
			}
			base, err := r.trains.BranchHead(ctx, d.repo, d.State.Base)
			if err != nil || base == q.BaseCommit {
				return false, err
			}
			movedTo = base
			return true, nil
		}
		typ, o = r.merge(ctx, car.Item, m.mergeRequest)
		return nil
	})
	if err != nil {
		return false, nil, err
	}
	if otherBase != "" {
		d.Tries = 0
		if err := r.offRetargeted(ctx, d, car, otherBase); err != nil {
			return false, nil, err
		}
		return true, []train.Event{failed}, nil
	}
	if movedTo != "" {
		return true, []train.Event{{Kind: train.EventBaseMoved, Commit: movedTo}, failed}, nil
	}
	switch typ {
	case "":
		return false, nil, nil
	case flow.EventMergeFailed:
		if d.Tries++; d.Tries < mergeTries {
			return false, nil, nil
		}
		failed.Error = o.Error
	case flow.EventMergeRefused:
		failed.Error = o.Reason
	}
	d.Tries = 0
	if err := r.recordMerge(ctx, car, typ, o); err != nil {
		return false, nil, err
	}
	switch {
	case typ == flow.EventMergeDone:
		commit := o.Commit
		if commit == "" {
			// It was merged before this call.
			if commit, err = r.trains.BranchHead(ctx, d.repo, d.State.Base); err != nil {
				return false, nil, err
			}
		}
		d.merged(q.Pull, commit)
		return true, []train.Event{{Kind: train.EventMerged, Train: q.Train, Pull: q.Pull, Commit: commit}}, nil
	case o.Reason == flow.RefusedHeadChanged:
		return true, []train.Event{{Kind: train.EventHeadChanged, Pull: q.Pull, Head: o.Head}, failed}, nil
	}
	// The outcome is recorded, so what is left of the car is gone.
	delete(d.Cars, carKey(q.Pull, q.Head))
	return true, []train.Event{failed}, nil
}

// closeTrain deletes the branch of a build that is over. After a merge of all
// of it, the tree of the base has to be the tree that was tested. The last commit
// of one that was dropped before its end has another tree and stays a step.
func (r *Reactor) closeTrain(ctx context.Context, d *trainData, q train.Decision) (bool, []train.Event, error) {
	if d.Tested != "" && d.Last != "" {
		tested, err := r.trains.CommitTree(ctx, d.repo, d.Tested)
		if err != nil {
			return false, nil, err
		}
		base, err := r.trains.CommitTree(ctx, d.repo, d.Last)
		if err != nil {
			return false, nil, err
		}
		p := events.Train{Train: q.Train, Commit: d.Last, Mismatch: base != tested}
		whole := q.Code == train.CodeMerged
		switch {
		case !whole:
		case p.Mismatch:
			r.log.Error("the base does not have the tree the train tested", "repo", d.repo, "base", d.State.Base,
				"commit", d.Last, "tested", d.Tested)
			d.record(events.TrainFailed, p)
		default:
			p.Pulls = d.Merged
			d.record(events.TrainMerged, p)
		}
		if whole || !p.Mismatch {
			d.lastIsNoStep()
		}
	}
	if err := r.trains.DeleteTrainBranch(ctx, d.repo, q.Branch); err != nil {
		return false, nil, err
	}
	return true, nil, nil
}

// leftOut gives the request of a pull request that is off its outcome. One
// that conflicts only with a pull request before it gets none: it gets on
// again, and conflicts with the base once that one is merged.
func (r *Reactor) leftOut(ctx context.Context, d *trainData, q train.Decision) error {
	key := carKey(q.Pull, q.Head)
	car, ok := d.Cars[key]
	if !ok {
		// A merge that was refused has its outcome already. Why it was taken off
		// otherwise is noted where that happened.
		if n, noted := d.Notes[q.Pull]; q.Code == train.CodeRefused && (!noted || n.Head != q.Head) {
			d.note(q.Pull, q.Head, q.Train, q.Reason, r.now())
		}
		return nil
	}
	d.note(q.Pull, q.Head, q.Train, q.Reason, r.now())
	o := flow.MergeOutcome{Request: car.Request.Request, Pull: q.Pull, Head: q.Head, BaseRef: d.State.Base}
	switch q.Code {
	case train.CodeWithdrawn:
		o.Reason = flow.RefusedWithdrawn
	case train.CodeHeadChanged:
		o.Reason = flow.RefusedHeadChanged
	case train.CodeRed:
		state, err := r.host.PullFacts(ctx, d.repo, q.Pull)
		if err != nil {
			return err
		}
		o.Reason, o.Error = flow.RefusedChecksFailed, q.Reason
		o.BaseChecks, o.BaseFailedChecks = state.BaseChecks, state.BaseFailedChecks
		// The train names workflows, the base names its checks: on a red base
		// none of the first can be told apart from a failure of the base.
		if state.BaseChecks != events.ConclusionFailure {
			o.FailedChecks = slices.Clone(q.Checks)
		}
	case train.CodeConflict:
		state, err := r.host.PullFacts(ctx, d.repo, q.Pull)
		if err != nil {
			return err
		}
		if state.Mergeable == events.Conflicting || q.Pull == d.First {
			o.Reason = flow.RefusedConflict
		}
	}
	if o.Reason != "" {
		if err := r.recordMerge(ctx, car, flow.EventMergeRefused, o); err != nil {
			return err
		}
	}
	delete(d.Cars, key)
	return nil
}
