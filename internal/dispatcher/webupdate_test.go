package dispatcher

import (
	"context"
	"errors"
	"net/http"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/GravionLabs/partition/internal/flow"
	"github.com/GravionLabs/partition/internal/protocol"
	"github.com/GravionLabs/partition/internal/store"
	"github.com/GravionLabs/partition/internal/update"
	"github.com/GravionLabs/partition/internal/webauth"
)

// startedUpdates stands in for the store: it holds "<version> by <user> via
// <way>" of each start.
type startedUpdates []string

func (s *startedUpdates) RequestUpdate(_ context.Context, version, by string, via ...store.Via) (bool, error) {
	*s = append(*s, version+" by "+by+" via "+string(via[0]))
	return true, nil
}

func releasesOf(withdrawn ...string) *Releases {
	return NewReleases(func(_ context.Context, version string) (update.Release, error) {
		if version == "" {
			version = "9.0.0"
		}
		return update.Release{Version: version, Withdrawn: slices.Contains(withdrawn, version), Reason: "it loses leases"}, nil
	})
}

func TestWhoMayStartTheUpdateOfTheWorkers(t *testing.T) {
	t.Parallel()
	admin := []string{webauth.RoleAdmin}
	unread := NewReleases(func(context.Context, string) (update.Release, error) {
		return update.Release{}, errors.New("no network")
	})
	for name, tc := range map[string]struct {
		roles    []string
		own      string
		releases *Releases
		// code is that of the refusal, says a part of its words.
		code, says string
		unread     bool
	}{
		"an admin":                       {roles: admin, own: "1.1.0", releases: releasesOf("1.0.0")},
		"nobody":                         {own: "1.1.0", releases: releasesOf(), code: protocol.RefusedNoRight},
		"an operator":                    {roles: []string{webauth.RoleOperator}, own: "1.1.0", releases: releasesOf(), code: protocol.RefusedNoRight},
		"a build of its own":             {roles: admin, own: "dev", releases: releasesOf(), code: protocol.RefusedNoRelease, says: "without a release version"},
		"no version":                     {roles: admin, releases: releasesOf(), code: protocol.RefusedNoRelease},
		"a withdrawn release":            {roles: admin, own: "1.1.0", releases: releasesOf("1.1.0"), code: protocol.RefusedReleaseWithdrawn, says: "it loses leases"},
		"a release that cannot be read":  {roles: admin, own: "1.1.0", releases: unread, unread: true},
		"a dispatcher without a listing": {roles: admin, own: "1.1.0", unread: true},
	} {
		t.Run(name, func(t *testing.T) {
			var started startedUpdates
			changed, err := startWorkersUpdate(t.Context(), &started, tc.releases, tc.own, "alice", webauth.Account{Roles: tc.roles})
			if tc.code == "" && !tc.unread {
				if err != nil || !changed || !slices.Equal(started, []string{"1.1.0 by alice via web"}) {
					t.Errorf("%v %v %q", changed, err, started)
				}
				return
			}
			var refusal *takeRefusal
			if errors.As(err, &refusal) != (tc.code != "") || errors.Is(err, errReleaseUnread) != tc.unread {
				t.Fatalf("error %v", err)
			}
			if refusal != nil && (refusal.code != tc.code || !strings.Contains(refusal.message, tc.says)) {
				t.Errorf("refused with %+v", refusal)
			}
			if len(started) != 0 {
				t.Errorf("started %q", started)
			}
		})
	}
}

// Two people start the update at the same moment: one update is stored, with
// its person, and the workers get their turn.
func TestAStartByTheWebGivesTheWorkersTheirTurn(t *testing.T) {
	t.Parallel()
	e := newPeopleEnv(t, Options{Version: "1.1.0", Releases: releasesOf()})
	token := e.token("owner", "a")
	workers := &updateEnv{env: e.env}
	workers.registers(token, "1.0.0", nil)
	reactor, err := NewReactor(ReactorOptions{Store: e.store, Now: e.clock.Now,
		Route: fixedRoute("default", flow.DefaultPolicy("owner", "main"))}, RoutineOptions{Version: "1.1.0"})
	if err != nil {
		t.Fatal(err)
	}
	workers.reactor = reactor

	before := e.events()
	status, body := e.write(e.access("owner", "hand"), protocol.PathUpdateWorkers, `{}`)
	e.outcome("an operator", status, body, http.StatusForbidden, protocol.RefusedNoRight, before)

	admin := e.access("owner", "boss")
	answers := make([]string, 2)
	var both sync.WaitGroup
	for i := range answers {
		both.Go(func() {
			status, body := e.write(admin, protocol.PathUpdateWorkers, `{}`)
			if status != http.StatusOK {
				t.Errorf("%d %s", status, body)
			}
			if err := protocol.ValidateUpdateWorkersResponse([]byte(body)); err != nil {
				t.Error(err)
			}
			answers[i] = body
		})
	}
	both.Wait()
	slices.Sort(answers)
	if !strings.Contains(answers[0], `"wanted_version":"1.1.0","changed":false`) || !strings.Contains(answers[1], `"changed":true`) {
		t.Errorf("answers %q", answers)
	}
	if n := e.count(`SELECT count(*) FROM instance_updates`); n != 1 {
		t.Errorf("%d updates, want 1", n)
	}
	events := e.payloads(store.EventUpdateRequested)
	if len(events) != 1 || events[0]["by"] != "owner" || events[0]["via"] != "web" || events[0]["version"] != "1.1.0" {
		t.Errorf("events %v", events)
	}

	workers.react()
	wantAsked(t, "a", workers.pulls(token), "1.1.0")
	if u := workers.update(); u == nil || u.State != protocol.UpdateGoesOn || u.Turn == nil || u.Turn.Name != "a" {
		t.Errorf("update %+v", u)
	}
	if asked := e.payloads(store.EventUpdateAsked); len(asked) != 1 || asked[0]["worker"] != "a" {
		t.Errorf("turns %v", asked)
	}
}

// The reason of a refusal reaches the person.
func TestAWithdrawnDispatcherSaysWhyItStartsNoUpdate(t *testing.T) {
	t.Parallel()
	e := newPeopleEnv(t, Options{Version: "1.1.0", Releases: releasesOf("1.1.0")})
	before := e.events()
	status, body := e.write(e.access("owner", "boss"), protocol.PathUpdateWorkers, `{}`)
	e.outcome("withdrawn", status, body, http.StatusConflict, "", before)
	if !strings.Contains(body, `"error":"release_withdrawn"`) || !strings.Contains(body, "it loses leases") {
		t.Errorf("answer %s", body)
	}
}
