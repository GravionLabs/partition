package github

import (
	"context"
	"slices"
	"testing"

	"github.com/GravionLabs/partition/internal/store"
)

// priorityItems is the store as far as the priorities of a source need it.
type priorityItems struct {
	priorities []store.IssuePriority
	ended      []string
	saved      map[string][]string
	released   map[string]bool
	forgotten  []string
}

func newPriorityItems(priorities ...store.IssuePriority) *priorityItems {
	return &priorityItems{priorities: priorities, saved: map[string][]string{}, released: map[string]bool{}}
}

func (p *priorityItems) WatchedItems(context.Context, string) ([]int, error) { return nil, nil }

func (p *priorityItems) HandoverPulls(context.Context) ([]store.ItemPull, error) { return nil, nil }

func (p *priorityItems) ItemBase(context.Context, store.ItemRef) (string, error) { return "", nil }

func (p *priorityItems) Priorities(context.Context) ([]store.IssuePriority, error) {
	return p.priorities, nil
}

func (p *priorityItems) EndPriority(_ context.Context, ref store.ItemRef, reason string) error {
	p.ended = append(p.ended, ref.String()+" "+reason)
	return nil
}

func (p *priorityItems) SaveBlockers(_ context.Context, ref store.ItemRef, blockers []string, released *bool) error {
	p.saved[ref.String()] = blockers
	if released != nil {
		p.released[ref.String()] = *released
	}
	return nil
}

func (p *priorityItems) ForgetBlockers(_ context.Context, ref store.ItemRef) error {
	p.forgotten = append(p.forgotten, ref.String())
	return nil
}

func (p *priorityItems) UnreleaseBlocked(_ context.Context, ref store.ItemRef) error {
	p.released[ref.String()] = false
	return nil
}

func set(number int, priority store.Priority) store.IssuePriority {
	return store.IssuePriority{Ref: store.ItemRef{Repo: repo, Number: number}, Priority: priority, Set: priority, By: "alice"}
}

func TestTheBlockersOfAHighIssueAreReadOverSeveralStepsAndACircle(t *testing.T) {
	f := newFake(t)
	f.set("/issues/1", issueJSON(1, "open", ""))
	f.set("/issues/2", issueJSON(2, "open", ""))
	f.set("/issues/3", issueJSON(3, "closed", ""))
	f.set("/issues/1/dependencies/blocked_by?per_page=100", []m{issueJSON(2, "open", "")})
	f.set("/issues/2/dependencies/blocked_by?per_page=100", []m{issueJSON(1, "open", "")})
	s, _ := newSource(t, f)
	items := newPriorityItems(set(1, store.PriorityHigh), set(3, store.PriorityLow))
	s.UseItems(items)

	if err := s.reconcilePriorities(context.Background()); err != nil {
		t.Fatal(err)
	}
	if got := items.saved[repo+"#1"]; !slices.Equal(got, []string{repo + "#2"}) {
		t.Errorf("blockers of 1: %v", got)
	}
	if got := items.saved[repo+"#2"]; !slices.Equal(got, []string{repo + "#1"}) {
		t.Errorf("blockers of 2: %v", got)
	}
	if !slices.Equal(items.ended, []string{repo + "#3 closed"}) {
		t.Errorf("ended %v", items.ended)
	}
	if len(items.released) != 0 {
		t.Errorf("the walk set a release: %v", items.released)
	}
}

func TestTheReadKeepsTheBlockersOfAWaitingIssue(t *testing.T) {
	f := newFake(t)
	f.blockedIssue7(body7)
	s, _ := newSource(t, f)
	items := newPriorityItems()
	s.UseItems(items)
	reconcile(t, s)

	if got := items.saved[repo+"#7"]; !slices.Equal(got, []string{repo + "#3", "acme/lib#2"}) || !items.released[repo+"#7"] {
		t.Errorf("blockers %v, released %v", got, items.released)
	}
	// The blockers close: nothing is left to keep.
	f.set(blockedByURI, []m{})
	reconcile(t, s)
	if !slices.Contains(items.forgotten, repo+"#7") || items.released[repo+"#7"] {
		t.Errorf("forgotten %v, released %v", items.forgotten, items.released)
	}
}

func TestAClosedIssueLosesItsPriority(t *testing.T) {
	f := newFake(t)
	f.blockedIssue7(body7)
	f.set("/issues/7", issueJSON(7, "closed", body7, "ready"))
	s, _ := newSource(t, f)
	items := newPriorityItems()
	s.UseItems(items)
	if err := s.ObserveItem(context.Background(), ViaWebhook, repo, 7); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(items.ended, []string{repo + "#7 closed"}) {
		t.Errorf("ended %v", items.ended)
	}
}
