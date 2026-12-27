package store

import (
	"context"
	"encoding/json"
	"errors"
	"reflect"
	"testing"
	"time"

	"github.com/GravionLabs/partition/internal/protocol"
	"github.com/jackc/pgx/v5"
)

var (
	ofShop  = SettingScope{Repo: "o/shop"}
	ofAlice = SettingScope{User: "alice"}
)

// scopeLimit sets the limit for the cost of a day of a repository or a user.
func (e *env) scopeLimit(scope SettingScope, usd float64) {
	e.t.Helper()
	value, err := CostLimitValue(usd, "")
	if err != nil {
		e.t.Fatal(err)
	}
	if err := e.store.CreateUser(e.ctx, "admin"); err != nil && !errors.Is(err, ErrExists) {
		e.t.Fatal(err)
	}
	if _, err := e.store.SetSetting(e.ctx, scope, SettingCostLimit, value, "admin", nil); err != nil {
		e.t.Fatal(err)
	}
}

func (e *env) days() CostDays {
	e.t.Helper()
	days, err := e.store.CostDays(e.ctx)
	if err != nil {
		e.t.Fatal(err)
	}
	return days
}

// claimedItem claims a job of the worker and returns its item, empty without one.
func (e *env) claimedItem(worker int64) string {
	e.t.Helper()
	job, err := e.store.ClaimJob(e.ctx, worker, Capabilities{FreeSlots: 1})
	if err != nil {
		e.t.Fatal(err)
	}
	if job == nil {
		return ""
	}
	return job.Item.String()
}

// scopes are the reason and the scope of the cost limit of each waiting job.
func (e *env) scopes() map[string]string {
	e.t.Helper()
	state, err := e.store.ReadState(e.ctx, Reader{All: true}, nil, InWork{})
	if err != nil {
		e.t.Fatal(err)
	}
	out := map[string]string{}
	for _, j := range state.WaitingJobs {
		out[j.Item.String()] = j.Reason + " " + j.CostScope
	}
	return out
}

func TestNoJobOfARepositoryAtItsLimitIsGivenOutAndOthersAre(t *testing.T) {
	e := newEnv(t)
	id := e.worker("alice", "mac", []string{"o/shop", "o/other"}, claude(1)).WorkerID
	// The limit names the repository in another spelling than its items.
	e.scopeLimit(SettingScope{Repo: "O/Shop"}, 1)
	e.enqueueFor("alice", "o/shop", 1)
	e.enqueueFor("alice", "o/shop", 2)
	e.session(id, usd(1))
	e.enqueueFor("alice", "o/other", 3)

	want := map[string]string{"o/shop#2": "daily_cost_limit repository", "o/other#3": "queued "}
	if got := e.scopes(); !reflect.DeepEqual(got, want) {
		t.Errorf("waiting %v", got)
	}
	if got := e.claimedItem(id); got != "o/other#3" {
		t.Errorf("claimed %q", got)
	}
	// The next day goes on.
	e.clock.Advance(24 * time.Hour)
	if got := e.claimedItem(id); got != "" {
		t.Errorf("claimed %q while the slot is taken", got)
	}
	next := e.worker("alice", "pc", []string{"o/shop"}, claude(1)).WorkerID
	if got := e.claimedItem(next); got != "o/shop#2" {
		t.Errorf("the next day claimed %q", got)
	}
}

func TestAUserAtTheirLimitGetsNoJobAndAnotherUserDoes(t *testing.T) {
	e := newEnv(t)
	alice := e.worker("alice", "mac", []string{"o/shop"}, claude(1)).WorkerID
	bob := e.worker("bob", "pc", []string{"o/shop"}, claude(1)).WorkerID
	e.scopeLimit(ofAlice, 1)
	e.enqueueFor("alice", "o/shop", 1)
	e.enqueueFor("alice", "o/shop", 2)
	e.session(alice, usd(1))
	e.enqueueFor("bob", "o/shop", 3)

	want := map[string]string{"o/shop#2": "daily_cost_limit user", "o/shop#3": "queued "}
	if got := e.scopes(); !reflect.DeepEqual(got, want) {
		t.Errorf("waiting %v", got)
	}
	if got := e.claimedItem(alice); got != "" {
		t.Errorf("alice claimed %q", got)
	}
	if got := e.claimedItem(bob); got != "o/shop#3" {
		t.Errorf("bob claimed %q", got)
	}
}

func TestEachLimitCountsTheSessionsOfItsScope(t *testing.T) {
	e := newEnv(t)
	alice := e.worker("alice", "mac", []string{"o/shop", "o/other"}, claude(1)).WorkerID
	mac2 := e.worker("alice", "laptop", []string{"o/other"}, claude(1)).WorkerID
	bob := e.worker("bob", "pc", []string{"o/shop"}, claude(1)).WorkerID
	e.limited(100, nil)
	e.scopeLimit(ofShop, 50)
	e.scopeLimit(ofAlice, 40)
	e.scopeLimit(SettingScope{Repo: "o/idle"}, 5)

	e.enqueueFor("alice", "o/shop", 1)
	e.session(alice, usd(1))
	e.enqueueFor("bob", "o/shop", 2)
	e.session(bob, usd(2))
	e.enqueueFor("alice", "o/other", 3)
	e.session(mac2, usd(4))
	e.enqueueFor("alice", "o/shop", 4)
	e.session(alice, nil)
	// A task counts too.
	start := newTask("c1")
	start.Repo, start.Needs = "o/shop", nil
	task, _ := e.startTask(start)
	if err := e.store.InTx(e.ctx, func(ctx context.Context, tx Tx) error {
		_, err := e.store.EnqueueJob(ctx, tx, JobSpec{User: "alice", Item: task, Session: protocol.Session{
			Role: "writer", Prompt: "Write it.", Ref: "main", Base: "main",
			Tier: "standard", Harness: "claude", ResultSchema: protocol.ResultPullRequest,
		}})
		return err
	}); err != nil {
		t.Fatal(err)
	}
	e.session(alice, usd(8))

	days := e.days()
	for name, want := range map[string]struct {
		day     *CostDay
		spent   float64
		unknown int
	}{
		"instance": {days.Instance, 15, 1},
		"o/shop":   {days.Repos["o/shop"], 11, 1},
		"alice":    {days.Users["alice"], 13, 1},
		"o/idle":   {days.Repos["o/idle"], 0, 0},
	} {
		if want.day == nil || want.day.SpentUSD != want.spent || want.day.UnknownCount != want.unknown || len(want.day.Unknown) != want.unknown {
			t.Errorf("%s: %+v, want %v USD and %d unknown", name, want.day, want.spent, want.unknown)
		}
	}
	if u := days.Users["alice"]; u != nil && len(u.Unknown) == 1 && u.Unknown[0].Name() != "o/shop#4" {
		t.Errorf("unknown %+v", u.Unknown)
	}
}

func TestARefusedResultCountsForItsRepositoryAndUser(t *testing.T) {
	e := newEnv(t)
	id := e.worker("alice", "mac", []string{"o/shop"}, claude(1)).WorkerID
	e.scopeLimit(ofShop, 1)
	e.scopeLimit(ofAlice, 1)
	e.enqueueFor("alice", "o/shop", 1)
	job, err := e.store.ClaimJob(e.ctx, id, Capabilities{FreeSlots: 1})
	if err != nil || job == nil {
		t.Fatalf("claim %+v, %v", job, err)
	}
	e.clock.Advance(time.Hour)
	if _, err := e.store.ExpireLeases(e.ctx, e.clock.Now()); err != nil {
		t.Fatal(err)
	}
	err = e.store.Complete(e.ctx, id, job.LeaseRef, Completion{
		Outcome: protocol.OutcomeSucceeded, Result: json.RawMessage(`{}`), Usage: &protocol.Usage{CostUSD: usd(3)},
	})
	if !errors.Is(err, ErrLeaseLost) {
		t.Fatalf("complete: %v", err)
	}
	days := e.days()
	if days.Repos["o/shop"].SpentUSD != 3 || days.Users["alice"].SpentUSD != 3 {
		t.Errorf("repository %+v, user %+v", days.Repos["o/shop"], days.Users["alice"])
	}
}

func TestTheFirstLimitReachedIsTheScopeOfAWaitingJob(t *testing.T) {
	e := newEnv(t)
	id := e.worker("alice", "mac", []string{"o/shop"}, claude(1)).WorkerID
	e.enqueueFor("alice", "o/shop", 1)
	e.session(id, usd(2))
	e.enqueueFor("alice", "o/shop", 2)

	record := func() {
		t.Helper()
		e.clock.Advance(WaitsEvery)
		if err := e.store.RecordWaits(e.ctx, InWork{}, e.clock.Now()); err != nil {
			t.Fatal(err)
		}
	}
	for _, step := range []struct {
		change func()
		want   string
	}{
		{func() { e.scopeLimit(ofShop, 1) }, "repository"},
		{func() { e.scopeLimit(ofAlice, 1) }, "user"},
		{func() { e.limited(1, nil) }, "instance"},
	} {
		step.change()
		record()
		if got := e.scopes()["o/shop#2"]; got != protocol.WaitCostLimit+" "+step.want {
			t.Errorf("waiting %q, want %s", got, step.want)
		}
		if got := e.claimedItem(id); got != "" {
			t.Errorf("%s: claimed %q", step.want, got)
		}
	}
	// The record is made again when only the scope changes, and once.
	record()
	recorded := e.texts(`SELECT payload->>'reason' || ' ' || (payload->>'cost_scope') AS t FROM events
		WHERE type = 'job.waiting' ORDER BY position`)
	want := []string{"daily_cost_limit repository", "daily_cost_limit user", "daily_cost_limit instance"}
	if !reflect.DeepEqual(recorded, want) {
		t.Errorf("records %q", recorded)
	}
}

func TestASessionThatRunsGoesOnAtTheLimitsOfItsRepositoryAndUser(t *testing.T) {
	e := newEnv(t)
	mac := e.worker("alice", "mac", []string{"o/shop"}, claude(1)).WorkerID
	pc := e.worker("alice", "pc", []string{"o/shop"}, claude(1)).WorkerID
	e.enqueueFor("alice", "o/shop", 1)
	e.enqueueFor("alice", "o/shop", 2)
	running, err := e.store.ClaimJob(e.ctx, mac, Capabilities{FreeSlots: 1})
	if err != nil || running == nil {
		t.Fatalf("claim %+v, %v", running, err)
	}
	e.scopeLimit(ofShop, 1)
	e.scopeLimit(ofAlice, 1)
	e.session(pc, usd(2))

	if _, err := e.store.Heartbeat(e.ctx, mac, running.LeaseRef); err != nil {
		t.Errorf("heartbeat: %v", err)
	}
	if err := e.store.Complete(e.ctx, mac, running.LeaseRef, Completion{
		Outcome: protocol.OutcomeSucceeded, Result: json.RawMessage(`{}`),
	}); err != nil {
		t.Errorf("result: %v", err)
	}
}

func TestRemovingTheLimitOfTheInstanceDoesNotMoveTheDay(t *testing.T) {
	berlin, err := time.LoadLocation("Europe/Berlin")
	if err != nil {
		t.Fatal(err)
	}
	zone := func(e *env) string {
		t.Helper()
		return e.days().Repos["o/shop"].Start.Location().String()
	}
	for name, remove := range map[string]func(e *env){
		"null": func(e *env) { e.setLimit(json.RawMessage("null")) },
		"removal": func(e *env) {
			if err := e.store.RemoveSetting(e.ctx, SettingScope{}, SettingCostLimit, "admin", nil); err != nil {
				e.t.Fatal(err)
			}
		},
		// A limit from before the setting of the zone.
		"a limit without a zone setting": func(e *env) {
			if _, err := e.pool.Exec(e.ctx, `DELETE FROM settings WHERE name = $1`, SettingCostTimeZone); err != nil {
				e.t.Fatal(err)
			}
			if got := zone(e); got != "Europe/Berlin" {
				e.t.Errorf("before the removal %q", got)
			}
			e.setLimit(json.RawMessage("null"))
		},
	} {
		t.Run(name, func(t *testing.T) {
			e := newEnv(t)
			e.scopeLimit(ofShop, 1)
			if got := zone(e); got != "UTC" {
				t.Errorf("without a limit of the instance %q", got)
			}
			e.limited(10, berlin)
			if got := zone(e); got != "Europe/Berlin" {
				t.Errorf("with it %q", got)
			}
			remove(e)
			if got := zone(e); got != "Europe/Berlin" {
				t.Errorf("after the removal %q", got)
			}
			// A new limit of the instance names the zone anew.
			e.limited(10, nil)
			if got := zone(e); got != "UTC" {
				t.Errorf("with a new limit %q", got)
			}
		})
	}
}

func TestOnlyTheCostLimitIsOfAUserWithoutAWorker(t *testing.T) {
	e := newEnv(t)
	e.users("alice")
	if _, err := e.store.SetSetting(e.ctx, ofAlice, SettingSchedule, json.RawMessage(`null`), "alice", nil); err == nil {
		t.Error("the store took a schedule of a user")
	}
	if _, err := e.store.SetSetting(e.ctx, SettingScope{Repo: "o/shop", User: "alice"}, SettingCostLimit, json.RawMessage(`null`), "alice", nil); err == nil {
		t.Error("the store took a limit of a repository and a user")
	}
	// The table refuses it too.
	err := e.store.InTx(e.ctx, func(ctx context.Context, tx pgx.Tx) error {
		_, err := tx.Exec(ctx, `INSERT INTO settings (user_name, name, value) VALUES ('alice', 'schedule', 'null')`)
		return err
	})
	if err == nil {
		t.Error("the table took a schedule of a user")
	}
	// The limit of a user is rebuilt from the log as every setting.
	e.scopeLimit(ofAlice, 2)
	if err := e.store.RebuildSettings(e.ctx); err != nil {
		t.Fatal(err)
	}
	if day := e.days().Users["alice"]; day == nil || day.LimitUSD != 2 {
		t.Errorf("after a rebuild %+v", day)
	}
}

func TestWithoutALimitOfARepositoryOrUserNothingChanges(t *testing.T) {
	e := newEnv(t)
	id := e.worker("alice", "mac", []string{"o/shop"}, claude(1)).WorkerID
	e.enqueueFor("alice", "o/shop", 1)
	e.enqueueFor("alice", "o/shop", 2)
	e.session(id, usd(1000))
	// A limit that was cleared is none.
	for _, scope := range []SettingScope{ofShop, ofAlice} {
		e.scopeLimit(scope, 1)
		if _, err := e.store.SetSetting(e.ctx, scope, SettingCostLimit, json.RawMessage("null"), "admin", nil); err != nil {
			t.Fatal(err)
		}
	}
	if days := e.days(); days.Instance != nil || len(days.Repos)+len(days.Users) != 0 {
		t.Errorf("days %+v", days)
	}
	if got := e.scopes(); !reflect.DeepEqual(got, map[string]string{"o/shop#2": "queued "}) {
		t.Errorf("waiting %v", got)
	}
	if got := e.claimedItem(id); got != "o/shop#2" {
		t.Errorf("claimed %q", got)
	}
}
