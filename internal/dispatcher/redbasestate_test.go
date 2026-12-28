package dispatcher

import (
	"context"
	"encoding/json"
	"reflect"
	"testing"

	"github.com/GravionLabs/partition/internal/events"
	"github.com/GravionLabs/partition/internal/flow"
	"github.com/GravionLabs/partition/internal/store"
)

func TestTheStateNamesARedBaseAndTheItemThatWaitsForIt(t *testing.T) {
	t.Parallel()
	e := newReactOn(t, newEnv(t, readOptions()), repairOff())
	for _, user := range []string{"admin", "guest"} {
		if err := e.store.CreateUser(e.ctx, user); err != nil {
			t.Fatal(err)
		}
	}
	all, owner, guest := e.readToken("admin", true), e.readToken("owner", false), e.readToken("guest", false)
	e.host.BaseChecks(events.ConclusionFailure)
	e.approve(e.toReview(), headA)
	e.checks(events.ConclusionFailure)
	e.none()
	red := e.base(events.BaseRed, headA, 0)
	// An item in the same step that waits for something else.
	err := e.store.InTx(e.ctx, func(ctx context.Context, tx store.Tx) error {
		return e.store.PutItem(ctx, tx, store.Item{
			Ref: ref(8), Owner: "owner", FlowName: "default", FlowVersion: latestDefault, Step: flow.StepMerge,
			State: json.RawMessage(`{"pull":13}`),
		})
	})
	if err != nil {
		t.Fatal(err)
	}

	waits := func(token string) map[int]bool {
		out := map[int]bool{}
		for _, i := range e.state(token).Items {
			out[i.Number] = i.WaitsForRedBase
		}
		return out
	}
	for _, token := range []string{all, owner} {
		got := e.state(token).RedBases
		if len(got) != 1 || got[0].Repo != repo || got[0].Branch != "main" || got[0].Commit != headA ||
			got[0].URL != "https://example.test/run/1" || got[0].Since.IsZero() {
			t.Errorf("red bases %+v", got)
		}
		if w := waits(token); !reflect.DeepEqual(w, map[int]bool{7: true, 8: false}) {
			t.Errorf("waits %v", w)
		}
	}
	if got := e.state(guest).RedBases; len(got) != 0 {
		t.Errorf("guest sees %+v", got)
	}

	// The item still holds its deadline; the green base ends what the state says.
	green := e.base(events.BaseGreen, headB, red)
	if got := e.state(all).RedBases; len(got) != 0 {
		t.Errorf("after base.green %+v", got)
	}
	if w := waits(all); w[7] {
		t.Errorf("waits after base.green: %v", w)
	}

	// The newest event counts, a check without a link gives none, and a reader
	// sees those of the repositories of its user only.
	e.base(events.BaseRed, headB, green)
	e.append(events.SourceGitHub, events.BaseKey(otherRepo, events.BaseRed, headA, 0), events.BaseRed, "", 0,
		`{"repo":"`+otherRepo+`","branch":"trunk","commit":"`+headA+`","failed_checks":[{"name":"ci"}],"merges":[]}`)
	if got := e.state(all).RedBases; len(got) != 2 {
		t.Errorf("all see %+v", got)
	}
	got := e.state(guest).RedBases
	if len(got) != 1 || got[0].Repo != otherRepo || got[0].Branch != "trunk" || got[0].URL != "" {
		t.Errorf("guest sees %+v", got)
	}
}
