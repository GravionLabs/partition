package dispatcher

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"strconv"
	"time"

	"github.com/GravionLabs/partition/internal/flow"
	"github.com/GravionLabs/partition/internal/protocol"
	"github.com/GravionLabs/partition/internal/store"
)

// Defaults of ReactorOptions.
const (
	DefaultFlow  = "default"
	DefaultSweep = 30 * time.Second
	// listenRetry is the pause before a lost listen connection is opened
	// again; the sweep covers the gap.
	listenRetry = 5 * time.Second
)

// Types of the events the reaction loop writes.
const (
	// EventMergeRequested records a merge action of a flow; the merge itself
	// reacts to it.
	EventMergeRequested = "item.merge_requested"
	// EventTrackerWrite asks for a handover or mirror write to the tracker,
	// done after the commit.
	EventTrackerWrite = "tracker.write"
	// EventTrackerWriteDone and EventTrackerWriteFailed are its outcomes. A
	// failed write is tried again after the next event of the item.
	EventTrackerWriteDone   = "tracker.write_done"
	EventTrackerWriteFailed = "tracker.write_failed"
)

// Tracker is what the reaction loop writes to the tracker: a handover and the
// step as a status. A tracker without a status returns nil from Mirror.
type Tracker interface {
	Handover(ctx context.Context, item store.ItemRef, reason string) error
	Mirror(ctx context.Context, item store.ItemRef, step string) error
}

// ReactorOptions configure a Reactor.
type ReactorOptions struct {
	// Store holds the log, the items and the jobs. Required.
	Store *store.Store
	// Flows are the flows items are decided by; nil is flow.Builtin().
	Flows *flow.Registry
	// Flow is the name of the flow a new item starts on, at its latest
	// version; empty is DefaultFlow.
	Flow string
	// Policy is the policy every decision is made with. Required.
	Policy flow.Policy
	// Tracker receives the handover and mirror writes; nil fails each write,
	// and the failure is recorded as an event.
	Tracker Tracker
	// Sweep is the interval of the sweep that covers lost notifications.
	Sweep time.Duration
	// Logger receives the errors and decisions; nil discards them.
	Logger *slog.Logger
}

// Reactor is the reaction loop: it hands the events of each item, in order,
// to the item's flow and stores each decision with its jobs in one
// transaction.
type Reactor struct {
	store   *store.Store
	flows   *flow.Registry
	flow    flow.Flow
	policy  flow.Policy
	tracker Tracker
	sweep   time.Duration
	log     *slog.Logger

	// fault, when set, runs in the transaction of a decision before the
	// commit. Tests use it to fail a decision after its writes.
	fault func(ctx context.Context, tx store.Tx) error
}

// NewReactor returns a reaction loop.
func NewReactor(opts ReactorOptions) (*Reactor, error) {
	if opts.Store == nil {
		return nil, errors.New("dispatcher: a reaction loop needs a store")
	}
	r := &Reactor{store: opts.Store, flows: opts.Flows, policy: opts.Policy, tracker: opts.Tracker, sweep: opts.Sweep, log: opts.Logger}
	if r.flows == nil {
		r.flows = flow.Builtin()
	}
	name := opts.Flow
	if name == "" {
		name = DefaultFlow
	}
	f, ok := r.flows.Latest(name)
	if !ok {
		return nil, fmt.Errorf("dispatcher: no flow %q", name)
	}
	r.flow = f
	data, err := json.Marshal(opts.Policy)
	if err != nil {
		return nil, err
	}
	if err := flow.Validate(flow.SchemaPolicy, data); err != nil {
		return nil, fmt.Errorf("dispatcher: policy: %w", err)
	}
	if r.sweep <= 0 {
		r.sweep = DefaultSweep
	}
	if r.log == nil {
		r.log = slog.New(slog.DiscardHandler)
	}
	return r, nil
}

// FlowName names the flow new items start on, with its version.
func (r *Reactor) FlowName() string { return r.flow.Name() + " v" + strconv.Itoa(r.flow.Version()) }

// Run reacts until ctx ends: after each notification of a new event, and
// every Sweep in case a notification was lost.
func (r *Reactor) Run(ctx context.Context) {
	wake := make(chan struct{}, 1)
	notify := func() {
		select {
		case wake <- struct{}{}:
		default:
		}
	}
	go func() {
		for ctx.Err() == nil {
			if err := r.store.Listen(ctx, notify); err != nil && ctx.Err() == nil {
				r.log.Warn("listening for events failed", "error", err)
				select {
				case <-ctx.Done():
				case <-time.After(listenRetry):
				}
			}
		}
	}()
	ticker := time.NewTicker(r.sweep)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-wake:
		case <-ticker.C:
		}
		if err := r.ProcessAll(ctx); err != nil && ctx.Err() == nil {
			r.log.Error("reaction failed", "error", err)
		}
	}
}

// ProcessAll processes every item with an event after its processed
// position. An item that fails is logged and skipped; the others go on.
func (r *Reactor) ProcessAll(ctx context.Context) error {
	items, err := r.store.ItemsBehind(ctx)
	if err != nil {
		return err
	}
	var failed error
	for _, ref := range items {
		if err := r.ProcessItem(ctx, ref); err != nil {
			r.log.Error("reaction failed", "item", ref.String(), "error", err)
			failed = errors.Join(failed, fmt.Errorf("%s: %w", ref, err))
		}
	}
	return failed
}

// ProcessItem decides every event of the item after its processed position,
// one transaction per event. Once it has caught up, it does the tracker
// writes that are due: those of this pass and those that failed before. A
// pass that handled only recorded outcomes of writes does no writes, so a
// tracker that is down is tried again on the next event, not in a loop.
func (r *Reactor) ProcessItem(ctx context.Context, ref store.ItemRef) error {
	due, last := false, int64(0)
	for {
		ev, err := r.step(ctx, ref)
		if err != nil {
			return err
		}
		if ev != nil {
			// The outcome of a write is no new event for the writes: a
			// done write of one pass would else try the failed write of
			// the same pass again.
			due = due || (ev.Type != EventTrackerWriteFailed && ev.Type != EventTrackerWriteDone)
			last = ev.Position
			continue
		}
		if !due {
			return nil
		}
		// The outcomes of the writes are events of the item: the loop
		// handles them without writing again.
		due = false
		if err := r.writes(ctx, ref, last); err != nil {
			return err
		}
	}
}

// step decides the next event of an item. The step change, the appended
// events, the enqueued jobs and the processed position are one transaction,
// held under the advisory lock of the item. It returns the event, or nil
// when there is none.
func (r *Reactor) step(ctx context.Context, ref store.ItemRef) (*store.Event, error) {
	var handled *store.Event
	err := r.store.InTx(ctx, func(ctx context.Context, tx store.Tx) error {
		handled = nil
		if err := r.store.LockItem(ctx, tx, ref); err != nil {
			return err
		}
		item, err := r.store.GetItemTx(ctx, tx, ref)
		if errors.Is(err, store.ErrNotFound) {
			item = store.Item{Ref: ref, FlowName: r.flow.Name(), FlowVersion: r.flow.Version(), Step: flow.StepNew}
		} else if err != nil {
			return err
		}
		f, ok := r.flows.Get(item.FlowName, item.FlowVersion)
		if !ok {
			return fmt.Errorf("item %s is on flow %s v%d, which is not registered", ref, item.FlowName, item.FlowVersion)
		}
		ev, err := r.store.NextEventTx(ctx, tx, ref, item.ProcessedPosition)
		if err != nil || ev == nil {
			return err
		}
		if flow.Subscribed(f, ev.Type) {
			if err := r.decide(ctx, tx, f, &item, ev); err != nil {
				return fmt.Errorf("event %d (%s): %w", ev.Position, ev.Type, err)
			}
		}
		if err := r.store.PutItem(ctx, tx, item); err != nil {
			return err
		}
		if err := r.store.MarkProcessed(ctx, tx, ref, ev.Position); err != nil {
			return err
		}
		if r.fault != nil {
			if err := r.fault(ctx, tx); err != nil {
				return err
			}
		}
		handled = ev
		return nil
	})
	return handled, err
}

// decide calls the flow, checks its decision and stores it in tx: the item's
// step, state and sessions, the jobs, the flow's events and the actions.
func (r *Reactor) decide(ctx context.Context, tx store.Tx, f flow.Flow, item *store.Item, ev *store.Event) error {
	in := flow.Item{
		Repo: item.Ref.Repo, Number: item.Ref.Number, Owner: item.Owner,
		Step: item.Step, SessionsUsed: item.SessionsUsed, State: item.State,
	}
	payload := ev.Payload
	if len(payload) == 0 {
		payload = json.RawMessage(`{}`)
	}
	d := f.Decide(in, flow.Event{
		Position: ev.Position, Source: ev.Source, Key: ev.Key, Type: ev.Type, Time: ev.Time, Payload: payload,
	}, r.policy)
	if err := flow.Check(in, r.policy, d); err != nil {
		return err
	}
	out := flow.Apply(in, d)
	item.Step, item.State, item.SessionsUsed = out.Step, out.State, out.SessionsUsed

	for _, job := range d.Jobs {
		id, err := r.store.EnqueueJob(ctx, tx, store.JobSpec{
			User: job.User, Item: item.Ref, Needs: job.RequiredTags,
			Session: protocol.Session{
				Role: job.Role, Prompt: job.Prompt, Ref: job.Ref, Base: job.Base, Tier: job.Tier,
				Harness: job.Harness, Model: job.Model, ResultSchema: job.ResultSchema,
			},
		})
		if err != nil {
			return err
		}
		r.log.Info("job enqueued", "item", item.Ref.String(), "job", jobPrefix+strconv.FormatInt(id, 10),
			"role", job.Role, "tier", job.Tier, "sessions_used", item.SessionsUsed)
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
			err = r.appendTx(ctx, tx, item.Ref, EventMergeRequested, fmt.Sprintf("merge/%s/%d", item.Ref, ev.Position), action)
		default:
			id := fmt.Sprintf("write/%s/%d/%d", item.Ref, ev.Position, i)
			body, merr := json.Marshal(map[string]any{"id": id, "action": json.RawMessage(action)})
			if merr != nil {
				return merr
			}
			err = r.appendTx(ctx, tx, item.Ref, EventTrackerWrite, id, body)
		}
		if err != nil {
			return err
		}
	}
	if d.Step != in.Step {
		r.log.Info("step changed", "item", item.Ref.String(), "from", in.Step, "to", d.Step)
	}
	return nil
}

func (r *Reactor) appendTx(ctx context.Context, tx store.Tx, item store.ItemRef, typ, key string, payload json.RawMessage) error {
	_, _, err := r.store.AppendEventTx(ctx, tx, store.NewEvent{
		Source: store.SourceDispatcher, Key: key, Type: typ, Item: &item, Payload: payload,
	})
	return err
}

// write is a requested tracker write.
type write struct {
	ID     string      `json:"id"`
	Action flow.Action `json:"action"`
}

// writes does the tracker writes of the item that are not done yet and
// records each outcome as an event right after its call, in a transaction of
// its own: tracker.write_done, or tracker.write_failed with the error, keyed
// by the triggering position. The item's lock is held throughout, so no other
// goroutine does the same write meanwhile, but no transaction is open during
// a tracker call: a slow tracker does not run into the query timeout, and a
// recorded outcome is never rolled back by a later one.
func (r *Reactor) writes(ctx context.Context, ref store.ItemRef, after int64) error {
	return r.store.HoldItem(ctx, ref, func(ctx context.Context, held store.Held) error {
		var pending []write
		err := held.InTx(ctx, func(ctx context.Context, tx store.Tx) error {
			var err error
			pending, err = r.pendingWrites(ctx, tx, ref)
			return err
		})
		if err != nil {
			return err
		}
		for _, w := range pending {
			failure := r.write(ctx, ref, w.Action)
			outcome := map[string]any{"id": w.ID, "kind": w.Action.Kind}
			typ, key := EventTrackerWriteDone, "done/"+w.ID
			if failure != nil {
				r.log.Warn("tracker write failed", "item", ref.String(), "kind", w.Action.Kind, "error", failure)
				outcome["error"] = failure.Error()
				typ, key = EventTrackerWriteFailed, fmt.Sprintf("failed/%s/%d", w.ID, after)
			} else {
				r.log.Info("tracker written", "item", ref.String(), "kind", w.Action.Kind)
			}
			payload, err := json.Marshal(outcome)
			if err != nil {
				return err
			}
			// A write that ran out of time is recorded all the same.
			err = held.InTx(context.WithoutCancel(ctx), func(ctx context.Context, tx store.Tx) error {
				_, _, err := r.store.AppendEventTx(ctx, tx, store.NewEvent{
					Source: store.SourceDispatcher, Key: key, Type: typ, Item: &ref, Payload: payload,
				})
				return err
			})
			if err != nil {
				return fmt.Errorf("recording the %s write: %w", w.Action.Kind, err)
			}
		}
		return nil
	})
}

// pendingWrites returns the requested writes of the item without a
// tracker.write_done, in order. The caller holds the item's lock; whatever an
// earlier holder appended is committed.
func (r *Reactor) pendingWrites(ctx context.Context, tx store.Tx, ref store.ItemRef) ([]write, error) {
	all, err := r.store.EventsAfterTx(ctx, tx, ref, 0)
	if err != nil {
		return nil, err
	}
	done := map[string]bool{}
	var requested []write
	for _, ev := range all {
		var w write
		switch ev.Type {
		case EventTrackerWriteDone:
			if json.Unmarshal(ev.Payload, &w) == nil {
				done[w.ID] = true
			}
		case EventTrackerWrite:
			if err := json.Unmarshal(ev.Payload, &w); err != nil {
				return nil, fmt.Errorf("event %d: %w", ev.Position, err)
			}
			requested = append(requested, w)
		}
	}
	var pending []write
	for _, w := range requested {
		if !done[w.ID] {
			pending = append(pending, w)
		}
	}
	return pending, nil
}

var errNoTracker = errors.New("no tracker is configured")

func (r *Reactor) write(ctx context.Context, ref store.ItemRef, a flow.Action) error {
	if r.tracker == nil {
		return errNoTracker
	}
	switch a.Kind {
	case flow.ActionHandover:
		return r.tracker.Handover(ctx, ref, a.Reason)
	case flow.ActionMirror:
		return r.tracker.Mirror(ctx, ref, a.Step)
	}
	return fmt.Errorf("unknown tracker write %q", a.Kind)
}
