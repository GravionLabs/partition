package dispatcher

import (
	"slices"
	"testing"

	"github.com/GravionLabs/partition/internal/flow"
	"github.com/GravionLabs/partition/internal/store"
)

// latestDefault is the version a new item of the default flow starts on.
var latestDefault = flow.Default{}.Version()

// versionRoute gives the items labelled "trial" version v of the default flow
// and the others version other.
func versionRoute(v, other int) func(string, []string) (string, int, flow.Policy, error) {
	return func(_ string, labels []string) (string, int, flow.Policy, error) {
		p := flow.DefaultPolicy("owner", "main")
		if slices.Contains(labels, "trial") {
			return "default", v, p, nil
		}
		return "default", other, p, nil
	}
}

// New items start on the version of their route, without one on the latest,
// and open items stay on theirs.
func TestAnItemStartsOnTheVersionOfItsRoute(t *testing.T) {
	t.Parallel()
	latest, _ := flow.Builtin().Latest("default")
	e := newReactEnv(t, ReactorOptions{Route: versionRoute(20, 0)})
	accept := func(n int, labels ...string) {
		t.Helper()
		if err := e.tracker.AcceptLabeled(e.ctx, ref(n), labels); err != nil {
			t.Fatal(err)
		}
		e.react()
	}
	version := func(n, want int) {
		t.Helper()
		if item := e.itemState(n); item.FlowName != "default" || item.FlowVersion != want {
			t.Errorf("item %d on %s v%d, want v%d", n, item.FlowName, item.FlowVersion, want)
		}
	}
	accept(7, "trial")
	accept(8)
	version(7, 20)
	version(8, latest.Version())

	r, err := NewReactor(ReactorOptions{
		Store: e.store, Route: versionRoute(0, 20), Tracker: e.tracker, CodeHost: e.host, Now: e.clock.Now,
	}, RoutineOptions{})
	if err != nil {
		t.Fatal(err)
	}
	e.reactor = r
	implement := e.take()
	e.finish(implement, `{"number":12,"head_commit":"`+headA+`"}`)
	accept(9, "trial")
	accept(10)
	version(7, 20)
	version(8, latest.Version())
	version(9, latest.Version())
	version(10, 20)
}

// The events before item.accepted are routed without the labels; the label
// route of the acceptance still decides the version, also one without.
func TestTheLabelsOfTheAcceptanceDecideTheVersion(t *testing.T) {
	t.Parallel()
	latest, _ := flow.Builtin().Latest("default")
	e := newReactEnv(t, ReactorOptions{Route: versionRoute(0, 20)})
	if _, _, err := e.store.AppendEvent(e.ctx, store.NewEvent{
		Source: "test", Key: "tick", Type: "tick", Item: new(ref(7)),
	}); err != nil {
		t.Fatal(err)
	}
	if err := e.tracker.AcceptLabeled(e.ctx, ref(7), []string{"trial"}); err != nil {
		t.Fatal(err)
	}
	e.react()
	if item := e.itemState(7); item.FlowVersion != latest.Version() {
		t.Errorf("item on v%d, want v%d", item.FlowVersion, latest.Version())
	}
}
