// The two steps of CI of partition's own repository (docs/gate.md, "The two
// steps"). A pull request that goes by the merge train has only the light check,
// and its train runs the whole gate. Here is when the dispatcher reports the
// required check for such a head, and when it has CI run the whole gate instead.

package dispatcher

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/GravionLabs/partition/internal/events"
	"github.com/GravionLabs/partition/internal/flow"
	"github.com/GravionLabs/partition/internal/store"
	"github.com/GravionLabs/partition/internal/train"
)

// GateHost is what the two steps ask of the code host.
type GateHost interface {
	// MaySetStatus reports whether the app may write commit statuses.
	MaySetStatus(ctx context.Context, repo string) (bool, error)
	// SetVerified reports the required check of a commit as passed and names the
	// run of CI that tested it.
	SetVerified(ctx context.Context, repo, commit, run string) error
	// RequestFullGate has CI run the whole gate on a pull request. A repeated
	// call repeats nothing.
	RequestFullGate(ctx context.Context, repo string, pull int) error
}

// writeFullGate is the kind of the tracker write that has CI run the whole gate
// on the pull request of an item that was handed over, so that a person can
// merge it. No flow asks for it. It is tried by time like a close.
const writeFullGate = "full_gate"

const (
	// fullGateRead is how long a merge that waits for the whole gate asks GitHub
	// nothing.
	fullGateRead = 2 * time.Minute
	// fullGateLimit is how long it waits at most. A part of the gate may take 45
	// minutes, and a runner may not be free at once.
	fullGateLimit = 90 * time.Minute
)

// missingStatusRight is what the app lacks to report the check of a light head.
const missingStatusRight = "the app needs the permission Commit statuses: write to merge a pull request that has only the light check; " +
	"add it under Permissions of the app and accept the request on the installation. " +
	"Until then the whole gate runs on each such pull request before it gets on a merge train"

// gateWait is a merge that waits for the whole gate.
type gateWait struct{ since, until time.Time }

// fullGate is the step of CI a merge depends on.
type fullGate struct {
	// host is nil without a code host.
	host GateHost
	now  func() time.Time
	log  *slog.Logger
	// waits holds the merges that wait for the whole gate, by the key of their
	// request, and missing that the log named the missing right, both under mu.
	mu      *sync.Mutex
	waits   map[string]gateWait
	missing *bool
}

// gateAnswer says what a merge does about the step of CI its head has.
type gateAnswer int

const (
	// gateGoes: nothing is in the way.
	gateGoes gateAnswer = iota
	// gateLabels: the head has only the light check and no train may merge it
	// so: CI has to run the whole gate first.
	gateLabels
	// gateRuns: CI still runs something on a head whose light check passed.
	gateRuns
)

// judgeGate decides by a read of the pull request. byTrain says that the merge
// goes by a merge train and may, that the app may write commit statuses. What
// refuses the merge in any case is left to judge.
func judgeGate(state events.PullState, head string, byTrain, may bool) gateAnswer {
	switch {
	case state.Gate != events.GateLight || state.State != events.StateOpen || state.Head != head || state.Draft,
		state.Mergeable == events.Conflicting, state.Checks == events.ConclusionFailure:
		return gateGoes
	case state.Checks == "":
		return gateRuns
	case byTrain && may:
		return gateGoes
	}
	return gateLabels
}

// await reports whether the merge waits for the whole gate, and asks CI for
// it when only that is missing. The request stays open while it waits: the log
// has each conclusion of a head once, so no event would tell the flow of the
// second one. A merge out of a tested train does not wait here.
func (g fullGate) await(ctx context.Context, repo string, state events.PullState, m mergeRequest) (bool, error) {
	if state.Gate != events.GateLight || m.trainRun != "" {
		return false, nil
	}
	if g.host == nil {
		return false, errNoCodeHost
	}
	may := false
	if m.Train != nil {
		var err error
		if may, err = g.host.MaySetStatus(ctx, repo); err != nil {
			return false, err
		}
		if !may {
			g.sayMissingRight(repo)
		}
	}
	answer := judgeGate(state, m.Head, m.Train != nil, may)
	if answer == gateGoes {
		return false, nil
	}
	if m.withdrawn != nil {
		// The merge is refused for it, and nothing has to run.
		if withdrawn, err := m.withdrawn(ctx); err != nil || withdrawn {
			return false, err
		}
	}
	if answer == gateLabels {
		if err := g.host.RequestFullGate(ctx, repo, m.Pull); err != nil {
			return false, err
		}
	}
	if m.awaits == nil || !m.awaits() {
		return false, fmt.Errorf("CI did not end the whole gate of pull request #%d within %s", m.Pull, fullGateLimit)
	}
	return true, nil
}

// sayMissingRight logs once per start what the app lacks.
func (g fullGate) sayMissingRight(repo string) {
	g.mu.Lock()
	defer g.mu.Unlock()
	if !*g.missing {
		*g.missing = true
		g.log.Warn(missingStatusRight, "repo", repo)
	}
}

// wait notes that the merge with the key waits, and reports false once it
// waited fullGateLimit.
func (g fullGate) wait(key string) bool {
	g.mu.Lock()
	defer g.mu.Unlock()
	now := g.now()
	w, ok := g.waits[key]
	if !ok {
		w.since = now
	}
	if now.Sub(w.since) >= fullGateLimit {
		delete(g.waits, key)
		return false
	}
	w.until = now.Add(fullGateRead)
	g.waits[key] = w
	return true
}

// stillWaits reports whether the merge waited for the gate at its last read
// and that read is recent.
func (g fullGate) stillWaits(key string) bool {
	g.mu.Lock()
	defer g.mu.Unlock()
	w, ok := g.waits[key]
	return ok && g.now().Before(w.until)
}

// verify reports the required check of a head that has only the light one, right
// before its merge and only for a train whose whole gate was green. Every other
// head has it from CI.
func (g fullGate) verify(ctx context.Context, repo string, state events.PullState, m mergeRequest) error {
	switch {
	case state.Gate != events.GateLight:
		return nil
	case m.trainRun == "":
		return fmt.Errorf("pull request #%d has only the light check, and no merge train tested it", m.Pull)
	case g.host == nil:
		return errNoCodeHost
	}
	if err := g.host.SetVerified(ctx, repo, m.Head, m.trainRun); err != nil {
		return fmt.Errorf("reporting the check %s of %s: %w", events.CheckFull, m.Head, err)
	}
	return nil
}

// testedBy is the run of CI that was green for the train of the decision, empty
// when the record of the train names none.
func (d *trainData) testedBy(q train.Decision) string {
	t := d.State.Train
	if t == nil || t.Number != q.Train || t.Phase != train.PhaseMerging || d.Tested == "" || d.RunTrain != q.Train {
		return ""
	}
	return d.RunURL
}

// pullToHandOver is the pull request of an item that a decision hands over from the
// step from, 0 without one or for another decision. CI runs the whole gate on it,
// as a person has to be able to merge it.
func pullToHandOver(item store.Item, from string, d flow.Decision) (int, error) {
	again := slices.ContainsFunc(d.Actions, func(a flow.Action) bool { return a.Kind == flow.ActionHandover })
	if d.Step != flow.StepHandover || from == flow.StepHandover && !again || !strings.EqualFold(item.Ref.Repo, ownRepo) {
		return 0, nil
	}
	return pullOf(item)
}

// requestFullGate asks for the whole gate on the pull request of pullToHandOver.
func (r *Reactor) requestFullGate(ctx context.Context, tx store.Tx, item *store.Item, from string, d flow.Decision, position int64) error {
	pull, err := pullToHandOver(*item, from, d)
	if err != nil || pull == 0 {
		return err
	}
	w := write{ID: fmt.Sprintf("write/%s/%d/%s", item.Ref, position, writeFullGate), Action: flow.Action{Kind: writeFullGate, Pull: pull}}
	return r.askWriteTx(ctx, tx, item.Ref, w)
}

// labelForPerson has CI run the whole gate on an open pull request, unless CI
// ended it for the head already.
func (r *Reactor) labelForPerson(ctx context.Context, repo string, pull int) error {
	if r.host == nil || r.gate == nil {
		return errNoCodeHost
	}
	state, err := r.host.PullFacts(ctx, repo, pull)
	if err != nil || state.State != events.StateOpen || state.Gate == events.GateFull {
		return err
	}
	return r.gate.RequestFullGate(ctx, repo, pull)
}

// pullOf is the pull request the state of an item follows, 0 without one.
func pullOf(item store.Item) (int, error) {
	if len(item.State) == 0 {
		return 0, nil
	}
	var st struct {
		Pull   int `json:"pull"`
		Opened *struct {
			Pull int `json:"pull"`
		} `json:"opened"`
	}
	if err := json.Unmarshal(item.State, &st); err != nil {
		return 0, fmt.Errorf("the state of %s: %w", item.Ref, err)
	}
	if st.Pull == 0 && st.Opened != nil {
		return st.Opened.Pull, nil
	}
	return st.Pull, nil
}

// statusRight checks the right the light check needs. Without it nothing gets
// stuck, so the line is advice.
func (l *repositoryList) statusRight() {
	if !strings.EqualFold(l.Repo.Repo, ownRepo) || !l.train() {
		return
	}
	const name = "permission Commit statuses: write (light check)"
	switch {
	case l.permissions == nil:
		l.line(false, name, CheckUnknown, "the permissions of the installation were not read", "first get the app installed and readable", docPerms)
	case grants(l.permissions["statuses"], "write"):
		l.line(false, name, CheckYes, "", "", "")
	default:
		l.line(false, name, CheckNo, "without it the whole gate runs on each pull request before it gets on a merge train", doGrant, docPerms)
	}
}
