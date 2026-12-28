package dispatcher

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/GravionLabs/partition/internal/config"
	"github.com/GravionLabs/partition/internal/protocol"
)

// gitHubList stands in for the read of GitHub.
type gitHubList struct {
	mu     sync.Mutex
	reads  int
	list   protocol.ReachableRepositories
	err    error
	before func(context.Context) error
}

func (g *gitHubList) read(ctx context.Context) (protocol.ReachableRepositories, error) {
	g.mu.Lock()
	g.reads++
	list, err, before := g.list, g.err, g.before
	g.mu.Unlock()
	if before != nil {
		if err := before(ctx); err != nil {
			return protocol.ReachableRepositories{}, err
		}
	}
	return list, err
}

func (g *gitHubList) count() int {
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.reads
}

func (g *gitHubList) set(err error, repos ...string) {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.err = err
	g.list = protocol.ReachableRepositories{
		Repositories: []protocol.ReachableRepository{}, Unread: []protocol.UnreadInstallation{},
		Missing: protocol.MissingRepositories{Note: "note", Selected: []protocol.SelectedInstallation{}},
	}
	for _, r := range repos {
		g.list.Repositories = append(g.list.Repositories, protocol.ReachableRepository{Repo: r, DefaultBranch: "main"})
	}
}

func reachableEnv(t *testing.T, opts Options, repos ...string) (*webEnv, *gitHubList) {
	t.Helper()
	g := &gitHubList{}
	g.set(nil, repos...)
	opts.ReachableRepositories = g.read
	return newPeopleEnv(t, opts), g
}

func (e *webEnv) reachable(token, query string) (int, string) {
	e.t.Helper()
	resp, body := e.request(http.MethodGet, protocol.PathRepositories+query, "Bearer "+token)
	return resp.StatusCode, body
}

// listed reads the list as an admin and returns "name" or "name+" when the
// store holds it.
func (e *webEnv) listed(query string) string {
	e.t.Helper()
	status, body := e.reachable(e.access("owner", "boss"), query)
	if status != http.StatusOK {
		e.t.Fatalf("%d %s", status, body)
	}
	if err := protocol.ValidateReachableRepositories([]byte(body)); err != nil {
		e.t.Errorf("%v in %s", err, body)
	}
	var list protocol.ReachableRepositories
	if err := json.Unmarshal([]byte(body), &list); err != nil {
		e.t.Fatal(err)
	}
	var out []string
	for _, r := range list.Repositories {
		if r.Stored {
			r.Repo += "+"
		}
		out = append(out, r.Repo)
	}
	return strings.Join(out, " ")
}

func TestOnlyAnAdminReadsTheReachableRepositories(t *testing.T) {
	t.Parallel()
	e, g := reachableEnv(t, Options{}, "acme/api")
	for name, tc := range map[string]struct {
		token  string
		status int
	}{
		"no role":            {e.access("owner"), 403},
		"operator":           {e.access("owner", "hand"), 403},
		"account not linked": {e.issuer.Token("a-nobody", e.clock.Now(), map[string]any{"roles": []string{"boss"}}), 403},
		"a read token":       {e.readToken("owner", true), 401},
		"nothing":            {"", 401},
	} {
		status, body := e.reachable(tc.token, "")
		if status != tc.status || strings.Contains(body, "acme") {
			t.Errorf("%s: %d %s, want %d", name, status, body, tc.status)
		}
	}
	if g.count() != 0 {
		t.Errorf("GitHub was read %d times for people who may not", g.count())
	}
	if got := e.listed(""); got != "acme/api" {
		t.Errorf("admin: %q", got)
	}
}

func TestTheWorkerListenerHasNoListOfRepositories(t *testing.T) {
	t.Parallel()
	e, g := reachableEnv(t, Options{}, "acme/api")
	req, err := http.NewRequest(http.MethodGet, e.http.URL+protocol.PathRepositories, nil)
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Authorization", "Bearer "+e.access("owner", "boss"))
	resp, err := e.http.Client().Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusNotFound || g.count() != 0 {
		t.Errorf("%d, %d reads", resp.StatusCode, g.count())
	}
}

func TestAReachableRepositorySaysWhetherTheStoreHoldsIt(t *testing.T) {
	t.Parallel()
	e, g := reachableEnv(t, Options{}, "Acme/API", "acme/other")
	if got := e.listed(""); got != "Acme/API acme/other" {
		t.Fatalf("%q", got)
	}
	// Switched off, and written in another case: held all the same. The kept
	// list of GitHub does not keep what the store held.
	_, _, err := ChangeRepository(e.ctx, e.store, "acme/api", "owner", func(r *config.Repo, _ bool) error {
		r.User, r.Base = "owner", "main"
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if got := e.listed(""); got != "Acme/API+ acme/other" || g.count() != 1 {
		t.Errorf("%q after %d reads", got, g.count())
	}
}

func TestTheListOfGitHubIsKeptAndReadAnew(t *testing.T) {
	t.Parallel()
	e, g := reachableEnv(t, Options{}, "acme/a")
	if g.count() != 0 {
		t.Fatal("GitHub was read before the list was asked for")
	}
	e.listed("")
	g.set(nil, "acme/b")
	e.clock.Advance(reachableKept - time.Second)
	if got := e.listed(""); got != "acme/a" || g.count() != 1 {
		t.Errorf("kept: %q, %d reads", got, g.count())
	}
	if got := e.listed("?refresh=true"); got != "acme/b" || g.count() != 2 {
		t.Errorf("anew: %q, %d reads", got, g.count())
	}
	g.set(nil, "acme/c")
	e.clock.Advance(reachableKept)
	if got := e.listed("?refresh=false"); got != "acme/c" || g.count() != 3 {
		t.Errorf("after the time: %q, %d reads", got, g.count())
	}
	status, body := e.reachable(e.access("owner", "boss"), "?refresh=yes")
	if status != http.StatusBadRequest || body != `{"error":"invalid"}` || g.count() != 3 {
		t.Errorf("%d %s", status, body)
	}
}

func TestAFailedReadOfGitHubIsNotKept(t *testing.T) {
	t.Parallel()
	e, g := reachableEnv(t, Options{}, "acme/a")
	admin := func() (int, string) { return e.reachable(e.access("owner", "boss"), "") }
	g.set(errors.New("github: down"))
	if status, body := admin(); status != http.StatusBadGateway || body != `{"error":"github_read_failed"}` {
		t.Fatalf("%d %s", status, body)
	}
	// Every installation failed: named, and asked again the next time.
	g.set(nil)
	g.list.Unread = []protocol.UnreadInstallation{{Account: "acme", Error: "HTTP 500"}}
	for range 2 {
		if status, body := admin(); status != http.StatusOK || !strings.Contains(body, `"account":"acme"`) {
			t.Fatalf("%d %s", status, body)
		}
	}
	if g.count() != 3 {
		t.Errorf("%d reads", g.count())
	}
	g.set(nil, "acme/a")
	if got := e.listed(""); got != "acme/a" {
		t.Errorf("%q", got)
	}
	// A failed read anew leaves the list that was read.
	g.set(errors.New("github: down"))
	if status, _ := e.reachable(e.access("owner", "boss"), "?refresh=true"); status != http.StatusBadGateway {
		t.Errorf("%d", status)
	}
	if got := e.listed(""); got != "acme/a" || g.count() != 5 {
		t.Errorf("%q, %d reads", got, g.count())
	}
}

func TestRequestsAtTheSameTimeReadGitHubOnce(t *testing.T) {
	t.Parallel()
	e, g := reachableEnv(t, Options{}, "acme/a")
	release := make(chan struct{})
	g.before = func(context.Context) error { <-release; return nil }
	token := e.access("owner", "boss")
	var done sync.WaitGroup
	var listed atomic.Int32
	for i := range 4 {
		done.Add(1)
		go func() {
			defer done.Done()
			query := ""
			if i%2 == 0 {
				query = "?refresh=true"
			}
			if status, body := e.reachable(token, query); status == http.StatusOK && strings.Contains(body, "acme/a") {
				listed.Add(1)
			}
		}()
	}
	// All wait for the one read; who came later would find the list kept or
	// ask anew, so give them time to arrive.
	time.Sleep(500 * time.Millisecond)
	close(release)
	done.Wait()
	if listed.Load() != 4 || g.count() != 1 {
		t.Errorf("%d answers, %d reads", listed.Load(), g.count())
	}
}

func TestAListThatTakesTooLongIsAnErrorAndTheListenerGoesOn(t *testing.T) {
	t.Parallel()
	e, g := reachableEnv(t, Options{RequestTimeout: time.Second}, "acme/a")
	g.before = func(ctx context.Context) error { <-ctx.Done(); return ctx.Err() }
	token := e.access("owner", "boss")
	if status, body := e.reachable(token, ""); status != http.StatusBadGateway && status != http.StatusServiceUnavailable {
		t.Fatalf("%d %s", status, body)
	}
	if status, body := e.me(token); status != http.StatusOK {
		t.Errorf("after it: %d %s", status, body)
	}
	// The read ends on its own, maybe just after the answer.
	for running, i := true, 0; running; i++ {
		if i == 500 {
			t.Fatal("the read does not end")
		}
		time.Sleep(10 * time.Millisecond)
		e.server.reachable.mu.Lock()
		running = e.server.reachable.running != nil
		e.server.reachable.mu.Unlock()
	}
	g.mu.Lock()
	g.before = nil
	g.mu.Unlock()
	if got := e.listed(""); got != "acme/a" {
		t.Errorf("%q", got)
	}
}

func TestWithoutAGitHubAppThereIsNoList(t *testing.T) {
	t.Parallel()
	e := newPeopleEnv(t, Options{})
	status, body := e.reachable(e.access("owner", "boss"), "")
	if status != http.StatusNotFound || body != `{"error":"no_github"}` {
		t.Errorf("%d %s", status, body)
	}
}
