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
	"log/slog"
	"slices"
	"sync"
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
	// whose tree is one of known gets no branch. workflows says that a head
	// changes workflow files, which the branch needs a right of its own for.
	BuildTrain(ctx context.Context, repo, branch, base string, heads, known []string, workflows bool) (events.TrainBuild, error)
	// TrainChecks says how the checks of the commit on the branch stand. With
	// attempt 2 it starts those again that failed in the first.
	TrainChecks(ctx context.Context, repo, branch, commit string, attempt int) (events.TrainChecks, error)
	// FailedJobs names the jobs that failed in the run of CI with the address,
	// a bounded number of them.
	FailedJobs(ctx context.Context, repo, run string) ([]string, error)
	// CommitTree returns the tree of a commit.
	CommitTree(ctx context.Context, repo, commit string) (string, error)
	// CancelTrainRuns cancels the runs a push to exactly this branch of a train
	// started and that have not ended.
	CancelTrainRuns(ctx context.Context, repo, branch string) error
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
	// CancelTried is the newest dropped build whose runs were canceled, or
	// whose cancel failed: it is tried once.
	CancelTried int `json:"cancel_tried,omitempty"`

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

// trainStore is what the merge trains need of the store.
type trainStore interface {
	Trains(ctx context.Context) ([]store.TrainRow, error)
	// SaveTrain stores the train of a base together with the events of the step
	// that led there.
	SaveTrain(ctx context.Context, train store.TrainRow, news []store.NewEvent) error
	Pauses(ctx context.Context) (store.Pauses, error)
}

// trainDriver drives the merge trains.
type trainDriver struct {
	store  trainStore
	trains TrainHost
	host   CodeHost
	now    func() time.Time
	log    *slog.Logger
	// mu guards the stored trains. Items are held under it, so it is never
	// taken while one is held.
	mu *sync.Mutex
	// ci is when the answer that a base runs CI for trains is asked for again,
	// under ciMu.
	ciMu *sync.Mutex
	ci   map[string]time.Time

	// withdrawn reports whether the issue of an item was taken back after the
	// event at the position.
	withdrawn func(ctx context.Context, ref store.ItemRef, position int64) (bool, error)
	// record appends an event of the dispatcher to an item, once by its key,
	// also when ctx has ended.
	record func(ctx context.Context, ref store.ItemRef, typ, key string, payload json.RawMessage) error
	// merge does a merge request with every check of a single merge. The item is
	// held throughout; moved is asked as the last step before the merge call.
	merge func(ctx context.Context, ref store.ItemRef, m pendingMerge, moved func(context.Context) (bool, error)) (string, flow.MergeOutcome, error)
}

func (r trainDriver) load(ctx context.Context) ([]*trainData, error) {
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

// save stores the train together with the events of the step.
func (r trainDriver) save(ctx context.Context, d *trainData) error {
	data, err := json.Marshal(d)
	if err != nil {
		return err
	}
	news, err := d.events()
	if err != nil {
		return err
	}
	err = r.store.SaveTrain(context.WithoutCancel(ctx), store.TrainRow{Repo: d.repo, Base: d.State.Base, Data: data}, news)
	if err == nil {
		d.news = nil
	}
	return err
}

// without returns the merge requests of the item that are not on a train and
// wait for none, so that those are not looked at again here.
func (r trainDriver) without(ctx context.Context, ref store.ItemRef, merges []pendingMerge) ([]pendingMerge, error) {
	if !slices.ContainsFunc(merges, func(m pendingMerge) bool { return m.Train != nil }) {
		return merges, nil
	}
	trains, err := r.load(ctx)
	if err != nil {
		return nil, err
	}
	return slices.DeleteFunc(merges, func(m pendingMerge) bool { return hasCar(trains, ref.Repo, m) }), nil
}

// refused says why the repository gets no train, nil when it does.
func (r trainDriver) refused(ctx context.Context, repo, base string) error {
	if r.trains == nil {
		return errors.New("merge: train needs a code host that builds trains")
	}
	key := repo + " " + base
	r.ciMu.Lock()
	until, ok := r.ci[key]
	r.ciMu.Unlock()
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
	r.ciMu.Lock()
	defer r.ciMu.Unlock()
	r.ci[key] = r.now().Add(trainCIKept)
	return nil
}

// board lets a merge request on, whose checks of a merge all passed.
func (r trainDriver) board(ctx context.Context, ref store.ItemRef, m pendingMerge, base string) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	trains, err := r.load(ctx)
	if err != nil {
		return err
	}
	d := trainOf(trains, ref.Repo, base)
	d.State.Size, d.State.WaitSeconds = m.Train.Size, int64(m.Train.WaitMinutes)*60
	// A base without a train may have moved by the merges of others since.
	if d.State.Train == nil {
		head, err := r.trains.BranchHead(ctx, ref.Repo, base)
		if err != nil {
			return err
		}
		d.apply(r.now(), train.Event{Kind: train.EventBaseMoved, Commit: head})
	}
	if d.Cars == nil {
		d.Cars = map[string]trainCar{}
	}
	if err := r.putAboard(ctx, d, trainCar{Item: ref, Key: m.key, Request: m.mergeRequest}); err != nil {
		return err
	}
	d.apply(r.now(), train.Event{Kind: train.EventBoard, Pull: m.Pull, Head: m.Head})
	r.log.Info("merge boards the train", "item", ref.String(), "pull", m.Pull, "head", m.Head, "base", base)
	return r.save(ctx, d)
}

// putAboard makes the request the car of its pull request and head. The flow
// may ask again while the request before is still open, and a car answers one
// request: the older one gets its outcome, or the passes of the item would
// board the two by turns without an end. The outcome is recorded before the
// train is saved, so a restart in between does no harm.
func (r trainDriver) putAboard(ctx context.Context, d *trainData, car trainCar) error {
	key := carKey(car.Request.Pull, car.Request.Head)
	if on, ok := d.Cars[key]; ok && on.Key != car.Key {
		var older trainCar
		car, older = laterRequest(on, car)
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

// run goes on with every train.
func (r trainDriver) run(ctx context.Context) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	trains, err := r.load(ctx)
	if err != nil || len(trains) == 0 {
		return err
	}
	pauses, err := r.store.Pauses(ctx)
	if err != nil {
		return err
	}
	var failed []error
	for _, d := range trains {
		if _, paused := pauses.Covering(d.repo); paused || r.trains == nil || r.host == nil || d.idle() {
			continue
		}
		if err := r.runTrain(ctx, d); err != nil {
			failed = append(failed, fmt.Errorf("train of %s %s: %w", d.repo, d.State.Base, err))
		}
	}
	return errors.Join(failed...)
}

func (r trainDriver) runTrain(ctx context.Context, d *trainData) error {
	if err := r.watchTrain(ctx, d); err != nil {
		return err
	}
	if len(d.State.Waiting) > 0 {
		d.apply(r.now(), train.Event{Kind: train.EventTime})
	}
	if err := r.save(ctx, d); err != nil {
		return err
	}
	for range trainSteps {
		if len(d.Queue) == 0 {
			return nil
		}
		done, happened, err := r.carryOut(ctx, d, d.Queue[0])
		if err != nil {
			// What was counted is kept.
			return errors.Join(err, r.save(ctx, d))
		}
		if !done {
			return r.save(ctx, d)
		}
		d.Queue = d.Queue[1:]
		for _, ev := range happened {
			d.apply(r.now(), ev)
		}
		if err := r.save(ctx, d); err != nil {
			return err
		}
	}
	return nil
}

// watchTrain tells the rules what happened without them: a base another hand
// moved, a head that changed, a request that was taken back, a pull request
// that is not open any more or one that goes into another branch now. The pull
// request whose merge is under way is left to that merge.
func (r trainDriver) watchTrain(ctx context.Context, d *trainData) error {
	merging := d.State.Train != nil && d.State.Train.Phase == train.PhaseMerging
	// Those that wait leave on the head of the base as it is then.
	if !merging && (d.State.Train != nil || len(d.State.Waiting) > 0) {
		head, err := r.trains.BranchHead(ctx, d.repo, d.State.Base)
		if err != nil {
			return err
		}
		if head != d.State.Head {
			d.apply(r.now(), train.Event{Kind: train.EventBaseMoved, Commit: head})
		}
	}
	for _, c := range d.watched() {
		car, ok := d.Cars[carKey(c.Pull, c.Head)]
		if !ok {
			continue
		}
		withdrawn, err := r.withdrawn(ctx, car.Item, car.Request.Request)
		if err != nil {
			return err
		}
		if withdrawn {
			d.apply(r.now(), train.Event{Kind: train.EventWithdraw, Pull: c.Pull})
			continue
		}
		state, err := r.host.PullFacts(ctx, d.repo, c.Pull)
		if err != nil {
			return err
		}
		switch changeOf(state, d.State.Base, c.Head) {
		case carEnded:
			// Merged or closed by another hand: the request has its outcome
			// now, and the pull request leaves.
			o := flow.MergeOutcome{Request: car.Request.Request, Pull: c.Pull}
			if typ, decided := judge(state, car.Request, &o); decided {
				if err := r.recordMerge(ctx, car, typ, o); err != nil {
					return err
				}
			}
			d.leaves(car, "Another hand merged or closed the pull request.", r.now())
			d.apply(r.now(), train.Event{Kind: train.EventWithdraw, Pull: c.Pull})
		case carRetargeted:
			if err := r.offRetargeted(ctx, d, car, state.BaseRef); err != nil {
				return err
			}
			d.apply(r.now(), train.Event{Kind: train.EventWithdraw, Pull: c.Pull})
		case carHeadChanged:
			d.apply(r.now(), train.Event{Kind: train.EventHeadChanged, Pull: c.Pull, Head: state.Head})
		default:
			if err := r.offWithoutRight(ctx, d, car); err != nil {
				return err
			}
		}
	}
	return nil
}

// offWithoutRight takes a car with workflow files off when the app may not write
// them any more: the train could not be built with it, and the others would wait.
func (r trainDriver) offWithoutRight(ctx context.Context, d *trainData, car trainCar) error {
	if !car.Request.Workflows {
		return nil
	}
	missing, err := r.host.MayMergeWorkflows(ctx, d.repo)
	if err != nil || missing == "" {
		return err
	}
	if err := r.recordMerge(ctx, car, flow.EventMergeRefused, flow.MergeOutcome{
		Request: car.Request.Request, Pull: car.Request.Pull, Head: car.Request.Head, BaseRef: d.State.Base,
		Reason: flow.RefusedWorkflowFiles, Error: withoutWorkflowsRight(car.Request.Pull, missing),
	}); err != nil {
		return err
	}
	d.leaves(car, "The app may not write workflow files.", r.now())
	d.apply(r.now(), train.Event{Kind: train.EventWithdraw, Pull: car.Request.Pull})
	return nil
}

// offRetargeted ends the request of a car whose pull request goes into another
// branch now, so that it is not merged there untested. The flow asks again, and
// the pull request then gets on the train of its new base.
func (r trainDriver) offRetargeted(ctx context.Context, d *trainData, car trainCar, base string) error {
	why := fmt.Sprintf("the base of pull request #%d is now %s, not %s of its train", car.Request.Pull, base, d.State.Base)
	if err := r.recordMerge(ctx, car, flow.EventMergeFailed, flow.MergeOutcome{
		Request: car.Request.Request, Pull: car.Request.Pull, Head: car.Request.Head, BaseRef: base,
		Error: why,
	}); err != nil {
		return err
	}
	d.leaves(car, why, r.now())
	return nil
}

// recordMerge records the outcome of a merge request on its item. The same
// outcome is recorded once.
func (r trainDriver) recordMerge(ctx context.Context, car trainCar, typ string, o flow.MergeOutcome) error {
	data, err := json.Marshal(o)
	if err != nil {
		return err
	}
	r.log.Info("merge", "item", car.Item.String(), "pull", o.Pull, "outcome", typ, "reason", o.Reason, "error", o.Error)
	return r.record(ctx, car.Item, typ, mergeOutcomeKey(typ, car.Key), data)
}

// carryOut does what a decision asks for. It reports false while that waits,
// and returns what happened. A decision about a build that is over is done.
func (r trainDriver) carryOut(ctx context.Context, d *trainData, q train.Decision) (bool, []train.Event, error) {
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
		return checks.Done, d.checked(q, checks), nil
	case train.DecisionMerge:
		if !under(train.PhaseMerging) {
			return true, nil, nil
		}
		return r.mergeCar(ctx, d, q)
	case train.DecisionKnown:
		r.log.Info("the tree of the train failed twice already, so it is not tested", "repo", d.repo, "base", d.State.Base,
			"train", q.Train, "known_from", q.From, "pulls", pullsIn(q.Cars), "checks", q.Checks)
		d.knownTree(q)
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

func (r trainDriver) buildTrain(ctx context.Context, d *trainData, q train.Decision) (bool, []train.Event, error) {
	heads, workflows := make([]string, len(q.Cars)), false
	for i, c := range q.Cars {
		heads[i] = c.Head
		workflows = workflows || d.Cars[carKey(c.Pull, c.Head)].Request.Workflows
	}
	built, err := r.trains.BuildTrain(ctx, d.repo, q.Branch, q.BaseCommit, heads, q.Known, workflows)
	if err != nil {
		return false, nil, err
	}
	return true, []train.Event{d.built(q, built, r.now())}, nil
}

// mergeCar merges a pull request of a train that passed, with every check of a
// single merge, and only while it goes into the base of the train and that is
// at the commit the train names.
func (r trainDriver) mergeCar(ctx context.Context, d *trainData, q train.Decision) (bool, []train.Event, error) {
	failed := train.Event{Kind: train.EventMergeFailed, Train: q.Train, Pull: q.Pull}
	car, ok := d.Cars[carKey(q.Pull, q.Head)]
	if !ok {
		return true, []train.Event{failed}, nil
	}
	var a mergeAnswer
	var err error
	request := car.Request
	request.trainRun = d.testedBy(q)
	a.typ, a.outcome, err = r.merge(ctx, car.Item, pendingMerge{mergeRequest: request, key: car.Key}, func(ctx context.Context) (bool, error) {
		state, err := r.host.PullFacts(ctx, d.repo, q.Pull)
		if err != nil {
			return false, err
		}
		if retargeted(state, d.State.Base) {
			a.otherBase = state.BaseRef
			return true, nil
		}
		base, err := r.trains.BranchHead(ctx, d.repo, d.State.Base)
		if err != nil || base == q.BaseCommit {
			return false, err
		}
		a.movedTo = base
		return true, nil
	})
	if err != nil {
		return false, nil, err
	}
	next := a.next(d.Tries)
	switch next {
	case mergeOpen:
		return false, nil, nil
	case mergeAgain:
		d.Tries++
		return false, nil, nil
	case mergeOffBase:
		return true, []train.Event{{Kind: train.EventBaseMoved, Commit: a.movedTo}, failed}, nil
	case mergeOffTarget:
		d.Tries = 0
		if err := r.offRetargeted(ctx, d, car, a.otherBase); err != nil {
			return false, nil, err
		}
		return true, []train.Event{failed}, nil
	}
	failed.Error = a.why()
	d.Tries = 0
	if err := r.recordMerge(ctx, car, a.typ, a.outcome); err != nil {
		return false, nil, err
	}
	switch next {
	case mergeIsDone:
		commit := a.outcome.Commit
		if commit == "" {
			// It was merged before this call.
			if commit, err = r.trains.BranchHead(ctx, d.repo, d.State.Base); err != nil {
				return false, nil, err
			}
		}
		d.merged(q.Pull, commit)
		return true, []train.Event{{Kind: train.EventMerged, Train: q.Train, Pull: q.Pull, Commit: commit}}, nil
	case mergeOffHead:
		return true, []train.Event{{Kind: train.EventHeadChanged, Pull: q.Pull, Head: a.outcome.Head}, failed}, nil
	}
	// The outcome is recorded, so what is left of the car is gone.
	delete(d.Cars, carKey(q.Pull, q.Head))
	return true, []train.Event{failed}, nil
}

// closeTrain deletes the branch of a build that is over, and cancels the runs
// of one that was dropped. After a merge of all
// of it, the tree of the base has to be the tree that was tested. The last commit
// of one that was dropped before its end has another tree and stays a step.
func (r trainDriver) closeTrain(ctx context.Context, d *trainData, q train.Decision) (bool, []train.Event, error) {
	if d.Tested != "" && d.Last != "" {
		tested, err := r.trains.CommitTree(ctx, d.repo, d.Tested)
		if err != nil {
			return false, nil, err
		}
		base, err := r.trains.CommitTree(ctx, d.repo, d.Last)
		if err != nil {
			return false, nil, err
		}
		if d.ended(q, base, tested) {
			r.log.Error("the base does not have the tree the train tested", "repo", d.repo, "base", d.State.Base,
				"commit", d.Last, "tested", d.Tested)
		}
	}
	if err := r.cancelDropped(ctx, d, q); err != nil {
		return false, nil, err
	}
	if err := r.trains.DeleteTrainBranch(ctx, d.repo, q.Branch); err != nil {
		return false, nil, err
	}
	return true, nil, nil
}

// cancelDropped cancels the runs of a dropped build, whose result nobody reads.
// The next train does not depend on it, so a failure is only logged. When the
// dispatcher stops meanwhile, the error keeps the decision for the next start.
func (r trainDriver) cancelDropped(ctx context.Context, d *trainData, q train.Decision) error {
	if !dropped(q.Code) || d.CancelTried == q.Train {
		return nil
	}
	err := r.trains.CancelTrainRuns(ctx, d.repo, q.Branch)
	if err != nil && ctx.Err() != nil {
		return err
	}
	d.CancelTried = q.Train
	if err != nil {
		r.log.Warn("the CI of a dropped train is not canceled and runs on", "repo", d.repo, "base", d.State.Base,
			"train", q.Train, "error", err)
	}
	return nil
}

// leftOut gives the request of a pull request that is off its outcome. One
// that conflicts only with a pull request before it gets none: it gets on
// again, and conflicts with the base once that one is merged.
func (r trainDriver) leftOut(ctx context.Context, d *trainData, q train.Decision) error {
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
	var state events.PullState
	if q.Code == train.CodeRed || q.Code == train.CodeConflict {
		var err error
		if state, err = r.host.PullFacts(ctx, d.repo, q.Pull); err != nil {
			return err
		}
	}
	if o := d.outcomeOf(q, car, state); o.Reason != "" {
		r.readFailedJobs(ctx, d.repo, &o)
		if err := r.recordMerge(ctx, car, flow.EventMergeRefused, o); err != nil {
			return err
		}
	}
	delete(d.Cars, key)
	return nil
}
