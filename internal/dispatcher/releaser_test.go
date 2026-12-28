package dispatcher

import (
	"encoding/json"
	"errors"
	"testing"

	"github.com/GravionLabs/partition/internal/flow"
	"github.com/GravionLabs/partition/internal/protocol"
	"github.com/GravionLabs/partition/internal/store"
)

// secondWorker is a registered worker of another user with a grant.
func (e *reactEnv) secondWorker(user string) int64 {
	e.t.Helper()
	id, err := e.store.Authenticate(e.ctx, e.token(user, user+"-box", repo))
	if err != nil {
		e.t.Fatal(err)
	}
	if err := e.store.RegisterWorker(e.ctx, id.WorkerID, store.Registration{
		Harnesses: []protocol.Harness{{Harness: "claude", Accounts: []string{"personal"}}}, Slots: 3,
	}); err != nil {
		e.t.Fatal(err)
	}
	return id.WorkerID
}

func (e *reactEnv) claim(worker int64) *store.ClaimedJob {
	e.t.Helper()
	job, err := e.store.ClaimJob(e.ctx, worker, store.Capabilities{FreeSlots: 3})
	if err != nil {
		e.t.Fatal(err)
	}
	return job
}

func (e *reactEnv) acceptFor(number int, user string) {
	e.t.Helper()
	if err := e.tracker.AcceptFor(e.ctx, ref(number), user); err != nil {
		e.t.Fatal(err)
	}
	e.react()
}

func TestTheWorkerOfEachUserTakesTheItemsThatUserReleased(t *testing.T) {
	t.Parallel()
	e := newReactEnv(t, ReactorOptions{})
	bert := e.secondWorker("bert")
	e.acceptFor(7, "bert")
	e.acceptFor(8, "owner")
	for number, owner := range map[int]string{7: "bert", 8: "owner"} {
		if got := e.itemState(number).Owner; got != owner {
			t.Errorf("item %d belongs to %q, want %q", number, got, owner)
		}
	}
	first := e.claim(bert)
	if first == nil || first.Item != ref(7) || first.User != "bert" {
		t.Fatalf("bert took %+v", first)
	}
	if again := e.claim(bert); again != nil {
		t.Fatalf("bert took %+v too", again)
	}
	if job := e.take(); job.Item != ref(8) {
		t.Fatalf("owner took %+v", job)
	}
	e.none()
}

func TestAnAcceptanceWithoutAUsableUserGivesTheUserOfTheRepository(t *testing.T) {
	t.Parallel()
	for name, user := range map[string]string{
		"an event from before": "", "a user who does not exist": "nobody", "a user without a grant": "foreign", "a switched-off user": "off",
	} {
		t.Run(name, func(t *testing.T) {
			e := newReactEnv(t, ReactorOptions{})
			e.token("foreign", "box")
			e.token("off", "box", repo)
			if _, err := e.store.DisableUser(e.ctx, "off", "owner"); err != nil {
				t.Fatal(err)
			}
			e.acceptFor(7, user)
			if got := e.itemState(7).Owner; got != "owner" {
				t.Errorf("the item belongs to %q", got)
			}
			if job := e.take(); job.User != "owner" {
				t.Errorf("job of %q", job.User)
			}
		})
	}
}

func TestAChangedTextOfAnotherReleaserMovesTheItemAndStopsTheSession(t *testing.T) {
	t.Parallel()
	e := newReactEnv(t, ReactorOptions{})
	bert := e.secondWorker("bert")
	e.acceptFor(7, "owner")
	old := e.take()
	if err := e.tracker.Withdraw(e.ctx, ref(7)); err != nil {
		t.Fatal(err)
	}
	e.react()
	// The item keeps its user until it is accepted again.
	if got := e.itemState(7).Owner; got != "owner" {
		t.Errorf("the item belongs to %q before the acceptance", got)
	}
	e.acceptFor(7, "bert")
	if got := e.itemState(7).Owner; got != "bert" {
		t.Errorf("the item belongs to %q", got)
	}
	err := e.store.Complete(e.ctx, e.worker, old.LeaseRef, store.Completion{
		Outcome: protocol.OutcomeSucceeded, Result: json.RawMessage(`{"number":12,"head_commit":"` + headA + `"}`),
	})
	if !errors.Is(err, store.ErrLeaseLost) {
		t.Errorf("the late result: %v", err)
	}
	e.react()
	e.none()
	job := e.claim(bert)
	if job == nil || job.User != "bert" || job.Session.Role != flow.RoleImplement {
		t.Fatalf("bert took %+v", job)
	}
}

func TestAnInstanceWithOneUserBehavesAsBefore(t *testing.T) {
	t.Parallel()
	e := newReactEnv(t, ReactorOptions{})
	e.acceptFor(7, "owner")
	first := e.take()
	if err := e.tracker.Withdraw(e.ctx, ref(7)); err != nil {
		t.Fatal(err)
	}
	e.react()
	// Accepted again by the same user, the running session is not stopped.
	e.acceptFor(7, "")
	e.finish(first, `{"number":12,"head_commit":"`+headA+`"}`)
	if got := e.itemState(7).Owner; got != "owner" {
		t.Errorf("the item belongs to %q", got)
	}
}

// The flows that do not follow a withdrawal stop the session of the user
// before too, leased or waiting, and start it anew for the new user.
func TestAnotherReleaserMovesTheSessionOfAReportAndADraft(t *testing.T) {
	t.Parallel()
	for name, role := range map[string]string{flow.NameReport: flow.RoleResearch, "draft": flow.RoleImplement} {
		for state, leased := range map[string]bool{"leased": true, "waiting": false} {
			t.Run(name+", a "+state+" job", func(t *testing.T) {
				e := newReactEnv(t, ReactorOptions{Route: fixedRoute(name, flow.DefaultPolicy("owner", "main"))})
				bert := e.secondWorker("bert")
				e.acceptFor(7, "owner")
				var old *store.ClaimedJob
				if leased {
					old = e.take()
				}
				if err := e.tracker.Withdraw(e.ctx, ref(7)); err != nil {
					t.Fatal(err)
				}
				e.react()
				e.acceptFor(7, "bert")
				if old != nil {
					err := e.store.Complete(e.ctx, e.worker, old.LeaseRef, store.Completion{Outcome: protocol.OutcomeSucceeded})
					if !errors.Is(err, store.ErrLeaseLost) {
						t.Errorf("the late result: %v", err)
					}
					e.react()
				}
				e.none()
				job := e.claim(bert)
				if job == nil || job.User != "bert" || job.Session.Role != role {
					t.Fatalf("bert took %+v", job)
				}
				if again := e.claim(bert); again != nil {
					t.Errorf("bert took %+v too", again)
				}
				if item := e.itemState(7); item.FlowName != name || item.FlowVersion != 2 || item.SessionsUsed != 1 {
					t.Errorf("item %s v%d with %d sessions", item.FlowName, item.FlowVersion, item.SessionsUsed)
				}
			})
		}
	}
}
