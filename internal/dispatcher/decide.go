package dispatcher

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strconv"
	"time"

	"github.com/GravionLabs/partition/internal/events"
	"github.com/GravionLabs/partition/internal/flow"
	"github.com/GravionLabs/partition/internal/protocol"
	"github.com/GravionLabs/partition/internal/store"
)

// acceptedLabels returns the labels of an item.accepted event, nil for any
// other event. An item accepted before the event carried labels has none.
func acceptedLabels(ev *store.Event) ([]string, error) {
	if ev.Type != events.ItemAccepted {
		return nil, nil
	}
	var item events.Item
	if err := json.Unmarshal(ev.Payload, &item); err != nil {
		return nil, fmt.Errorf("event %d: %w", ev.Position, err)
	}
	return item.Labels, nil
}

// policyOf returns the policy of an item: the stored one, else that of its
// route for the labels of its acceptance. It is stored with the item, which it
// then owns, at its item.accepted event; an item that moved before it had one
// stored gets it at its next event. An item no event has moved yet also takes
// the flow of its route, at the version the route names, else the latest. Until
// its item.accepted event, a route without a version leaves it on the version
// it has of that flow.
func (r *Reactor) policyOf(set ReactorRepositories, item *store.Item, eventType string, labels []string) (flow.Policy, error) {
	var policy flow.Policy
	if len(item.Policy) > 0 {
		if err := json.Unmarshal(item.Policy, &policy); err != nil {
			return policy, fmt.Errorf("the stored policy: %w", err)
		}
		return policy, nil
	}
	switch item.Ref.Kind {
	case store.KindTask:
		return r.taskPolicy(set, item)
	case store.KindRelease:
		return r.releasePolicy(set, item)
	}
	name, version, policy, err := set.Route(item.Ref.Repo, labels)
	if err != nil {
		return policy, err
	}
	// Events before item.accepted were routed without the labels, maybe to
	// another version; the item that had such events is routed anew with them.
	routedEarly := eventType == flow.EventItemAccepted && item.ProcessedPosition > 0
	if item.Step == flow.StepNew && (item.FlowName != name || version != 0 || routedEarly) {
		f, ok := r.flows.Latest(name)
		if version != 0 {
			f, ok = r.flows.Registered(name, version)
		}
		if !ok {
			return policy, fmt.Errorf("no flow %q of version %d", name, version)
		}
		item.FlowName, item.FlowVersion = f.Name(), f.Version()
	}
	data, err := json.Marshal(policy)
	if err != nil {
		return policy, err
	}
	if err := flow.Validate(flow.SchemaPolicy, data); err != nil {
		return policy, fmt.Errorf("policy: %w", err)
	}
	if eventType == flow.EventItemAccepted || item.Step != flow.StepNew {
		item.Policy = data
		if item.Owner == "" {
			item.Owner = policy.User
		}
	}
	return policy, nil
}

// taskPolicy returns the policy of the configuration for a task without a
// stored one, and stores it with the task. A repository that is not configured
// gives a policy without a user, which ends the task as failed.
func (r *Reactor) taskPolicy(set ReactorRepositories, item *store.Item) (flow.Policy, error) {
	policy, err := set.TaskPolicy(item.Ref.Repo, item.FlowName)
	if errors.Is(err, flow.ErrRepoNotConfigured) {
		return flow.Policy{}, nil
	}
	if err != nil {
		return policy, err
	}
	data, err := json.Marshal(policy)
	if err != nil {
		return policy, err
	}
	if err := flow.Validate(flow.SchemaPolicy, data); err != nil {
		return policy, fmt.Errorf("policy: %w", err)
	}
	item.Policy, item.Owner = data, policy.User
	return policy, nil
}

// refuseWrites refuses a decision of a task or release that would merge, hand
// over or write to a tracker or code host: a task only runs sessions (ADR
// 0006), but the flow.SyncMerger merges the solution of a conflict, and the writes of a release built so far, the start of the run of its
// candidate and the issues of its faults (ADR 0008), are actions of their own.
func refuseWrites(kind store.Kind, f flow.Flow, d flow.Decision) error {
	_, merges := f.(flow.SyncMerger)
	for _, a := range d.Actions {
		if merges && a.Kind == flow.ActionMerge && a.Sync != nil {
			continue
		}
		switch a.Kind {
		case flow.ActionMerge, flow.ActionReadPull, flow.ActionHandover, flow.ActionResume, writeClose, writeDeleteBranch, flow.ActionPublishReport, flow.ActionFileFaults:
			return fmt.Errorf("a %s may not %s", kind, a.Kind)
		}
	}
	return nil
}

// currentPolicy is the policy a flow decides with: with the stored prompts,
// and without a user when the flow is a flow.RepositoryBound and its
// repository is switched off by now.
func (r *Reactor) currentPolicy(ctx context.Context, tx store.Tx, set ReactorRepositories, f flow.Flow,
	item *store.Item, policy flow.Policy,
) (flow.Policy, error) {
	if _, bound := f.(flow.RepositoryBound); bound {
		switch _, err := set.TaskPolicy(item.Ref.Repo, f.Name()); {
		case errors.Is(err, flow.ErrRepoNotConfigured):
			policy.User = ""
		case err != nil:
			return policy, err
		}
	}
	// A replay run keeps the prompts of its configuration.
	if replayed, err := r.replay.has(ctx, tx, item.Ref); err != nil || replayed {
		return policy, err
	}
	return r.withStoredPrompts(ctx, tx, policy)
}

// withStoredPrompts is the policy with the prompts a person stored in place of
// its own. The policy of the item stays as it is stored, so removing a prompt
// brings back that of the configuration or the default.
func (r *Reactor) withStoredPrompts(ctx context.Context, tx store.Tx, policy flow.Policy) (flow.Policy, error) {
	stored, err := r.store.PromptVersionsTx(ctx, tx)
	if err != nil || len(stored) == 0 {
		return policy, err
	}
	prompts := maps.Clone(policy.Prompts)
	if prompts == nil {
		prompts = map[string]string{}
	}
	versions := map[string]int64{}
	for role, v := range stored {
		prompts[role], versions[role] = *v.Text, v.Version
	}
	policy.Prompts, policy.PromptVersions = prompts, versions
	return policy, nil
}

// sessionOf is the session a job of a flow asks a worker for.
func sessionOf(job flow.Job) protocol.Session {
	return protocol.Session{
		Role: job.Role, Prompt: job.Prompt, Ref: job.Ref, Base: job.Base, Tier: job.Tier,
		Harness: job.Harness, Model: job.Model, ResultSchema: job.ResultSchema,
	}
}

// decide calls the flow, checks its decision and stores it in tx: the item's
// step, state and sessions, the jobs, the flow's events and the actions.
func (r *Reactor) decide(ctx context.Context, tx store.Tx, f flow.Flow, policy flow.Policy, item *store.Item, ev *store.Event) error {
	_, set := r.pin(ctx)
	in := flow.Item{
		Repo: item.Ref.Repo, Number: item.Ref.Number, Owner: item.Owner,
		Step: item.Step, SessionsUsed: item.SessionsUsed, State: item.State,
	}
	payload := ev.Payload
	if len(payload) == 0 {
		payload = json.RawMessage(`{}`)
	}
	paused, err := r.store.PausedTx(ctx, tx, item.Ref.Repo, ev.Time)
	if err != nil {
		return err
	}
	policy, err = r.currentPolicy(ctx, tx, set, f, item, policy)
	if err != nil {
		return err
	}
	d := f.Decide(in, flow.Event{
		Position: ev.Position, Source: ev.Source, Key: ev.Key, Type: ev.Type, Time: ev.Time, Payload: payload,
		PausedSeconds: int64(paused / time.Second),
	}, policy)
	kind := item.Ref.Kind
	if flow.IsTask(f) {
		kind = store.KindTask
	}
	if kind != store.KindIssue {
		if err := refuseWrites(kind, f, d); err != nil {
			return err
		}
	}
	// A Sync loosens the guard of workflow files.
	if _, merges := f.(flow.SyncMerger); !merges && slices.ContainsFunc(d.Actions, func(a flow.Action) bool { return a.Sync != nil }) {
		return fmt.Errorf("the flow %s may not merge the solution of a conflict", f.Name())
	}
	if only, ok := f.(flow.Restricted); ok {
		for _, a := range d.Actions {
			if !only.Allows(a.Kind) {
				return fmt.Errorf("the flow %s may not %s", f.Name(), a.Kind)
			}
		}
	}
	if err := flow.Check(in, policy, d); err != nil {
		return err
	}
	if err := r.checkTaskResult(ctx, tx, f, item.Ref, ev, d); err != nil {
		return err
	}
	if flow.Subscribed(f, flow.EventItemTakenOver) && ev.Type != flow.EventItemTakenOver {
		taken, err := r.takenOverAfter(ctx, tx, item.Ref, ev.Position)
		if err != nil {
			return err
		}
		if taken {
			startsNothing(&d)
		}
	}
	if ev.Type == store.EventJobResult {
		if err := (repairNames{store: r.store, log: r.log}).ofResult(ctx, tx, f, item, ev); err != nil {
			return err
		}
	}
	if err := r.requestDeployment(ctx, tx, item.Ref, in.Step, d); err != nil {
		return err
	}
	out := flow.Apply(in, d)
	item.Step, item.State, item.SessionsUsed = out.Step, out.State, out.SessionsUsed

	for _, job := range d.Jobs {
		var accepted events.Item
		if job.Priority >= flow.PriorityStart && item.Ref.Kind == store.KindIssue {
			var err error
			if accepted, err = r.lastAcceptance(ctx, tx, item.Ref); err != nil {
				return err
			}
		}
		id, err := r.store.EnqueueJob(ctx, tx, store.JobSpec{
			User: job.User, Item: item.Ref, Needs: job.RequiredTags, Priority: job.Priority, Waiting: accepted.Waiting,
			Paths:         accepted.Paths,
			Cause:         ev.Position,
			PromptVersion: job.PromptVersion, PartVersions: job.PartVersions,
			Session: sessionOf(job),
		})
		if err != nil {
			return err
		}
		r.log.Info("job enqueued", "item", item.Ref.String(), "job", jobPrefix+strconv.FormatInt(id, 10),
			"role", job.Role, "tier", job.Tier, "sessions_used", item.SessionsUsed, "waiting", accepted.Waiting)
	}
	prefix := fmt.Sprintf("flow/%s/%d/", item.Ref, ev.Position)
	for _, e := range d.Events {
		if err := r.appendTx(ctx, tx, item.Ref, e.Type, prefix+e.Key, e.Payload); err != nil {
			return err
		}
	}
	for i, a := range d.Actions {
		action, err := json.Marshal(a)
		if err != nil {
			return err
		}
		switch a.Kind {
		case flow.ActionMerge:
			payload, merr := json.Marshal(mergeRequest{Request: ev.Position, Action: a})
			if merr != nil {
				return merr
			}
			pauses, perr := r.store.PausesTx(ctx, tx)
			if perr != nil {
				return perr
			}
			typ := EventMergeRequested
			if _, paused := pauses.Covering(item.Ref.Repo); paused {
				typ = EventMergeHeld
			}
			err = r.appendTx(ctx, tx, item.Ref, typ, fmt.Sprintf("merge/%s/%d", item.Ref, ev.Position), payload)
		case flow.ActionReadPull:
			payload, merr := json.Marshal(readRequest{Request: ev.Position, Pull: a.Pull, Head: a.Head})
			if merr != nil {
				return merr
			}
			err = r.appendTx(ctx, tx, item.Ref, EventPullReadRequested, fmt.Sprintf("read/%s/%d", item.Ref, ev.Position), payload)
		case flow.ActionTimer:
			at := a.At.UTC().Format(time.RFC3339Nano)
			payload, merr := json.Marshal(timerSet{
				Name: a.Name, At: a.At.UTC(), FiredKey: fmt.Sprintf("fired/%s/%s/%s", item.Ref, a.Name, at),
			})
			if merr != nil {
				return merr
			}
			err = r.appendTx(ctx, tx, item.Ref, store.EventTimerSet, fmt.Sprintf("timer/%s/%s/%s", item.Ref, a.Name, at), payload)
		case flow.ActionReadBase:
			if item.Ref.Kind != store.KindRelease {
				return fmt.Errorf("only a release may %s", a.Kind)
			}
			err = r.requestBaseRead(ctx, tx, item.Ref, ev.Position)
		case flow.ActionStartRun, flow.ActionStartCheck, flow.ActionReadRun, flow.ActionReadReleaseRun, flow.ActionWriteFaults, flow.ActionReadFaults,
			flow.ActionOpenRelease, flow.ActionReadRelease, flow.ActionMergeRelease:
			if item.Ref.Kind != store.KindRelease {
				return fmt.Errorf("only a release may %s", a.Kind)
			}
			err = r.requestRun(ctx, tx, item.Ref, ev.Position, a)
		case flow.ActionStartTest, flow.ActionDropTest:
			if item.Ref.Kind != store.KindRelease {
				return fmt.Errorf("only a release may %s", a.Kind)
			}
			if a.Kind == flow.ActionDropTest {
				err = r.dropTest(ctx, tx, item.Ref, a.Task)
			} else {
				err = r.requestTest(ctx, tx, item.Ref, ev.Position, a)
			}
		case flow.ActionDropJob:
			err = r.store.DropJobTx(ctx, tx, item.Ref)
		case flow.ActionClaim, flow.ActionRelease:
			err = r.claim(ctx, tx, item.Ref, ev, a, i)
		default:
			if a.Kind == flow.ActionCloseRelease && item.Ref.Kind != store.KindRelease {
				return fmt.Errorf("only a release may %s", a.Kind)
			}
			err = r.requestWrite(ctx, tx, item.Ref, fmt.Sprintf("write/%s/%d/%d", item.Ref, ev.Position, i), action)
		}
		if err != nil {
			return err
		}
	}
	// After the close, so that a deletion never holds it up.
	if item.Ref.Kind == store.KindIssue && d.Step == flow.StepMerged && in.Step != flow.StepMerged && set.DeleteBranches(item.Ref.Repo) {
		if err := r.requestBranchDeletion(ctx, tx, item.Ref, ev); err != nil {
			return err
		}
	}
	if item.Ref.Kind == store.KindIssue {
		if err := r.requestFullGate(ctx, tx, item, in.Step, d, ev.Position); err != nil {
			return err
		}
	}
	if f.Name() == flow.KindCandidate && d.Step != in.Step && slices.Contains(flow.TaskSteps(), d.Step) {
		if err := r.tellRelease(ctx, tx, item.Ref, ev, d); err != nil {
			return err
		}
	}
	if d.Step != in.Step {
		r.log.Info("step changed", "item", item.Ref.String(), "from", in.Step, "to", d.Step)
	}
	return nil
}

// requestWrite asks for a write to the tracker, after the commit.
func (r *Reactor) requestWrite(ctx context.Context, tx store.Tx, ref store.ItemRef, id string, action json.RawMessage) error {
	body, err := json.Marshal(map[string]any{"id": id, "action": action})
	if err != nil {
		return err
	}
	return r.appendTx(ctx, tx, ref, events.TrackerWrite, id, body)
}

// claim answers a claim of an item on a name in its repository, or ends the one
// it has. The claims are in the log only: the last of the events that grant or
// release a name says which item has it and until when. The lock on the name
// makes the answer hold when two items ask at the same time.
func (r *Reactor) claim(ctx context.Context, tx store.Tx, ref store.ItemRef, ev *store.Event, a flow.Action, index int) error {
	last, err := r.store.LastNamedTx(ctx, tx, ref.Repo, a.Name, flow.EventClaimed, EventClaimReleased)
	if err != nil {
		return err
	}
	c := flow.Claim{Request: ev.Position, Name: a.Name, Until: a.At.UTC()}
	typ := flow.EventClaimed
	var held flow.Claim
	if last != nil {
		if err := json.Unmarshal(last.Payload, &held); err != nil {
			return fmt.Errorf("event %d: %w", last.Position, err)
		}
	}
	own := last != nil && *last.Item == ref
	switch {
	case a.Kind == flow.ActionRelease && !own:
		return nil
	case a.Kind == flow.ActionRelease:
		typ = EventClaimReleased
	case last != nil && !own && ev.Time.Before(held.Until):
		typ, c.Until, c.By = flow.EventClaimRefused, held.Until, last.Item.String()
	}
	payload, err := json.Marshal(c)
	if err != nil {
		return err
	}
	r.log.Info("claim", "item", ref.String(), "name", a.Name, "outcome", typ, "until", c.Until, "by", c.By)
	return r.appendTx(ctx, tx, ref, typ, fmt.Sprintf("claim/%s/%d/%d", ref, ev.Position, index), payload)
}

// lastAcceptance returns the payload of the last item.accepted of the item,
// zero when there is none.
func (r *Reactor) lastAcceptance(ctx context.Context, tx store.Tx, ref store.ItemRef) (events.Item, error) {
	var item events.Item
	all, err := r.store.EventsAfterTx(ctx, tx, ref, 0)
	if err != nil {
		return item, err
	}
	for _, ev := range slices.Backward(all) {
		if ev.Type != events.ItemAccepted {
			continue
		}
		if err := json.Unmarshal(ev.Payload, &item); err != nil {
			return item, fmt.Errorf("event %d: %w", ev.Position, err)
		}
		break
	}
	return item, nil
}

// requestDeployment records the deployment of a release that ends as released.
func (r *Reactor) requestDeployment(ctx context.Context, tx store.Tx, ref store.ItemRef, before string, d flow.Decision) error {
	if ref.Kind != store.KindRelease || before == flow.StepReleased || d.Step != flow.StepReleased {
		return nil
	}
	var st flow.ReleaseState
	if err := json.Unmarshal(d.State, &st); err != nil {
		return fmt.Errorf("the state of %s: %w", ref, err)
	}
	version := st.Version
	if version == "" && st.Candidate != nil {
		version = st.Candidate.Version
	}
	return r.store.RequestDeploymentTx(ctx, tx, ref, version)
}

// checkTaskResult checks what the session of a task that ends as done reported.
func (r *Reactor) checkTaskResult(ctx context.Context, tx store.Tx, f flow.Flow, ref store.ItemRef, ev *store.Event, d flow.Decision) error {
	if ev.Type != store.EventJobResult || d.Step != flow.StepDone {
		return nil
	}
	switch f.Name() {
	case flow.KindObserve:
		return r.checkReport(ctx, tx, ref, ev)
	case flow.KindLearn:
		return r.checkRules(ctx, tx, ref, ev)
	}
	return nil
}
