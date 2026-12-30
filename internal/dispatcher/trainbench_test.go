package dispatcher

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/GravionLabs/partition/internal/events"
	"github.com/GravionLabs/partition/internal/fake"
	"github.com/GravionLabs/partition/internal/flow"
	"github.com/GravionLabs/partition/internal/store"
)

// trainBench drives merge trains on the fake of the store and the fake code
// host. As the reaction loop does, a pass merges what is asked for or lets it on
// a train, and then goes on with the trains. Nothing is kept beside the store
// from one pass to the next but the waits of merges.
type trainBench struct {
	t    *testing.T
	m    *memoryStore
	host *fake.CodeHost
	// asked is what the merges ask; a test may put something around host.
	asked CodeHost
	// trains is what the trains ask, and logged takes the log when it is set.
	trains TrainHost
	logged *bytes.Buffer
	size   int
	listed []string
	// repo is that of the items, the one of partition unless a test sets another.
	repo string
	// accepted is what the merges carry of the accepted text.
	accepted flow.ProtectedMerge
	mu       sync.Mutex
	waiting  map[string]mergeWait
	gate     fullGate
}

// hostLog takes the events of the fake code host.
type hostLog struct {
	events.Log
	m *memoryStore
}

func (l hostLog) AppendEvent(ctx context.Context, ev store.NewEvent) (int64, bool, error) {
	return l.m.AppendEvent(ctx, ev)
}

// newTrainBench is a bench whose trains are full with size pull requests; with
// 0 the merges are direct.
func newTrainBench(t *testing.T, size int) *trainBench {
	m := newMemoryStore(t)
	host := fake.NewCodeHost(hostLog{m: m})
	b := &trainBench{t: t, m: m, host: host, asked: host, trains: host, size: size, repo: repo, waiting: map[string]mergeWait{}}
	b.gate = fullGate{host: host, now: m.clock.Now, log: b.log(), mu: &b.mu, waits: map[string]gateWait{}, missing: new(bool)}
	return b
}

func (b *trainBench) check(err error) {
	b.t.Helper()
	if err != nil {
		b.t.Fatal(err)
	}
}

func (b *trainBench) log() *slog.Logger {
	if b.logged != nil {
		return slog.New(slog.NewTextHandler(b.logged, nil))
	}
	return slog.New(slog.DiscardHandler)
}

func (b *trainBench) reads() itemReads {
	return itemReads{
		since: func(ctx context.Context, ref store.ItemRef, position int64) (store.Item, []store.Event, error) {
			item, err := b.m.GetItem(ctx, ref)
			if err != nil {
				return item, nil, err
			}
			after, err := b.m.EventsAfter(ctx, ref, position)
			return item, after, err
		},
		replay: func(context.Context, store.ItemRef) (string, bool, error) { return "", false, nil },
	}
}

func (b *trainBench) merger() merger {
	return merger{store: b.m, host: b.asked, flows: flow.Builtin(), gate: b.gate, trainRefused: b.driver().refused, log: b.log(),
		listed: func(string) []string { return b.listed }, requiredOnly: func(string) bool { return false }}
}

func (b *trainBench) driver() trainDriver {
	return trainDriver{store: b.m, trains: b.trains, host: b.asked, now: b.m.clock.Now, log: b.log(),
		mu: &sync.Mutex{}, ciMu: &sync.Mutex{}, ci: map[string]time.Time{},
		record: func(_ context.Context, ref store.ItemRef, typ, key string, payload json.RawMessage) error {
			b.append(ref, typ, key, payload)
			return nil
		},
	}.mergingWith(b.merger, func(_ context.Context, _ store.ItemRef, fn func(itemReads) error) error { return fn(b.reads()) })
}

func (b *trainBench) order() mergeOrder {
	return mergeOrder{store: b.m, host: b.asked, flows: flow.Builtin(), gate: b.gate, now: b.m.clock.Now, log: b.log(), mu: &b.mu, waiting: b.waiting}
}

func (b *trainBench) append(ref store.ItemRef, typ, key string, payload json.RawMessage) {
	b.t.Helper()
	_, _, err := b.m.AppendEvent(b.t.Context(), store.NewEvent{Source: store.SourceDispatcher, Key: key, Type: typ, Item: &ref, Payload: payload})
	b.check(err)
}

// ref is an item of the repository of the bench.
func (b *trainBench) ref(number int) store.ItemRef {
	return store.ItemRef{Repo: b.repo, Number: number}
}

// approved is an accepted item in the merge step whose pull request has green
// checks.
func (b *trainBench) approved(number, pull int, head string, files ...string) {
	b.t.Helper()
	b.m.items[b.ref(number)] = store.Item{Ref: b.ref(number), FlowName: "default", FlowVersion: latestDefault, Step: flow.StepMerge,
		Policy: json.RawMessage(`{"base":"main"}`)}
	item := b.ref(number)
	b.m.write(events.SourceGitHub, events.ItemAccepted, &item, struct{}{})
	b.check(b.host.Push(b.t.Context(), b.ref(number), pull, head, "agent/"+strconv.Itoa(number)+"-delivery"))
	b.check(b.host.SetFiles(b.repo, pull, files...))
	b.check(b.host.Checks(b.t.Context(), b.repo, pull, events.ConclusionSuccess))
}

// ask asks for the merge of the pull request, as the flow does.
func (b *trainBench) ask(number, pull int, head string) {
	b.t.Helper()
	at := int64(len(b.m.log))
	action := flow.Action{Kind: flow.ActionMerge, Pull: pull, Head: head, Method: "squash",
		Gates: []string{flow.GateChecksGreen, flow.GateApprovedCommit}, Protected: &b.accepted}
	if b.size > 0 {
		action.Train = &flow.TrainRules{Size: b.size, WaitMinutes: 10}
	}
	b.append(b.ref(number), EventMergeRequested, fmt.Sprintf("merge/%s/%d", b.ref(number), at), b.m.json(mergeRequest{Request: at, Action: action}))
}

// boarded asks for the merge of an approved pull request and does one pass.
func (b *trainBench) boarded(number, pull int, head string) {
	b.t.Helper()
	b.approved(number, pull, head)
	b.ask(number, pull, head)
	b.check(b.pass())
}

// openMerges are the merge requests of an item without an outcome.
func (b *trainBench) openMerges(ref store.ItemRef) []pendingMerge {
	b.t.Helper()
	var out []pendingMerge
	for _, ev := range b.m.where(func(ev store.Event) bool { return ev.Type == EventMergeRequested && *ev.Item == ref }) {
		answered := slices.ContainsFunc([]string{"merged/", "refused/", "failed/"}, func(prefix string) bool {
			got, _ := b.m.EventByKey(b.t.Context(), store.SourceDispatcher, prefix+ev.Key)
			return got != nil
		})
		if !answered {
			m := pendingMerge{key: ev.Key}
			b.m.read(ev, &m.mergeRequest)
			out = append(out, m)
		}
	}
	return out
}

func (b *trainBench) pass() error {
	b.t.Helper()
	ctx := b.t.Context()
	for _, number := range []int{7, 8, 9} {
		var boarding, refused []boarder
		merges, err := b.driver().without(ctx, b.ref(number), b.openMerges(b.ref(number)))
		b.check(err)
		merges, first, err := b.order().due(ctx, b.ref(number), merges, func(ctx context.Context, position int64) (bool, error) {
			return b.merger().withdrawnSince(ctx, b.reads(), b.ref(number), position)
		})
		b.check(err)
		for _, m := range merges {
			m := b.merger().guarded(b.reads(), b.ref(number), m)
			m.waits = func(ctx context.Context, facts events.PullState) bool {
				return b.order().waitsFor(ctx, m.key, b.repo, m.Pull, facts, first) != nil
			}
			if m.Train != nil {
				m.board = func(base string, workflows bool) {
					m.Workflows = workflows
					boarding = append(boarding, boarder{m: m, base: base})
				}
				m.refused = func(base, reason string) { refused = append(refused, boarder{m, base, reason}) }
			}
			if typ, o := b.merger().merge(ctx, b.ref(number), m.mergeRequest); typ != "" {
				b.append(b.ref(number), typ, mergeOutcomeKey(typ, m.key), b.m.json(o))
			}
		}
		b.check(b.driver().boardAll(ctx, b.ref(number), boarding, refused))
	}
	return b.driver().run(ctx)
}

func (b *trainBench) settle() {
	b.t.Helper()
	for range 8 {
		b.check(b.pass())
	}
}

func (b *trainBench) merged() []int {
	var out []int
	for _, m := range b.host.Merges() {
		out = append(out, m.Pull)
	}
	return out
}

func (b *trainBench) wantMerged(want ...int) {
	b.t.Helper()
	if got := b.merged(); !slices.Equal(got, want) {
		b.t.Fatalf("merged %v, want %v", got, want)
	}
}

func (b *trainBench) wantBuilds(n int) [][]string {
	b.t.Helper()
	builds := b.host.Builds()
	if len(builds) != n {
		b.t.Fatalf("builds %v, want %d", builds, n)
	}
	return builds
}

func (b *trainBench) wantNoBranches() {
	b.t.Helper()
	if left := b.host.TrainBranches(); len(left) != 0 {
		b.t.Errorf("branches of trains left: %v", left)
	}
}

// outcomes are those of the merge requests of an item, in order.
func (b *trainBench) outcomes(number int) []flow.MergeOutcome {
	b.t.Helper()
	var out []flow.MergeOutcome
	for _, ev := range b.m.where(func(ev store.Event) bool {
		return ev.Item != nil && *ev.Item == b.ref(number) &&
			slices.Contains([]string{flow.EventMergeDone, flow.EventMergeRefused, flow.EventMergeFailed}, ev.Type)
	}) {
		var o flow.MergeOutcome
		b.m.read(ev, &o)
		out = append(out, o)
	}
	return out
}

// wantOutcomes wants the outcomes of an item by their keys and reasons.
func (b *trainBench) wantOutcomes(number int, want ...string) {
	b.t.Helper()
	var got []string
	for _, ev := range b.m.where(func(ev store.Event) bool {
		return ev.Item != nil && *ev.Item == b.ref(number) && strings.HasPrefix(ev.Type, "item.merge_") && ev.Type != EventMergeRequested
	}) {
		var o flow.MergeOutcome
		b.m.read(ev, &o)
		prefix, _, _ := strings.Cut(ev.Key, "/")
		got = append(got, strings.TrimSpace(prefix+" "+o.Reason))
	}
	if !slices.Equal(got, want) {
		b.t.Errorf("outcomes of item %d %q, want %q", number, got, want)
	}
}

// trainEvents are the payloads of the train events of a type.
func (b *trainBench) trainEvents(typ string) []events.Train {
	b.t.Helper()
	var out []events.Train
	for _, ev := range b.m.events(typ) {
		var p events.Train
		b.m.read(ev, &p)
		out = append(out, p)
	}
	return out
}

func (b *trainBench) wantSteps(want ...string) {
	b.t.Helper()
	got := must(TrainSteps(b.m)(b.t.Context(), repo))(b.t)
	for _, commit := range want {
		if !got[commit] {
			b.t.Errorf("%s is no step", commit)
		}
	}
	if len(got) != len(want) {
		b.t.Errorf("steps %v, want %v", got, want)
	}
}
