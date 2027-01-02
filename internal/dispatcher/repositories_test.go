package dispatcher

import (
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"encoding/json"
	"encoding/pem"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/GravionLabs/partition/internal/config"
	"github.com/GravionLabs/partition/internal/events"
	"github.com/GravionLabs/partition/internal/flow"
	"github.com/GravionLabs/partition/internal/github"
	"github.com/GravionLabs/partition/internal/protocol"
	"github.com/GravionLabs/partition/internal/store"
)

// hub is the little of GitHub that accepting an issue takes, per repository.
type hub struct {
	mu     sync.Mutex
	bodies map[string]any
}

func (h *hub) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	h.mu.Lock()
	defer h.mu.Unlock()
	uri := r.URL.RequestURI()
	switch {
	case strings.HasSuffix(uri, "/installation"):
		fmt.Fprint(w, `{"id":5,"permissions":{"issues":"write","contents":"write","pull_requests":"write","checks":"read","members":"read"}}`)
	case uri == "/app/installations/5/access_tokens":
		w.WriteHeader(http.StatusCreated)
		fmt.Fprintf(w, `{"token":"ghs_1","expires_at":%q}`, time.Now().Add(time.Hour).Format(time.RFC3339))
	default:
		body, ok := h.bodies[uri]
		if !ok {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		_ = json.NewEncoder(w).Encode(body)
	}
}

func (h *hub) set(uri string, body any) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.bodies[uri] = body
}

type object = map[string]any

// ready makes the issues of the repository those that are open and accepted
// by their labels and marks, and its pull requests none.
func (h *hub) ready(name string, numbers ...int) {
	const hash = "e3b0c44298fc1c149afbf4c8996fb92427ae41e4649b934ca495991b7852b855" // of no text
	base := "/repos/" + name
	listed := []object{}
	for _, n := range numbers {
		issue := object{"number": n, "title": "[PBI] feat: x", "state": "open", "body": "",
			"labels": []object{{"name": "ready"}}, "repository_url": "https://api.github.com/repos/" + name}
		listed = append(listed, issue)
		of := fmt.Sprintf("%s/issues/%d", base, n)
		h.set(of, issue)
		h.set(of+"/comments?per_page=100", []object{{"body": "<!-- ready: sha256=" + hash + " -->",
			"author_association": "OWNER", "user": object{"login": "owner"}}})
		h.set(of+"/dependencies/blocked_by?per_page=100", []object{})
	}
	h.set(base+"/issues?state=open&labels=ready&per_page=100", listed)
	h.set(base+"/issues?state=open&labels=partition%3Aaccepted&per_page=100", []object{})
	h.set(base+"/issues?state=closed&labels=partition%3Aaccepted%2Cpartition%3Arefinement&per_page=100", []object{})
	h.set(base+"/issues?state=open&per_page=100", listed)
	h.set(base+"/collaborators/owner/permission", object{"permission": "admin"})
	h.set(base+"/pulls?state=open&per_page=100", []object{})
}

var (
	mine   = config.Repo{Repo: repo, Base: "release/next", User: "owner"}
	theirs = config.Repo{Repo: otherRepo, Base: "develop", User: "guest",
		Release: &config.ReleaseSpec{}}
)

// liveEnv is a dispatcher whose reader, reaction loop and server ask one Live.
type liveEnv struct {
	*env
	live    *config.Live
	source  *github.Source
	reactor *Reactor
	hub     *hub
	// asked counts how often each of the three asked for the repositories.
	readerAsks, reactorAsks, serverAsks atomic.Int64
}

func newLiveEnv(t *testing.T) *liveEnv {
	t.Helper()
	path := filepath.Join(t.TempDir(), "partition.yaml")
	text := "repos:\n  - {repo: " + repo + ", base: release/next, user: owner}\n" +
		"flows:\n  default: {flow: default}\nroutes:\n  - {policy: default}\n"
	if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
	file, err := config.LoadMoved(path, flow.Builtin())
	if err != nil {
		t.Fatal(err)
	}
	le := &liveEnv{live: config.NewLive(file), hub: &hub{bodies: map[string]any{}}}
	api := httptest.NewServer(le.hub)
	t.Cleanup(api.Close)
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	client, err := github.NewClient(github.ClientOptions{AppID: "1", APIURL: api.URL,
		Key: pem.EncodeToMemory(&pem.Block{Type: "RSA PRIVATE KEY", Bytes: x509.MarshalPKCS1PrivateKey(key)})})
	if err != nil {
		t.Fatal(err)
	}
	var blockedOf func([]string) ([]store.BlockedIssue, []string)
	le.env = newEnv(t, Options{
		Version: "v1", KeepAlive: 50 * time.Millisecond,
		Repositories: func() ReadRepositories { le.serverAsks.Add(1); return le.live.Current() },
		BlockedOf: func(repos []string) ([]store.BlockedIssue, []string) {
			return blockedOf(repos)
		},
	})
	le.source, err = github.NewSource(github.NewChecks(client, nil), github.NewIssues(github.NewRequirements(client)), le.store, file.Repositories(), nil)
	if err != nil {
		t.Fatal(err)
	}
	le.source.UseRepositories(func() github.Repositories { le.readerAsks.Add(1); return le.live.Current() })
	le.source.UseItems(le.store)
	blockedOf = le.source.BlockedOf
	le.reactor, err = NewReactor(ReactorOptions{Store: le.store, Now: le.clock.Now,
		Repositories: func() ReactorRepositories { le.reactorAsks.Add(1); return le.live.Current() }}, RoutineOptions{})
	if err != nil {
		t.Fatal(err)
	}
	le.token("owner", "mac", repo)
	le.token("guest", "server", otherRepo)
	le.hub.ready(repo)
	le.hub.ready(otherRepo)
	return le
}

func (le *liveEnv) set(repos ...config.Repo) {
	le.t.Helper()
	if err := le.live.SetRepos(repos); err != nil {
		le.t.Fatal(err)
	}
}

func (le *liveEnv) read() {
	le.t.Helper()
	// The hub has no branches: reading a base finds nothing.
	if err := le.source.Reconcile(le.ctx); err != nil && !errors.Is(err, github.ErrNotFound) {
		le.t.Fatal(err)
	}
}

func (le *liveEnv) react() {
	le.t.Helper()
	if err := le.reactor.ProcessAll(le.ctx); err != nil {
		le.t.Fatal(err)
	}
}

func (le *liveEnv) accepted(name string, number int) int {
	le.t.Helper()
	return le.count(`SELECT count(*) FROM events WHERE type = $1 AND item_repo = $2 AND item_number = $3`,
		events.ItemAccepted, name, number)
}

// policy is the policy the item of the other repository was accepted with.
func (le *liveEnv) policy(number int) flow.Policy {
	le.t.Helper()
	var data []byte
	if err := le.pool.QueryRow(le.ctx, `SELECT policy FROM items WHERE repo = $1 AND number = $2`,
		otherRepo, number).Scan(&data); err != nil {
		le.t.Fatal(err)
	}
	var p flow.Policy
	if err := json.Unmarshal(data, &p); err != nil {
		le.t.Fatal(err)
	}
	return p
}

func repos(state protocol.ReadState) []string {
	var out []string
	for _, i := range state.Items {
		out = append(out, i.Repo)
	}
	return out
}

func TestARepositoryIsAddedWhileTheDispatcherRuns(t *testing.T) {
	t.Parallel()
	le := newLiveEnv(t)
	guest, owner := le.readToken("guest", false), le.readToken("owner", false)
	le.hub.ready(otherRepo, 7)
	le.read()
	le.react()
	if n := le.accepted(otherRepo, 7); n != 0 {
		t.Fatalf("accepted %d times before the repository was added", n)
	}

	le.set(mine, theirs)
	if got := le.state(guest).UnreadRepos; !slices.Equal(got, []string{otherRepo}) {
		t.Errorf("unread = %v", got)
	}
	le.read()
	le.react()
	if n := le.accepted(otherRepo, 7); n != 1 {
		t.Fatalf("accepted %d times", n)
	}
	state := le.state(guest)
	if !slices.Equal(repos(state), []string{otherRepo}) || len(state.UnreadRepos) != 0 {
		t.Errorf("the guest sees %v, unread %v", repos(state), state.UnreadRepos)
	}
	if got := repos(le.state(owner)); len(got) != 0 {
		t.Errorf("the owner sees %v", got)
	}
	if p := le.policy(7); p.User != "guest" || p.Base != "develop" {
		t.Errorf("policy of %s into %s", p.User, p.Base)
	}

	// A release can start for it, as partition release start asks the log.
	if err := le.server.recordReleaseRepos(le.ctx); err != nil {
		t.Fatal(err)
	}
	if ok, err := le.store.HasReleaseSection(le.ctx, otherRepo); err != nil || !ok {
		t.Errorf("release section: %v %v", ok, err)
	}
	// Nothing changed since, so nothing more is recorded.
	if err := le.server.recordReleaseRepos(le.ctx); err != nil {
		t.Fatal(err)
	}
	if n := le.count(`SELECT count(*) FROM events WHERE type = $1`, store.EventDispatcherStarted); n != 1 {
		t.Errorf("%d starts are recorded", n)
	}
}

func TestARepositoryIsTakenAwayWhileTheDispatcherRuns(t *testing.T) {
	t.Parallel()
	le := newLiveEnv(t)
	guest := le.readToken("guest", false)
	le.set(mine, theirs)
	le.hub.ready(otherRepo, 7)
	le.read()
	// Taken away between the acceptance and its decision.
	le.set(mine)
	le.react()
	if p := le.policy(7); p.User != "guest" || p.Base != "develop" {
		t.Errorf("policy of %s into %s", p.User, p.Base)
	}

	le.hub.ready(otherRepo, 7, 8)
	le.hub.set("/repos/"+otherRepo+"/pulls?state=open&per_page=100", []object{{
		"number": 9, "state": "open", "body": "Closes #7", "base": object{"ref": "develop"},
		"head": object{"sha": headA, "ref": "feat/7-x", "repo": object{"full_name": otherRepo}},
	}})
	le.read()
	le.react()
	if n := le.accepted(otherRepo, 8); n != 0 {
		t.Errorf("a new item was accepted %d times", n)
	}
	// The item in work goes on: its pull request is read and its user sees it.
	if n := le.count(`SELECT count(*) FROM events WHERE type = $1 AND item_repo = $2 AND item_number = 7`,
		events.PullOpened, otherRepo); n != 1 {
		t.Errorf("the pull request of the item was seen %d times", n)
	}
	state := le.state(guest)
	if !slices.Equal(repos(state), []string{otherRepo}) || len(state.UnreadRepos) != 0 {
		t.Errorf("the guest sees %v, unread %v", repos(state), state.UnreadRepos)
	}

	current := le.live.Current()
	if _, err := current.TaskPolicy(otherRepo, flow.KindObserve); !errors.Is(err, flow.ErrRepoNotConfigured) {
		t.Errorf("a new task: %v", err)
	}
	// A release that runs still tries its candidate.
	if p, err := current.TaskPolicy(otherRepo, flow.KindCandidate); err != nil || p.User != "guest" {
		t.Errorf("the test of a release: %v %v", p.User, err)
	}
	if _, err := current.ReleasePolicy(otherRepo); !errors.Is(err, flow.ErrRepoNotConfigured) {
		t.Errorf("a new release: %v", err)
	}
	task, _, err := StartTask(le.ctx, le.store, flow.Builtin(),
		TaskRequest{Kind: flow.KindObserve, Repo: otherRepo, Cause: "test"})
	if err != nil {
		t.Fatal(err)
	}
	le.react()
	if n := le.count(`SELECT count(*) FROM items WHERE repo = $1 AND number = $2 AND kind = $3 AND step = $4`,
		task.Repo, task.Number, task.Kind, flow.StepFailed); n != 1 {
		t.Error("the task of a repository that was taken away did not end as failed")
	}
}

// An item in work goes on with its base after the base of its repository
// changed: its pull request, opened later, is still its own.
func TestAChangedBaseLeavesAnItemItsPullRequest(t *testing.T) {
	t.Parallel()
	le := newLiveEnv(t)
	le.set(mine, theirs)
	le.hub.ready(otherRepo, 7)
	le.read()
	le.react()
	changed := theirs
	changed.Base = "main"
	le.set(mine, changed)

	pulls := "/repos/" + otherRepo + "/pulls"
	pull := object{"number": 9, "state": "open", "body": "Closes #7", "base": object{"ref": "develop"},
		"head": object{"sha": headA, "ref": "feat/7-x", "repo": object{"full_name": otherRepo}}}
	le.hub.set(pulls+"?state=open&per_page=100", []object{pull})
	le.hub.set("/repos/"+otherRepo+"/commits/"+headA+"/check-suites?per_page=100", object{"check_suites": []object{
		{"status": "completed", "conclusion": "success", "latest_check_runs_count": 1},
	}})
	le.read()
	pull["state"], pull["merged"] = "closed", true
	le.hub.set(pulls+"?state=open&per_page=100", []object{})
	le.hub.set(pulls+"/9", pull)
	le.read()

	for _, typ := range []string{events.PullOpened, events.ChecksCompleted, events.PullMerged} {
		if n := le.count(`SELECT count(*) FROM events WHERE type = $1 AND item_repo = $2 AND item_number = 7`,
			typ, otherRepo); n != 1 {
			t.Errorf("%d events %s of the item", n, typ)
		}
	}
}

func TestEachPieceOfWorkAsksForTheRepositoriesOnce(t *testing.T) {
	t.Parallel()
	le := newLiveEnv(t)
	all := le.readToken("owner", true)
	le.set(mine, theirs)
	le.hub.ready(repo, 1)
	le.hub.ready(otherRepo, 7)

	le.readerAsks.Store(0)
	le.read()
	if n := le.readerAsks.Load(); n != 1 {
		t.Errorf("one pass of the reader asked %d times", n)
	}
	le.reactorAsks.Store(0)
	if _, err := le.reactor.step(le.ctx, store.ItemRef{Repo: otherRepo, Number: 7}); err != nil {
		t.Fatal(err)
	}
	if n := le.reactorAsks.Load(); n != 1 {
		t.Errorf("one decision asked %d times", n)
	}
	le.serverAsks.Store(0)
	le.state(all)
	if n := le.serverAsks.Load(); n != 1 {
		t.Errorf("one answer asked %d times", n)
	}
}

// Run with -race: the repositories change while all three work.
func TestTheRepositoriesChangeWhileTheDispatcherWorks(t *testing.T) {
	t.Parallel()
	le := newLiveEnv(t)
	guest := le.readToken("guest", false)
	le.hub.ready(repo, 1)
	le.hub.ready(otherRepo, 7)

	done := make(chan struct{})
	var changes sync.WaitGroup
	changes.Add(1)
	go func() {
		defer changes.Done()
		for i := 0; ; i++ {
			select {
			case <-done:
				return
			case <-time.After(time.Millisecond):
			}
			next := []config.Repo{mine}
			if i%2 == 0 {
				next = append(next, theirs)
			}
			if err := le.live.SetRepos(next); err != nil {
				t.Error(err)
				return
			}
		}
	}()
	for range 10 {
		le.read()
		le.react()
		state := le.state(guest)
		for _, name := range state.UnreadRepos {
			if name != otherRepo {
				t.Errorf("the guest sees the unread %s", name)
			}
		}
	}
	close(done)
	changes.Wait()
}
