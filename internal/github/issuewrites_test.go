package github

import (
	"context"
	"encoding/json"
	"slices"
	"testing"

	"github.com/GravionLabs/partition/internal/events"
	"github.com/GravionLabs/partition/internal/store"
)

func TestIssueHoldsNamesOpenBlockersAndUnmetRequires(t *testing.T) {
	f := newFake(t)
	f.set("/issues/7", issueJSON(7, "open",
		"Requires: "+repo+"@M001 released\nRequires: "+repo+"@M002 released\nRequires: "+repo+"#99\n"))
	f.set("/issues/7/dependencies/blocked_by?per_page=100", []m{issueJSON(8, "closed", ""), issueJSON(9, "open", "")})
	f.set("/milestones?state=all&per_page=100", []m{{"title": "M001", "state": "closed"}, {"title": "M002", "state": "open"}})
	blockers, requires, err := issuesOf(newAppClient(t, f)).IssueHolds(context.Background(), repo, 7)
	if err != nil {
		t.Fatal(err)
	}
	equal(t, blockers, repo+"#9")
	// M001 is met; #99 is not found, which is not met.
	if want := []string{repo + "@M002", repo + "#99"}; !slices.Equal(requires, want) {
		t.Errorf("requires %q, want %q", requires, want)
	}
}

func TestIssueHoldsIsEmptyForAFreeIssue(t *testing.T) {
	f := newFake(t)
	f.ready(body7)
	blockers, requires, err := issuesOf(newAppClient(t, f)).IssueHolds(context.Background(), repo, 7)
	if err != nil || len(blockers) != 0 || len(requires) != 0 {
		t.Errorf("%q %q %v", blockers, requires, err)
	}
}

// The release of the web app is one as any other: the mark stands and the
// reader accepts it, and without the record it counts for nothing.
func TestTheMarkOfAReleaseOfTheWebStandsAndIsAccepted(t *testing.T) {
	f := newFake(t)
	f.ready(body7)
	a := &appWrites{body: body7, state: "open"}
	a.serve(f)
	c := newAppClient(t, f)
	ctx := context.Background()
	item := store.ItemRef{Repo: repo, Number: 7}
	s, log := newSource(t, f)
	released := func(hash string) (bool, error) {
		found, err := log.EventByKey(ctx, store.SourceDispatcher, events.ReleaseKey(repo, 7, hash))
		return found != nil, err
	}
	if err := issuesOf(c).AddIssueLabel(ctx, repo, 7, "partition:refine"); err != nil {
		t.Fatal(err)
	}
	equal(t, a.labels, "partition:refine")
	if err := issuesOf(c).WriteReleaseMark(ctx, item, hash7, []string{"ready"}, 4); err != nil {
		t.Fatal(err)
	}
	stands, err := issuesOf(c).MarkStands(ctx, item, hash7, released)
	if err != nil || stands {
		t.Fatalf("without a record: %t %v", stands, err)
	}
	data, err := json.Marshal(events.Release{Repo: repo, Issue: 7, BodySHA256: hash7, By: "owner", Reason: "marked as ready in the web app"})
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := log.AppendEvent(ctx, store.NewEvent{Source: store.SourceDispatcher,
		Key: events.ReleaseKey(repo, 7, hash7), Type: events.IssueReleased, Payload: data}); err != nil {
		t.Fatal(err)
	}
	if stands, err := issuesOf(c).MarkStands(ctx, item, hash7, released); err != nil || !stands {
		t.Errorf("with a record: %t %v", stands, err)
	}
	if stands, err := issuesOf(c).MarkStands(ctx, item, bodyHash("other"), released); err != nil || stands {
		t.Errorf("another text: %t %v", stands, err)
	}
	observe7(t, s)
	equal(t, gitHubEvents(log), accepted(hash7))
}
