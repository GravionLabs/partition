package dispatcher

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/GravionLabs/partition/internal/config"
	"github.com/GravionLabs/partition/internal/github"
	"github.com/GravionLabs/partition/internal/protocol"
)

// checkedGitHub stands in for GitHub: every read is counted.
type checkedGitHub struct {
	mu    sync.Mutex
	calls []string
	// down fails every read, notInstalled the installation, noSettings the
	// merge settings.
	down, notInstalled, noSettings bool
	before                         func(context.Context) error
}

func (g *checkedGitHub) read(ctx context.Context, name string) error {
	g.mu.Lock()
	g.calls = append(g.calls, name)
	down, before := g.down, g.before
	g.mu.Unlock()
	if before != nil {
		if err := before(ctx); err != nil {
			return err
		}
	}
	if down {
		return errors.New("github: down")
	}
	return nil
}

func (g *checkedGitHub) set(change func()) {
	g.mu.Lock()
	defer g.mu.Unlock()
	change()
}

// count is how often a read was made, every read for "".
func (g *checkedGitHub) count(name string) int {
	g.mu.Lock()
	defer g.mu.Unlock()
	n := 0
	for _, call := range g.calls {
		if name == "" || strings.HasPrefix(call, name) {
			n++
		}
	}
	return n
}

func (g *checkedGitHub) Installation(ctx context.Context, _ string) (github.Installation, error) {
	err := g.read(ctx, "installation")
	g.mu.Lock()
	missing := g.notInstalled
	g.mu.Unlock()
	if err == nil && missing {
		err = github.ErrNotFound
	}
	return github.Installation{Permissions: map[string]string{
		"metadata": "read", "contents": "write", "issues": "write", "pull_requests": "write", "checks": "read", "statuses": "read",
	}}, err
}

func (g *checkedGitHub) BranchHead(ctx context.Context, _, branch string) (string, error) {
	return "abc", g.read(ctx, "head "+branch)
}

func (g *checkedGitHub) Labels(ctx context.Context, _ string) ([]string, error) {
	return []string{"ready"}, g.read(ctx, "labels")
}

func (g *checkedGitHub) MergeSettings(ctx context.Context, _ string) (github.MergeSettings, error) {
	err := g.read(ctx, "settings")
	g.mu.Lock()
	refused := g.noSettings
	g.mu.Unlock()
	if err == nil && refused {
		err = errors.New("github: HTTP 500")
	}
	if err != nil {
		return github.MergeSettings{}, err
	}
	off := false
	return github.MergeSettings{DefaultBranch: "trunk", DeleteBranchOnMerge: &off}, nil
}

func (g *checkedGitHub) CheckRunCount(ctx context.Context, _, _ string) (int, error) {
	return 1, g.read(ctx, "check runs")
}

func (g *checkedGitHub) StatusCount(ctx context.Context, _, _ string) (int, error) {
	return 0, g.read(ctx, "statuses")
}

func (g *checkedGitHub) File(ctx context.Context, _, path, _ string) ([]byte, error) {
	return []byte("The gate is `make`.\n"), g.read(ctx, "file "+path)
}

func checkEnv(t *testing.T, opts Options) (*webEnv, *checkedGitHub) {
	t.Helper()
	g := &checkedGitHub{}
	opts.RepositoryCheck = &RepositoryCheckSource{Settings: (&config.File{}).WithStored, GitHub: g}
	return newPeopleEnv(t, opts), g
}

func (e *webEnv) repositoryCheck(token, query string) (int, string) {
	e.t.Helper()
	resp, body := e.request(http.MethodGet, protocol.PathRepositoryCheck+query, "Bearer "+token)
	return resp.StatusCode, body
}

// checked reads the check of a repository as an admin.
func (e *webEnv) checked(query string) protocol.RepositoryCheck {
	e.t.Helper()
	status, body := e.repositoryCheck(e.access("owner", "boss"), query)
	if status != http.StatusOK {
		e.t.Fatalf("%d %s", status, body)
	}
	if err := protocol.ValidateRepositoryCheck([]byte(body)); err != nil {
		e.t.Errorf("%v in %s", err, body)
	}
	var out protocol.RepositoryCheck
	if err := json.Unmarshal([]byte(body), &out); err != nil {
		e.t.Fatal(err)
	}
	return out
}

// checkLine is the line of the answer whose requirement starts with prefix.
func checkLine(t *testing.T, answer protocol.RepositoryCheck, prefix string) protocol.RepositoryCheckLine {
	t.Helper()
	for _, l := range answer.Lines {
		if strings.HasPrefix(l.Requirement, prefix) {
			return l
		}
	}
	t.Fatalf("no line %q in %+v", prefix, answer.Lines)
	return protocol.RepositoryCheckLine{}
}

const userRequirement = "the user of the repository"

func TestOnlyAnAdminChecksARepository(t *testing.T) {
	t.Parallel()
	e, g := checkEnv(t, Options{})
	for name, tc := range map[string]struct {
		token  string
		status int
		code   string
	}{
		"no role":            {e.access("owner"), 403, "no_right"},
		"operator":           {e.access("owner", "hand"), 403, "no_right"},
		"account not linked": {e.issuer.Token("a-nobody", e.clock.Now(), map[string]any{"roles": []string{"boss"}}), 403, "account_not_linked"},
		"a read token":       {e.readToken("owner", true), 401, ""},
		"nothing":            {"", 401, ""},
	} {
		status, body := e.repositoryCheck(tc.token, "?repo=acme/api")
		if status != tc.status || !strings.Contains(body, tc.code) || strings.Contains(body, "lines") {
			t.Errorf("%s: %d %s, want %d %s", name, status, body, tc.status, tc.code)
		}
	}
	if g.count("") != 0 {
		t.Errorf("GitHub was read %d times for people who may not", g.count(""))
	}
}

func TestACheckNamesARepository(t *testing.T) {
	t.Parallel()
	e, g := checkEnv(t, Options{})
	admin := e.access("owner", "boss")
	for _, query := range []string{
		"", "?repo=", "?repo=acme", "?repo=acme/", "?repo=/api", "?repo=acme/..", "?repo=acme/api/x",
		"?repo=" + url.QueryEscape("acme/api?x=1"), "?repo=" + url.QueryEscape("acme/api\n"), "?repo=acme/api&refresh=yes",
	} {
		if status, body := e.repositoryCheck(admin, query); status != http.StatusBadRequest || body != `{"error":"invalid"}` {
			t.Errorf("%q: %d %s", query, status, body)
		}
	}
	if g.count("") != 0 {
		t.Errorf("%d reads", g.count(""))
	}
}

func TestWithoutAGitHubAppThereIsNoCheck(t *testing.T) {
	t.Parallel()
	e := newPeopleEnv(t, Options{})
	status, body := e.repositoryCheck(e.access("owner", "boss"), "?repo=acme/api")
	if status != http.StatusNotFound || body != `{"error":"no_github"}` {
		t.Errorf("%d %s", status, body)
	}
}

func TestTheWorkerListenerHasNoCheckOfARepository(t *testing.T) {
	t.Parallel()
	e, g := checkEnv(t, Options{})
	req, err := http.NewRequest(http.MethodGet, e.http.URL+protocol.PathRepositoryCheck+"?repo=acme/api", nil)
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Authorization", "Bearer "+e.access("owner", "boss"))
	resp, err := e.http.Client().Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusNotFound || g.count("") != 0 {
		t.Errorf("%d, %d reads", resp.StatusCode, g.count(""))
	}
}

func TestARepositoryTheStoreDoesNotHoldIsCheckedOnItsDefaultBranch(t *testing.T) {
	t.Parallel()
	e, g := checkEnv(t, Options{})
	got := e.checked("?repo=acme/new")
	if got.Repo != "acme/new" || got.Base != "trunk" || got.Version != protocol.ReadVersion {
		t.Errorf("%+v", got)
	}
	if l := checkLine(t, got, "the base branch trunk exists"); l.State != CheckYes || l.Reason != "" || l.Do != "" || l.Doc != "" || !l.Required {
		t.Errorf("%+v", l)
	}
	if l := checkLine(t, got, userRequirement); l.State != CheckNo || l.Do == "" || !strings.HasPrefix(l.Doc, docsURL) {
		t.Errorf("%+v", l)
	}
	// The merge settings give both the default branch and the advice.
	if g.count("settings") != 1 || g.count("head trunk") != 1 {
		t.Errorf("%v", g.calls)
	}

	g.set(func() { g.noSettings = true })
	got = e.checked("?repo=acme/other")
	if got.Base != "" {
		t.Errorf("base %q", got.Base)
	}
	for _, prefix := range []string{"the base branch of the repository exists", "the base branch of the repository is not deleted", "AGENTS.md is at"} {
		if l := checkLine(t, got, prefix); l.State != CheckUnknown || !strings.Contains(l.Reason, "HTTP 500") {
			t.Errorf("%+v", l)
		}
	}
	if g.count("head ") != 1 {
		t.Errorf("a branch without a name was read: %v", g.calls)
	}
}

func TestACheckIsKeptForAnHourAndReadAnew(t *testing.T) {
	t.Parallel()
	e, g := checkEnv(t, Options{})
	if g.count("") != 0 {
		t.Fatal("GitHub was read before a check was asked for")
	}
	first := e.checked("?repo=acme/api")
	reads := g.count("installation")
	all := g.count("")
	e.clock.Advance(repoCheckKept - time.Second)
	// Whatever the case of the name.
	if got := e.checked("?repo=Acme/API&refresh=false"); g.count("") != all || !got.ReadAt.Equal(first.ReadAt) {
		t.Errorf("%d requests, want %d; read at %v", g.count(""), all, got.ReadAt)
	}
	if got := e.checked("?repo=acme/api&refresh=true"); g.count("installation") != reads+1 || !got.ReadAt.After(first.ReadAt) {
		t.Errorf("anew: %d reads, read at %v", g.count("installation"), got.ReadAt)
	}
	e.clock.Advance(repoCheckKept)
	e.checked("?repo=acme/api")
	if g.count("installation") != reads+2 {
		t.Errorf("after the hour: %d reads", g.count("installation"))
	}
}

func TestWhatTheStoreHoldsIsAskedForEachCheck(t *testing.T) {
	t.Parallel()
	e, g := checkEnv(t, Options{})
	change := func(f func(*config.Repo)) {
		t.Helper()
		if _, _, err := ChangeRepository(e.ctx, e.store, "acme/api", "owner", func(r *config.Repo, _ bool) error {
			f(r)
			return nil
		}); err != nil {
			t.Fatal(err)
		}
	}
	change(func(r *config.Repo) { r.User, r.Base = "owner", "next" })
	got := e.checked("?repo=ACME/api")
	if got.Repo != "acme/api" || got.Base != "next" {
		t.Errorf("%+v", got)
	}
	if l := checkLine(t, got, userRequirement); l.State != CheckNo || !strings.Contains(l.Reason, "no grant") {
		t.Errorf("%+v", l)
	}
	all := g.count("")

	// The grant and the user count at once, without a read of GitHub.
	if err := e.store.GrantRepo(e.ctx, "owner", "acme/api"); err != nil {
		t.Fatal(err)
	}
	if l := checkLine(t, e.checked("?repo=acme/api"), userRequirement); l.State != CheckYes || l.Reason != "" {
		t.Errorf("%+v", l)
	}
	change(func(r *config.Repo) { r.User = "guest" })
	if l := checkLine(t, e.checked("?repo=acme/api"), userRequirement); !strings.Contains(l.Reason, "guest has no grant") {
		t.Errorf("%+v", l)
	}
	if g.count("") != all {
		t.Errorf("%d requests, want %d", g.count(""), all)
	}

	// Another base is another thing to read.
	change(func(r *config.Repo) { r.Base = "other" })
	if got := e.checked("?repo=acme/api"); got.Base != "other" || g.count("head other") != 1 {
		t.Errorf("%q %v", got.Base, g.calls)
	}
}

func TestACheckOfWhichGitHubAnsweredNothingIsNotKept(t *testing.T) {
	t.Parallel()
	e, g := checkEnv(t, Options{})
	g.set(func() { g.down = true })
	for range 2 {
		if l := checkLine(t, e.checked("?repo=acme/api"), "the app is installed"); l.State != CheckUnknown {
			t.Fatalf("%+v", l)
		}
	}
	if g.count("installation") != 2 {
		t.Errorf("%d reads", g.count("installation"))
	}
	g.set(func() { g.down = false })
	e.checked("?repo=acme/api")

	// A failed read anew leaves the kept answer.
	g.set(func() { g.down = true })
	if l := checkLine(t, e.checked("?repo=acme/api&refresh=true"), "the app is installed"); l.State != CheckUnknown {
		t.Errorf("%+v", l)
	}
	if l := checkLine(t, e.checked("?repo=acme/api"), "the app is installed"); l.State != CheckYes || g.count("installation") != 4 {
		t.Errorf("%+v after %d reads", l, g.count("installation"))
	}
	// That the app is not installed is an answer, and is kept.
	g.set(func() { g.down, g.notInstalled = false, true })
	for range 2 {
		if l := checkLine(t, e.checked("?repo=acme/gone"), "the app is installed"); l.State != CheckNo {
			t.Errorf("%+v", l)
		}
	}
	if g.count("installation") != 5 {
		t.Errorf("%d reads", g.count("installation"))
	}
}

func TestChecksAtTheSameTimeReadGitHubOnce(t *testing.T) {
	t.Parallel()
	e, g := checkEnv(t, Options{})
	release := make(chan struct{})
	g.before = func(context.Context) error { <-release; return nil }
	token := e.access("owner", "boss")
	var done sync.WaitGroup
	var listed atomic.Int32
	for i := range 4 {
		done.Add(1)
		go func() {
			defer done.Done()
			query := "?repo=acme/api"
			if i%2 == 0 {
				query += "&refresh=true"
			}
			if status, body := e.repositoryCheck(token, query); status == http.StatusOK && strings.Contains(body, `"lines"`) {
				listed.Add(1)
			}
		}()
	}
	// All wait for the one read.
	time.Sleep(500 * time.Millisecond)
	close(release)
	done.Wait()
	if listed.Load() != 4 || g.count("installation") != 1 {
		t.Errorf("%d answers, %d reads", listed.Load(), g.count("installation"))
	}
}

func TestACheckThatTakesTooLongIsNotKept(t *testing.T) {
	t.Parallel()
	e, g := checkEnv(t, Options{RequestTimeout: time.Second})
	// The first read answers, the next ones hang until the read is cut off.
	var reads atomic.Int32
	g.before = func(ctx context.Context) error {
		if reads.Add(1) == 1 {
			return nil
		}
		<-ctx.Done()
		return ctx.Err()
	}
	token := e.access("owner", "boss")
	status, body := e.repositoryCheck(token, "?repo=acme/api")
	if status == http.StatusOK && !strings.Contains(body, `"unknown"`) {
		t.Fatalf("%d %s", status, body)
	}
	// The read ends on its own, maybe just after the answer.
	for running, i := 1, 0; running > 0; i++ {
		if i == 500 {
			t.Fatal("the read does not end")
		}
		time.Sleep(10 * time.Millisecond)
		e.server.checks.mu.Lock()
		running = len(e.server.checks.running)
		e.server.checks.mu.Unlock()
	}
	g.set(func() { g.before = nil })
	if l := checkLine(t, e.checked("?repo=acme/api"), "the base branch"); l.State != CheckYes || g.count("installation") != 2 {
		t.Errorf("%+v after %d reads", l, g.count("installation"))
	}
}

func (g *checkedGitHub) TrainCI(context.Context, string, string) (bool, error) {
	return false, nil
}
