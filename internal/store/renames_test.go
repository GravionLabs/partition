package store

import (
	"context"
	"encoding/json"
	"errors"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/GravionLabs/partition/internal/protocol"
)

func (e *env) rename(old, name, by string) {
	e.t.Helper()
	if err := e.store.RenameUser(e.ctx, old, name, by); err != nil {
		e.t.Fatal(err)
	}
}

func (e *env) renameEvents() []string {
	e.t.Helper()
	return e.texts(`SELECT (payload - 'user_id')::text AS t FROM events WHERE type = 'user.renamed' ORDER BY position`)
}

// ownSettings are the settings of a worker of their own.
func (e *env) ownSettings(user, worker string) WorkerSettings {
	e.t.Helper()
	got, err := e.store.WorkerSettings(e.ctx, user, worker)
	if err != nil {
		e.t.Fatal(err)
	}
	return got
}

func TestWhatBelongsToAUserStaysTheirsAfterARename(t *testing.T) {
	e := newEnv(t)
	e.users("boss", "alice")
	if err := e.store.GrantRepo(e.ctx, "alice", "acme/shop"); err != nil {
		t.Fatal(err)
	}
	token, err := e.store.CreateToken(e.ctx, "alice", "box")
	if err != nil {
		t.Fatal(err)
	}
	read, err := e.store.CreateReadToken(e.ctx, "alice", false)
	if err != nil {
		t.Fatal(err)
	}
	if err := e.store.LinkAccount(e.ctx, "alice", "s1"); err != nil {
		t.Fatal(err)
	}
	e.mustChange(true)(e.store.LinkGitHubLogin(e.ctx, "alice", "octocat", "boss"))

	e.rename("alice", "alicia", "boss")

	id, err := e.store.Authenticate(e.ctx, token)
	if err != nil || id.User != "alicia" || id.Worker != "box" {
		t.Errorf("worker token: %+v, %v", id, err)
	}
	if r, err := e.store.AuthenticateReader(e.ctx, read); err != nil || r.User != "alicia" {
		t.Errorf("read token: %+v, %v", r, err)
	}
	if r, err := e.store.AccountReader(e.ctx, "s1", false); err != nil || r.User != "alicia" {
		t.Errorf("account: %+v, %v", r, err)
	}
	if got := e.logins(); !slices.Equal(got, []string{"octocat alicia"}) {
		t.Errorf("logins %q", got)
	}
	if repos, err := e.store.GrantedRepos(e.ctx, "alicia"); err != nil || !slices.Equal(repos, []string{"acme/shop"}) {
		t.Errorf("grants %q, %v", repos, err)
	}
	if exists, err := e.store.UserExists(e.ctx, "alice"); err != nil || exists {
		t.Errorf("the old name exists: %v, %v", exists, err)
	}
	if got, want := e.renameEvents(), []string{`{"by": "boss", "new": "alicia", "old": "alice"}`}; !slices.Equal(got, want) {
		t.Errorf("events %q, want %q", got, want)
	}
}

func TestARefusedRenameChangesNothing(t *testing.T) {
	e := newEnv(t)
	e.users("alice", "bob")
	for name, c := range map[string]struct {
		old, new, by string
		want         error
	}{
		"a taken name":    {"alice", "bob", "bob", ErrExists},
		"its own name":    {"alice", "alice", "bob", ErrExists},
		"an unknown user": {"nobody", "somebody", "bob", ErrNotFound},
		"an unknown by":   {"alice", "alicia", "nobody", ErrNotFound},
	} {
		if err := e.store.RenameUser(e.ctx, c.old, c.new, c.by); !errors.Is(err, c.want) {
			t.Errorf("%s: %v, want %v", name, err, c.want)
		}
	}
	for name, c := range map[string][3]string{"no new name": {"alice", "", "bob"}, "no by": {"alice", "alicia", ""}} {
		if err := e.store.RenameUser(e.ctx, c[0], c[1], c[2]); err == nil {
			t.Errorf("%s: no error", name)
		}
	}
	if got := e.texts(`SELECT name AS t FROM users ORDER BY name`); !slices.Equal(got, []string{"alice", "bob"}) {
		t.Errorf("users %q", got)
	}
	if got := e.renameEvents(); len(got) != 0 {
		t.Errorf("events %q", got)
	}
}

func TestTheSettingsFollowARenameAlsoWhenTheyAreRebuilt(t *testing.T) {
	e := newEnv(t)
	e.users("boss", "alice")
	box := SettingScope{User: "alice", Worker: "box"}
	shop := SettingScope{Repo: "acme/shop"}
	e.set(box, protocol.SettingWorker, `{"slots": 1}`, "alice")
	e.set(box, protocol.SettingWorker, `{"slots": 2}`, "alice")
	e.set(shop, "repository", `{"user": "alice", "base": "main"}`, "alice")
	before := e.ownSettings("alice", "box")
	past := e.settingEvents()

	e.rename("alice", "bridge", "boss")
	e.rename("bridge", "alicia", "boss")

	renamed := e.ownSettings("alicia", "box")
	if string(renamed.Own) != `{"slots": 2}` || renamed.Revision != before.Revision {
		t.Errorf("settings of the worker %s at %d, want those of before at %d", renamed.Own, renamed.Revision, before.Revision)
	}
	settings := e.settings()
	if len(settings) != 2 || settings[0].Scope.User != "alicia" || string(settings[1].Value) != `{"base": "main", "user": "alicia"}` {
		t.Errorf("settings %+v", settings)
	}
	changed, err := e.store.ChangedSettings(e.ctx)
	if err != nil || len(changed) != 2 || changed[0].By != "alicia" || changed[0].Revision != before.Revision {
		t.Errorf("changed settings %+v, %v", changed, err)
	}
	if err := e.store.RebuildSettings(e.ctx); err != nil {
		t.Fatal(err)
	}
	if got := e.settings(); !reflect.DeepEqual(got, settings) {
		t.Errorf("rebuilt %+v, want %+v", got, settings)
	}
	if got := e.settingEvents(); !reflect.DeepEqual(got, past) {
		t.Errorf("the past changed: %v, want %v", got, past)
	}

	// A change after the rename goes on with the same setting.
	e.set(SettingScope{User: "alicia", Worker: "box"}, protocol.SettingWorker, `{"slots": 3}`, "alicia")
	if err := e.store.RebuildSettings(e.ctx); err != nil {
		t.Fatal(err)
	}
	if got := e.settings(); len(got) != 2 || string(got[0].Value) != `{"slots": 3}` {
		t.Errorf("rebuilt after a change: %+v", got)
	}
}

func TestAFreedNameDoesNotInheritTheHistoryOfItsFormerOwner(t *testing.T) {
	e := newEnv(t)
	e.users("boss", "alice")
	box := SettingScope{User: "alice", Worker: "box"}
	e.set(box, protocol.SettingWorker, `{"slots": 1}`, "alice")
	if err := e.store.GrantRepo(e.ctx, "alice", "acme/shop"); err != nil {
		t.Fatal(err)
	}
	e.mustChange(true)(e.store.RevokeGrant(e.ctx, "alice", "acme/shop", "boss"))
	e.rename("alice", "alicia", "boss")
	e.users("alice")

	if got := e.ownSettings("alice", "box"); got.Own != nil || got.Revision != 0 {
		t.Errorf("the new alice has settings: %+v", got)
	}
	if _, err := e.store.RevokeGrant(e.ctx, "alice", "acme/shop", "boss"); !errors.Is(err, ErrNotFound) {
		t.Errorf("a grant the new alice never had: %v", err)
	}
	e.mustChange(false)(e.store.RevokeGrant(e.ctx, "alicia", "acme/shop", "boss"))

	e.set(box, protocol.SettingWorker, `{"slots": 9}`, "alice")
	for _, step := range []string{"written", "rebuilt"} {
		if a, b := e.ownSettings("alice", "box"), e.ownSettings("alicia", "box"); string(a.Own) != `{"slots": 9}` || string(b.Own) != `{"slots": 1}` {
			t.Errorf("%s: alice has %s, alicia %s", step, a.Own, b.Own)
		}
		if err := e.store.RebuildSettings(e.ctx); err != nil {
			t.Fatal(err)
		}
	}

	// Each reads the changes of their own settings only.
	for user, want := range map[string]string{"alice": `{"slots": 9}`, "alicia": `{"slots": 1}`} {
		events, _, err := e.store.ReadStream(e.ctx, Reader{User: user}, nil, 0, 100)
		if err != nil || len(events) != 1 || !strings.Contains(string(events[0].Payload), want) {
			t.Errorf("%s reads %+v, %v; want the one with %s", user, events, err, want)
		}
	}
}

func TestWhoMadeAChangeIsNamedByTheNameOfNow(t *testing.T) {
	e := newEnv(t)
	alice := e.worker("alice", "box", []string{"acme/shop"}, claude(3))
	issue := ItemRef{Repo: "acme/shop", Number: 1}
	if _, err := e.store.SetPriority(e.ctx, issue, PriorityHigh, "alice", ViaWeb); err != nil {
		t.Fatal(err)
	}
	if _, err := e.store.LimitSlots(e.ctx, "alice", "box", 1, time.Time{}, "alice"); err != nil {
		t.Fatal(err)
	}
	if _, _, err := e.store.Pause(e.ctx, "acme/shop", "a reason", "alice"); err != nil {
		t.Fatal(err)
	}
	e.set(SettingScope{}, "x", `1`, "alice")
	e.rename("alice", "alicia", "alice")
	e.users("alice")

	if got := e.renameEvents(); !slices.Equal(got, []string{`{"by": "alicia", "new": "alicia", "old": "alice"}`}) {
		t.Errorf("a rename of oneself: %q", got)
	}
	priorities, err := explicitPrioritiesTx(e.ctx, e.pool)
	if err != nil || priorities[keyOf(issue)].By != "alicia" {
		t.Errorf("priorities %+v, %v", priorities, err)
	}
	if w, err := e.store.WorkerSlots(e.ctx, "alicia", "box"); err != nil || w.Limit == nil || w.Limit.By != "alicia" {
		t.Errorf("slots of %d: %+v, %v", alice.WorkerID, w, err)
	}
	if history, err := e.store.InstanceSettingHistory(e.ctx, "x"); err != nil || len(history) != 1 || history[0].By != "alicia" {
		t.Errorf("history %+v, %v", history, err)
	}
	user, why, err := e.store.Releaser(e.ctx, "acme/shop", "alice", ReleasedByUser, 0)
	if err != nil || user != "alicia" || why != "" {
		t.Errorf("a release by the former alice: %q, %q, %v", user, why, err)
	}
	if pauses, err := e.store.Pauses(e.ctx); err != nil || len(pauses) != 1 || pauses[0].By != "alicia" || pauses[0].Reason != "a reason" {
		t.Errorf("pauses %+v, %v", pauses, err)
	}
	end := int64(e.count(`SELECT max(position) FROM events`))
	if _, why, err := e.store.Releaser(e.ctx, "acme/shop", "alice", ReleasedByUser, end); err != nil || why != WhyNoGrant {
		t.Errorf("a release by the new alice: %q, %v", why, err)
	}
}

func TestTheWorkOfAUserGoesOnAfterARename(t *testing.T) {
	e := newEnv(t)
	alice := e.worker("alice", "box", []string{"acme/shop"}, claude(3))
	e.enqueueFor("alice", "acme/shop", 1)
	running, err := e.store.ClaimJob(e.ctx, alice.WorkerID, free(3))
	if err != nil || running == nil {
		t.Fatalf("claim: %+v, %v", running, err)
	}
	event := []SessionEvent{{ID: "1", Event: json.RawMessage(`{"type": "progress"}`)}}
	if _, err := e.store.AppendSessionEvents(e.ctx, alice.WorkerID, running.LeaseRef, event); err != nil {
		t.Fatal(err)
	}
	put := func(number int, owner string) error {
		return e.store.InTx(e.ctx, func(ctx context.Context, tx Tx) error {
			return e.store.PutItem(ctx, tx, Item{
				Ref: ItemRef{Repo: "acme/shop", Number: number, Kind: KindIssue}, Owner: owner, FlowName: "default", FlowVersion: 1, Step: "implement",
				State: json.RawMessage(`{"job": {"user": "alice", "role": "x"}}`), Policy: json.RawMessage(`{"user": "alice"}`),
			})
		})
	}
	if err := put(2, "alice"); err != nil {
		t.Fatal(err)
	}
	e.enqueueFor("alice", "acme/shop", 2)

	e.rename("alice", "alicia", "alice")

	if job, err := e.store.ClaimJob(e.ctx, alice.WorkerID, free(2)); err != nil || job == nil || job.Item.Number != 2 || job.User != "alicia" {
		t.Errorf("the job that waited: %+v, %v", job, err)
	}
	item, err := e.store.GetItem(e.ctx, ItemRef{Repo: "acme/shop", Number: 2, Kind: KindIssue})
	if err != nil || item.Owner != "alicia" || !strings.Contains(string(item.State), `"user": "alicia"`) || string(item.Policy) != `{"user": "alicia"}` {
		t.Errorf("item %+v, %v", item, err)
	}
	// A decision that read the old name before the rename.
	if err := put(3, "alice"); err != nil {
		t.Errorf("an item with the old name: %v", err)
	}
	e.enqueueFor("alice", "acme/shop", 3)
	if job, err := e.store.ClaimJob(e.ctx, alice.WorkerID, free(1)); err != nil || job == nil || job.Item.Number != 3 {
		t.Errorf("a job with the old name: %+v, %v", job, err)
	}
	// The worker sends an event again whose answer it did not get.
	if _, err := e.store.AppendSessionEvents(e.ctx, alice.WorkerID, running.LeaseRef, event); err != nil {
		t.Fatal(err)
	}
	if n := e.eventsOf("progress"); n != 1 {
		t.Errorf("%d events, want the one of before", n)
	}
	events, _, err := e.store.ReadStream(e.ctx, Reader{User: "alicia", UserID: alice.UserID}, map[string]string{"acme/shop": "alicia"}, 0, 100)
	leased := 0
	for _, ev := range events {
		if ev.Type == EventJobLeased {
			leased++
		}
	}
	if err != nil || leased != 3 {
		t.Errorf("alicia reads %d leases, %v; want 3, also that of before", leased, err)
	}
}

// A job that is being added when its user is renamed is renamed with the rest.
func TestARenameWaitsForAJobThatIsBeingAdded(t *testing.T) {
	e := newEnv(t)
	alice := e.worker("alice", "box", []string{"acme/shop"}, claude(1))
	done := make(chan error, 1)
	err := e.store.InTx(e.ctx, func(ctx context.Context, tx Tx) error {
		if _, err := e.store.EnqueueJob(ctx, tx, JobSpec{
			User: "alice", Item: ItemRef{Repo: "acme/shop", Number: 1},
			Session: protocol.Session{Role: "writer", Prompt: "Write it.", Ref: "main", Base: "main",
				Tier: "standard", Harness: "claude", ResultSchema: protocol.ResultPullRequest},
		}); err != nil {
			return err
		}
		go func() { done <- e.store.RenameUser(e.ctx, "alice", "alicia", "alice") }()
		select {
		case err := <-done:
			t.Errorf("the rename did not wait: %v", err)
			done <- err
		case <-time.After(300 * time.Millisecond):
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	if job, err := e.store.ClaimJob(e.ctx, alice.WorkerID, free(1)); err != nil || job == nil || job.User != "alicia" {
		t.Errorf("claim: %+v, %v", job, err)
	}
}

// A decision holds its item when it adds a job, and a rename the lock the job
// needs while it waits for the item. Postgres ends one of the two: the rename,
// which waits longer, and it tries again.
func TestARenameTriesAgainWhenItAndADecisionWaitForEachOther(t *testing.T) {
	e := newEnv(t)
	alice := e.worker("alice", "box", []string{"acme/shop"}, claude(1))
	item := Item{Ref: ItemRef{Repo: "acme/shop", Number: 1, Kind: KindIssue}, Owner: "alice", FlowName: "default", FlowVersion: 1,
		Step: "implement", Policy: json.RawMessage(`{"user": "alice"}`)}
	put := func(ctx context.Context, tx Tx) error { return e.store.PutItem(ctx, tx, item) }
	if err := e.store.InTx(e.ctx, put); err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	err := e.store.InTx(e.ctx, func(ctx context.Context, tx Tx) error {
		if err := put(ctx, tx); err != nil {
			return err
		}
		go func() { done <- e.store.RenameUser(e.ctx, "alice", "alicia", "alice") }()
		for e.count(`SELECT count(*) FROM pg_stat_activity WHERE datname = current_database() AND wait_event_type = 'Lock'`) == 0 {
			time.Sleep(10 * time.Millisecond)
		}
		_, err := e.store.EnqueueJob(ctx, tx, JobSpec{User: "alice", Item: item.Ref, Session: protocol.Session{
			Role: "writer", Prompt: "Write it.", Ref: "main", Base: "main", Tier: "standard", Harness: "claude", ResultSchema: protocol.ResultPullRequest,
		}})
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	if job, err := e.store.ClaimJob(e.ctx, alice.WorkerID, free(1)); err != nil || job == nil || job.User != "alicia" {
		t.Errorf("claim: %+v, %v", job, err)
	}
	if got := e.renameEvents(); len(got) != 1 {
		t.Errorf("events %q", got)
	}
}
