package dispatcher

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/GravionLabs/partition/internal/config"
	"github.com/GravionLabs/partition/internal/events"
	"github.com/GravionLabs/partition/internal/github"
	"github.com/GravionLabs/partition/internal/protocol"
	"github.com/GravionLabs/partition/internal/store"
)

// openGitHub stands in for the reads of the open issues.
type openGitHub struct {
	mu     sync.Mutex
	lists  []string
	texts  int
	issues map[int]protocol.ReadListedIssue
	body   string
	err    error
	before func()
}

func openIssuesOf(numbers ...int) *openGitHub {
	g := &openGitHub{issues: map[int]protocol.ReadListedIssue{}, body: "the text"}
	for _, n := range numbers {
		g.put(n)
	}
	return g
}

func (g *openGitHub) put(number int, labels ...string) {
	g.mu.Lock()
	defer g.mu.Unlock()
	if labels == nil {
		labels = []string{}
	}
	g.issues[number] = protocol.ReadListedIssue{Number: number, Title: "title " + strconv.Itoa(number),
		Labels: labels, CreatedAt: time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)}
}

func (g *openGitHub) OpenIssues(_ context.Context, of string) ([]protocol.ReadListedIssue, error) {
	g.mu.Lock()
	g.lists = append(g.lists, of)
	var out []protocol.ReadListedIssue
	for _, i := range g.issues {
		out = append(out, i)
	}
	err, before := g.err, g.before
	g.mu.Unlock()
	if before != nil {
		before()
	}
	slices.SortFunc(out, func(a, b protocol.ReadListedIssue) int { return a.Number - b.Number })
	return out, err
}

func (g *openGitHub) OpenIssue(_ context.Context, _ string, number int) (protocol.ReadOpenIssue, []string, error) {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.texts++
	i, ok := g.issues[number]
	switch {
	case g.err != nil:
		return protocol.ReadOpenIssue{}, nil, g.err
	case !ok:
		return protocol.ReadOpenIssue{}, nil, fmt.Errorf("github: %w", github.ErrNotFound)
	}
	return protocol.ReadOpenIssue{Number: number, Title: i.Title, Body: g.body,
		BodySHA256: strings.Repeat("a", 64)}, i.Labels, nil
}

func (g *openGitHub) reads() (lists, texts int) {
	g.mu.Lock()
	defer g.mu.Unlock()
	return len(g.lists), g.texts
}

// openEnv is newEnv with the users of readOptions.
func openEnv(t *testing.T, opts Options) *env {
	t.Helper()
	e := newEnv(t, opts)
	e.worker("owner", "owner-box", 1, repo)
	e.worker("guest", "guest-box", 1, otherRepo)
	return e
}

// refinedRepositories are those of Options with the refinement switched on
// for repo and a refine label of its own.
type refinedRepositories struct{ fixedRead }

func (f *refinedRepositories) Refinement(of string) (config.Refinement, bool) {
	return config.Refinement{}, of == repo
}

func (f *refinedRepositories) RefineLabels(string) (string, []string) { return "please-refine", nil }

func openPath(path, of string, more ...string) string {
	return path + "?repo=" + of + strings.Join(more, "")
}

func (e *env) openList(token, of string, more ...string) protocol.ReadOpenIssues {
	e.t.Helper()
	status, body := e.get(openPath(protocol.PathOpenIssues, of, more...), token)
	if status != http.StatusOK {
		e.t.Fatalf("open issues: %d %s", status, body)
	}
	if err := protocol.ValidateReadOpenIssues([]byte(body)); err != nil {
		e.t.Fatalf("%v\n%s", err, body)
	}
	var out protocol.ReadOpenIssues
	if err := json.Unmarshal([]byte(body), &out); err != nil {
		e.t.Fatal(err)
	}
	return out
}

func openNumbers(list protocol.ReadOpenIssues) []int {
	out := []int{}
	for _, i := range list.Issues {
		out = append(out, i.Number)
	}
	return out
}

func TestTheOpenIssuesAreThoseThatPartitionDoesNotHave(t *testing.T) {
	t.Parallel()
	g := openIssuesOf(1, 2, 3, 4, 5, 6, 7, 8, 9)
	g.put(10, "Ready")
	g.put(11, "partition:proposal")
	g.put(12, "agent:proposal")
	g.put(13, config.RefinementLabel)
	g.put(14, "needs-info", "bug")
	opts := readOptions()
	opts.OpenIssues = g
	opts.Held = func(repos []string) ([]store.HeldIssue, []string) {
		return []store.HeldIssue{{Ref: store.ItemRef{Repo: repos[0], Number: 3}, Code: store.IntakeNoMark}}, nil
	}
	e := openEnv(t, opts)
	// 1 is an item, 2 is accepted and no flow has seen it.
	err := e.store.InTx(e.ctx, func(ctx context.Context, tx store.Tx) error {
		return e.store.PutItem(ctx, tx, store.Item{Ref: ref(1), FlowName: "default", FlowVersion: latestDefault, Step: "merged"})
	})
	if err != nil {
		t.Fatal(err)
	}
	e.observed(repo, 2, events.ItemAccepted, "accepted")
	// 4 is an open proposal, 5 one that was closed.
	e.written(repo, 4)
	e.written(repo, 5)
	closed := false
	data, _ := json.Marshal(proposalRecord{Repo: repo, Issue: 5, Open: &closed})
	if _, _, err := e.store.AppendEvent(e.ctx, store.NewEvent{
		Source: store.SourceDispatcher, Type: events.ProposalState, Payload: data, Key: "proposal-state/closed",
	}); err != nil {
		t.Fatal(err)
	}
	// 6 is a collecting issue whose label a person took off.
	data, _ = json.Marshal(refineShowRecord{Repo: repo, Run: 1, Collecting: 6})
	if _, _, err := e.store.AppendEvent(e.ctx, store.NewEvent{
		Source: store.SourceDispatcher, Type: EventRefineListed, Payload: data, Key: "listed",
	}); err != nil {
		t.Fatal(err)
	}
	// What the other repository has does not count.
	e.written(otherRepo, 7)
	e.observed(otherRepo, 8, events.ItemAccepted, "accepted")

	got := e.openList(e.readToken("owner", false), strings.ToUpper(repo))
	if want := []int{5, 7, 8, 9, 14}; !slices.Equal(openNumbers(got), want) || got.Repo != repo {
		t.Errorf("%s %v, want %v", got.Repo, openNumbers(got), want)
	}
	i := got.Issues[len(got.Issues)-1]
	if i.Title != "title 14" || !slices.Equal(i.Labels, []string{"needs-info", "bug"}) || i.CreatedAt.IsZero() || i.Refine {
		t.Errorf("%+v", i)
	}

	// The text of an item, also one no flow has seen, of a collecting issue
	// and of none is not given.
	token := e.readToken("owner", false)
	for _, number := range []int{1, 2, 6, 13, 99} {
		status, body := e.get(openPath(protocol.PathOpenIssue, repo, "&number="+strconv.Itoa(number)), token)
		if status != http.StatusNotFound || !strings.Contains(body, protocol.RefusedNoIssue) || strings.Contains(body, "the text") {
			t.Errorf("#%d: %d %s", number, status, body)
		}
	}
	// A proposal and an issue of the intake are not in the list, and a person
	// reads their text to hand them over: by the accept label, the intake, the
	// event log and the label of a proposal.
	for _, number := range []int{3, 4, 10, 11, 12} {
		status, body := e.get(openPath(protocol.PathOpenIssue, repo, "&number="+strconv.Itoa(number)), token)
		if status != http.StatusOK || !strings.Contains(body, "the text") {
			t.Errorf("#%d: %d %s", number, status, body)
		}
	}
}

func TestTheTextOfAnOpenIssueIsReadAtEachRequest(t *testing.T) {
	t.Parallel()
	g := openIssuesOf(9)
	opts := readOptions()
	opts.OpenIssues = g
	e := openEnv(t, opts)
	token := e.readToken("owner", false)
	text := func() protocol.ReadOpenIssue {
		status, body := e.get(openPath(protocol.PathOpenIssue, repo, "&number=9"), token)
		if status != http.StatusOK {
			t.Fatalf("%d %s", status, body)
		}
		if err := protocol.ValidateReadOpenIssue([]byte(body)); err != nil {
			t.Fatalf("%v\n%s", err, body)
		}
		var out protocol.ReadOpenIssue
		if err := json.Unmarshal([]byte(body), &out); err != nil {
			t.Fatal(err)
		}
		return out
	}
	got := text()
	if got.Repo != repo || got.Number != 9 || got.Title != "title 9" || got.Body != "the text" ||
		got.BodySHA256 != strings.Repeat("a", 64) || !got.ReadAt.Equal(start) || got.Refinement {
		t.Errorf("%+v", got)
	}
	g.mu.Lock()
	g.body = ""
	g.mu.Unlock()
	if got = text(); got.Body != "" {
		t.Errorf("after a change: %q", got.Body)
	}
	if lists, texts := g.reads(); lists != 0 || texts != 2 {
		t.Errorf("%d lists, %d texts", lists, texts)
	}
}

func TestTheOpenIssuesSayWhetherTheRefinementIsOn(t *testing.T) {
	t.Parallel()
	g := openIssuesOf(1)
	g.put(2, "Please-Refine")
	set := &refinedRepositories{fixedRead{users: readOptions().RepoUsers}}
	e := openEnv(t, Options{OpenIssues: g, Repositories: func() ReadRepositories { return set }})
	token := e.readToken("owner", true)
	got := e.openList(token, repo)
	if !got.Refinement || len(got.Issues) != 2 || got.Issues[0].Refine || !got.Issues[1].Refine {
		t.Errorf("%+v", got)
	}
	if got = e.openList(token, otherRepo); got.Refinement {
		t.Errorf("other: %+v", got)
	}
}

func TestARepositoryAReaderMayNotSeeIsAsOneThatDoesNotExist(t *testing.T) {
	t.Parallel()
	const off = "GravionLabs/off"
	g := openIssuesOf(9)
	users := readOptions().RepoUsers
	users[off] = "owner"
	set := &fixedUsers{fixedRead: fixedRead{users: users}, accepted: []string{repo, otherRepo}}
	e := openEnv(t, Options{OpenIssues: g, Repositories: func() ReadRepositories { return set }})
	token := e.readToken("owner", false)
	for _, path := range []string{protocol.PathOpenIssues, protocol.PathOpenIssue} {
		wantStatus, want := e.get(openPath(path, "GravionLabs/nothing", "&number=9"), token)
		if wantStatus != http.StatusNotFound || !strings.Contains(want, protocol.RefusedNoRepo) {
			t.Fatalf("%s: %d %s", path, wantStatus, want)
		}
		for _, of := range []string{otherRepo, off} {
			if status, body := e.get(openPath(path, of, "&number=9"), token); status != wantStatus || body != want {
				t.Errorf("%s %s: %d %s", path, of, status, body)
			}
		}
	}
	if lists, texts := g.reads(); lists != 0 || texts != 0 {
		t.Errorf("GitHub was read: %d lists, %d texts", lists, texts)
	}
	// With --all the reader sees the other repository, not one that is off.
	e.openList(e.readToken("owner", true), otherRepo)
	if status, _ := e.get(openPath(protocol.PathOpenIssues, off), e.readToken("owner", true)); status != http.StatusNotFound {
		t.Errorf("off: %d", status)
	}
}

func TestAKeptListOfOpenIssuesCostsNoRequest(t *testing.T) {
	t.Parallel()
	g := openIssuesOf(1)
	opts := readOptions()
	opts.OpenIssues = g
	e := openEnv(t, opts)
	token := e.readToken("owner", true)
	check := func(step string, got protocol.ReadOpenIssues, lists int, readAt time.Time, numbers ...int) {
		t.Helper()
		if n, _ := g.reads(); n != lists || !got.ReadAt.Equal(readAt) || !slices.Equal(openNumbers(got), numbers) {
			t.Errorf("%s: %d reads, read at %s, %v", step, n, got.ReadAt, openNumbers(got))
		}
	}
	check("first", e.openList(token, repo), 1, start, 1)
	g.put(2)
	e.clock.Advance(openIssuesKept - time.Second)
	check("kept", e.openList(token, repo), 1, start, 1)
	check("refresh=false", e.openList(token, repo, "&refresh=false"), 1, start, 1)
	check("another repository", e.openList(token, otherRepo), 2, e.clock.Now(), 1, 2)
	// What partition has is not kept with the list.
	e.written(repo, 1)
	check("proposed meanwhile", e.openList(token, repo), 2, start)
	check("anew", e.openList(token, repo, "&refresh=true"), 3, e.clock.Now(), 2)
	anew := e.clock.Now()
	e.clock.Advance(openIssuesKept)
	check("old", e.openList(token, repo), 4, e.clock.Now(), 2)

	// A read that fails answers 502 and keeps the list.
	kept := e.clock.Now()
	g.mu.Lock()
	g.err = errors.New("no")
	g.mu.Unlock()
	for _, path := range []string{
		openPath(protocol.PathOpenIssues, repo, "&refresh=true"), openPath(protocol.PathOpenIssue, repo, "&number=2"),
	} {
		if status, body := e.get(path, token); status != http.StatusBadGateway || !strings.Contains(body, protocol.RefusedGitHubRead) {
			t.Errorf("%s: %d %s", path, status, body)
		}
	}
	if !kept.After(anew) {
		t.Fatal("the clock did not move")
	}
	check("kept after a failure", e.openList(token, repo), 5, kept, 2)
}

func TestRequestsAtTheSameTimeReadTheOpenIssuesOnce(t *testing.T) {
	t.Parallel()
	g := openIssuesOf(1)
	entered, release := make(chan struct{}, 16), make(chan struct{})
	g.before = func() { entered <- struct{}{}; <-release }
	opts := readOptions()
	opts.OpenIssues = g
	e := openEnv(t, opts)
	var wg sync.WaitGroup
	for range 8 {
		wg.Go(func() {
			list, err := e.server.openIssues.listOpen(e.ctx, repo, true)
			if err != nil || len(list.issues) != 1 {
				t.Errorf("%+v %v", list, err)
			}
		})
	}
	<-entered
	// A request that ends does not end the read of the others.
	ended, cancel := context.WithCancel(e.ctx)
	cancel()
	if _, err := e.server.openIssues.listOpen(ended, repo, true); !errors.Is(err, context.Canceled) {
		t.Errorf("canceled: %v", err)
	}
	// Give the others time to join the read that runs: nothing outside shows
	// that they did.
	time.Sleep(500 * time.Millisecond)
	close(release)
	wg.Wait()
	if n, _ := g.reads(); n != 1 {
		t.Errorf("%d reads", n)
	}
}

func TestTheOpenIssuesRefuseABadRequest(t *testing.T) {
	t.Parallel()
	g := openIssuesOf(1)
	opts := readOptions()
	opts.OpenIssues = g
	e := openEnv(t, opts)
	token := e.readToken("owner", false)
	for path, want := range map[string]int{
		protocol.PathOpenIssues:                                 400,
		openPath(protocol.PathOpenIssues, repo, "&refresh=yes"): 400,
		openPath(protocol.PathOpenIssue, repo):                  400,
		openPath(protocol.PathOpenIssue, repo, "&number=0"):     400,
		openPath(protocol.PathOpenIssue, repo, "&number=x"):     400,
	} {
		if status, body := e.get(path, token); status != want || !strings.Contains(body, protocol.RefusedInvalid) {
			t.Errorf("%s: %d %s", path, status, body)
		}
	}
	if status, _ := e.get(openPath(protocol.PathOpenIssues, repo), ""); status != http.StatusUnauthorized {
		t.Errorf("no token: %d", status)
	}
	if lists, texts := g.reads(); lists != 0 || texts != 0 {
		t.Errorf("GitHub was read: %d lists, %d texts", lists, texts)
	}

	without := openEnv(t, readOptions())
	status, body := without.get(openPath(protocol.PathOpenIssues, repo), without.readToken("owner", false))
	if status != http.StatusNotFound || !strings.Contains(body, protocol.RefusedNoGitHub) {
		t.Errorf("no GitHub: %d %s", status, body)
	}
}

func TestTheOpenIssuesAreOnTheWebListenerToo(t *testing.T) {
	t.Parallel()
	g := openIssuesOf(9)
	e := newPeopleEnv(t, Options{OpenIssues: g})
	for _, path := range []string{
		openPath(protocol.PathOpenIssues, repo), openPath(protocol.PathOpenIssue, repo, "&number=9"),
	} {
		resp, body := e.request(http.MethodGet, path, "Bearer "+e.access("owner"))
		if resp.StatusCode != http.StatusOK || !strings.Contains(body, "title 9") {
			t.Errorf("%s: %d %s", path, resp.StatusCode, body)
		}
		resp, body = e.request(http.MethodGet, path, "Bearer "+e.access("guest"))
		if resp.StatusCode != http.StatusNotFound || strings.Contains(body, "title") {
			t.Errorf("%s as guest: %d %s", path, resp.StatusCode, body)
		}
		if resp, _ = e.request(http.MethodGet, path, "Bearer "+e.readToken("owner", true)); resp.StatusCode != http.StatusUnauthorized {
			t.Errorf("%s with a read token: %d", path, resp.StatusCode)
		}
	}
}

func TestAnOperatorWithAGrantReadsTheOpenIssuesToHandOneOver(t *testing.T) {
	t.Parallel()
	g := openIssuesOf(9)
	e := newPeopleEnv(t, Options{OpenIssues: g})
	for _, r := range []string{repo, "acme/gone"} {
		if err := e.store.GrantRepo(e.ctx, "guest", r); err != nil {
			t.Fatal(err)
		}
	}
	for _, path := range []string{
		openPath(protocol.PathOpenIssues, repo), openPath(protocol.PathOpenIssue, repo, "&number=9"),
	} {
		resp, body := e.request(http.MethodGet, path, "Bearer "+e.access("guest", "hand"))
		if resp.StatusCode != http.StatusOK || !strings.Contains(body, "title 9") {
			t.Errorf("%s as operator: %d %s", path, resp.StatusCode, body)
		}
		if resp, _ := e.request(http.MethodGet, path, "Bearer "+e.access("guest")); resp.StatusCode != http.StatusNotFound {
			t.Errorf("%s without the role: %d", path, resp.StatusCode)
		}
	}
	_, body := e.request(http.MethodGet, pathMe, "Bearer "+e.access("guest", "hand"))
	if !strings.Contains(body, repo) || strings.Contains(body, "acme/gone") {
		t.Errorf("me: %s", body)
	}
}
