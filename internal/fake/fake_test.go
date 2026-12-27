package fake

import (
	"context"
	"errors"
	"reflect"
	"slices"
	"testing"
	"time"

	"github.com/GravionLabs/partition/internal/events"
	"github.com/GravionLabs/partition/internal/store"
)

// memory is an event log that keeps the type and key of each new event.
type memory struct {
	keys []string
	seen map[string]bool
}

func (m *memory) AppendEvent(_ context.Context, ev store.NewEvent) (int64, bool, error) {
	if ev.Source != events.SourceGitHub || ev.Item == nil || ev.Item.Number != 7 {
		return 0, false, errors.New("not an event of GitHub for item 7")
	}
	if m.seen[ev.Key] {
		return 0, true, nil
	}
	m.seen[ev.Key] = true
	m.keys = append(m.keys, ev.Type+" "+ev.Key+" "+string(ev.Payload))
	return int64(len(m.keys)), false, nil
}

func (m *memory) LatestPerSubject(context.Context, string, string, ...string) (map[int]store.Event, error) {
	return nil, nil
}

func (m *memory) EventByKey(context.Context, string, string) (*store.Event, error) { return nil, nil }

func (m *memory) RepoEventsSince(context.Context, string, string, time.Time) ([]store.Event, error) {
	return nil, nil
}

const repo = "GravionLabs/sandbox"

func TestTheFakesAppendTheEventsOfGitHub(t *testing.T) {
	ctx := context.Background()
	log := &memory{seen: map[string]bool{}}
	item := store.ItemRef{Repo: repo, Number: 7}
	if err := NewTracker(log).Accept(ctx, item, "gpu"); err != nil {
		t.Fatal(err)
	}
	h := NewCodeHost(log)
	steps := []func() error{
		func() error { return h.Push(ctx, item, 12, "a1", "agent/7-delivery") },
		func() error { return h.Push(ctx, item, 12, "b2", "agent/7-delivery") },
		func() error { return h.Checks(ctx, repo, 12, events.ConclusionFailure) },
		func() error { return h.Close(ctx, repo, 12) },
	}
	for _, step := range steps {
		if err := step(); err != nil {
			t.Fatal(err)
		}
	}
	want := []string{
		`item.accepted GravionLabs/sandbox#7/ready/fake-7 {"number":7,"body_sha256":"fake-7","required_tags":["gpu"]}`,
		`pull_request.opened GravionLabs/sandbox#12/head/a1 {"pull":12,"head":"a1","head_ref":"agent/7-delivery","base_ref":"main"}`,
		`pull_request.head_changed GravionLabs/sandbox#12/head/b2 {"pull":12,"head":"b2","head_ref":"agent/7-delivery","base_ref":"main"}`,
		`checks.completed GravionLabs/sandbox#12/checks/b2/failure {"pull":12,"head":"b2","conclusion":"failure"}`,
		`pull_request.closed GravionLabs/sandbox#12/closed/b2 {"pull":12,"head":"b2","head_ref":"agent/7-delivery","base_ref":"main"}`,
	}
	if !slices.Equal(log.keys, want) {
		t.Errorf("events:\n%q\nwant\n%q", log.keys, want)
	}
	if head, open := h.Head(repo, 12); head != "b2" || open {
		t.Errorf("Head = %s, %v; want b2, closed", head, open)
	}
	if err := h.Checks(ctx, repo, 13, events.ConclusionSuccess); err == nil {
		t.Error("checks of an unknown pull request")
	}
}

func TestTheTrackerRecordsWritesAndFailsOnDemand(t *testing.T) {
	ctx := context.Background()
	tr := NewTracker(&memory{seen: map[string]bool{}})
	item := store.ItemRef{Repo: repo, Number: 7}
	if err := tr.Mirror(ctx, item, "review"); err != nil {
		t.Fatal(err)
	}
	down := errors.New("down")
	tr.Fail(down)
	if err := tr.Handover(ctx, item, "r"); !errors.Is(err, down) {
		t.Errorf("Handover while failing = %v", err)
	}
	tr.Fail(nil)
	for range 2 {
		if err := tr.Handover(ctx, item, "r"); err != nil {
			t.Fatal(err)
		}
	}
	want := []Write{{item, WriteMirror, "review"}, {item, WriteHandover, "r"}, {item, WriteHandover, "r"}}
	if got := tr.Writes(); !slices.Equal(got, want) {
		t.Errorf("writes %+v", got)
	}
	if got := tr.Labels(item); !slices.Equal(got, []string{"agent:handover"}) {
		t.Errorf("labels %v, want the label once", got)
	}
}

func TestTheCodeHostMergesOnlyTheHeadItIsGiven(t *testing.T) {
	ctx := context.Background()
	log := &memory{seen: map[string]bool{}}
	item := store.ItemRef{Repo: repo, Number: 7}
	h := NewCodeHost(log)
	if err := h.Push(ctx, item, 12, "a1", "agent/7-delivery"); err != nil {
		t.Fatal(err)
	}
	if err := h.Checks(ctx, repo, 12, events.ConclusionSuccess); err != nil {
		t.Fatal(err)
	}
	h.BaseChecks(events.ConclusionFailure, "build")
	h.FailedChecks(repo, 12, "title")
	state, err := h.PullFacts(ctx, repo, 12)
	want := events.PullState{State: events.StateOpen, Head: "a1", Mergeable: "MERGEABLE", Checks: "success", BaseChecks: "failure", BaseRef: "main",
		FailedChecks: []string{"title"}, BaseFailedChecks: []string{"build"}}
	if err != nil || !reflect.DeepEqual(state, want) {
		t.Errorf("PullFacts = %+v, %v; want %+v", state, err, want)
	}
	if _, err := h.Merge(ctx, repo, 12, "b2", "squash"); err == nil {
		t.Error("another head was merged")
	}
	if err := h.Conflict(repo, 12, true); err != nil {
		t.Fatal(err)
	}
	if _, err := h.Merge(ctx, repo, 12, "a1", "squash"); err == nil {
		t.Error("a conflicting pull request was merged")
	}
	if err := h.Conflict(repo, 12, false); err != nil {
		t.Fatal(err)
	}
	if commit, err := h.Merge(ctx, repo, 12, "a1", "squash"); err != nil || commit == "" {
		t.Fatalf("Merge = %q, %v", commit, err)
	}
	if _, err := h.Merge(ctx, repo, 12, "a1", "squash"); err == nil {
		t.Error("a merged pull request was merged again")
	}
	if state, _ := h.PullFacts(ctx, repo, 12); state.State != events.StateMerged {
		t.Errorf("state %s after the merge", state.State)
	}
	if got := log.keys[len(log.keys)-1]; got != `pull_request.merged GravionLabs/sandbox#12/merged {"pull":12,"head":"a1","head_ref":"agent/7-delivery","base_ref":"main"}` {
		t.Errorf("last event %s", got)
	}
	if n := len(h.Merges()); n != 4 || h.Reads() != 2 {
		t.Errorf("%d merge calls and %d reads", n, h.Reads())
	}
}
