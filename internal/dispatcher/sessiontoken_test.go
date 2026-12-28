package dispatcher

import (
	"context"
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"encoding/json"
	"encoding/pem"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/GravionLabs/partition/internal/github"
	"github.com/GravionLabs/partition/internal/protocol"
	"github.com/GravionLabs/partition/internal/store"
)

// tokenGitHub is GitHub for the session app. Every token starts with ghs_.
type tokenGitHub struct {
	mu     sync.Mutex
	tokens int
	asked  map[string]string
	// broken answers every token request with a failure that repeats a token.
	broken bool
	// without is a repository the session app is not installed on.
	without string
}

func (g *tokenGitHub) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	g.mu.Lock()
	defer g.mu.Unlock()
	switch {
	case g.without != "" && r.URL.Path == "/repos/"+g.without+"/installation":
		w.WriteHeader(http.StatusNotFound)
	case strings.HasSuffix(r.URL.Path, "/installation"):
		_, _ = io.WriteString(w, `{"id":9,"permissions":{"contents":"write","pull_requests":"write","issues":"read"}}`)
	case g.broken:
		w.WriteHeader(http.StatusInternalServerError)
		_, _ = io.WriteString(w, `{"message":"ghs_leak","token":"ghs_leak"}`)
	default:
		var body struct {
			Permissions map[string]string `json:"permissions"`
		}
		_ = json.NewDecoder(r.Body).Decode(&body)
		g.asked = body.Permissions
		g.tokens++
		w.WriteHeader(http.StatusCreated)
		fmt.Fprintf(w, `{"token":"ghs_%d","expires_at":%q}`, g.tokens, start.Add(time.Hour).Format(time.RFC3339))
	}
}

func (g *tokenGitHub) set(fn func()) {
	g.mu.Lock()
	defer g.mu.Unlock()
	fn()
}

func newTokenEnv(t *testing.T) (*env, *tokenGitHub) {
	t.Helper()
	g := &tokenGitHub{}
	server := httptest.NewServer(g)
	t.Cleanup(server.Close)
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	client, err := github.NewClient(github.ClientOptions{AppID: "2", APIURL: server.URL,
		Key: pem.EncodeToMemory(&pem.Block{Type: "RSA PRIVATE KEY", Bytes: x509.MarshalPKCS1PrivateKey(key)})})
	if err != nil {
		t.Fatal(err)
	}
	return newEnv(t, Options{SessionTokens: client.SessionToken}), g
}

func (e *env) enqueueRole(number int, role, schema string) {
	e.t.Helper()
	err := e.store.InTx(e.ctx, func(ctx context.Context, tx store.Tx) error {
		_, err := e.store.EnqueueJob(ctx, tx, store.JobSpec{
			User: "owner", Item: store.ItemRef{Repo: repo, Number: number},
			Session: protocol.Session{Role: role, Prompt: "Do it.", Ref: "main", Base: "main", Tier: "standard",
				Harness: "claude", ResultSchema: schema},
		})
		return err
	})
	if err != nil {
		e.t.Fatal(err)
	}
}

func (e *env) newToken(token string, lease protocol.Lease, job string) (int, protocol.TokenResponse, string) {
	e.t.Helper()
	status, data := e.post(protocol.PathToken, token, protocol.TokenRequest{Header: header, Lease: lease, JobID: job})
	var resp protocol.TokenResponse
	if status == http.StatusOK {
		if err := protocol.Decode(data, &resp); err != nil {
			e.t.Fatal(err)
		}
	}
	return status, resp, string(data)
}

// holdsNoToken fails when the log or a row of the store has a token.
func (e *env) holdsNoToken() {
	e.t.Helper()
	if strings.Contains(e.log.String(), "ghs_") {
		e.t.Errorf("a token is in the log:\n%s", e.log.String())
	}
	rows, err := e.pool.Query(e.ctx, `SELECT quote_ident(table_name) FROM information_schema.tables WHERE table_schema = current_schema() AND table_type = 'BASE TABLE'`)
	if err != nil {
		e.t.Fatal(err)
	}
	var tables []string
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			e.t.Fatal(err)
		}
		tables = append(tables, name)
	}
	if len(tables) == 0 {
		e.t.Fatal("no tables")
	}
	for _, table := range tables {
		var n int
		if err := e.pool.QueryRow(e.ctx, `SELECT count(*) FROM `+table+` t WHERE t::text LIKE '%ghs\_%'`).Scan(&n); err != nil {
			e.t.Fatal(err)
		}
		if n != 0 {
			e.t.Errorf("a token is in the table %s", table)
		}
	}
}

func TestAJobCarriesATokenForItsRole(t *testing.T) {
	t.Parallel()
	e, g := newTokenEnv(t)
	worker := e.worker("owner", "laptop", 4, repo)
	for i, c := range []struct{ role, schema, access string }{
		{"implement", "pull_request", "write"}, {"fix", "commits", "write"},
		{"repair", "verdict", "write"}, {"review", "verdict", "read"},
	} {
		e.enqueueRole(i+1, c.role, c.schema)
		job := e.pull(worker, 1)
		if job == nil || job.GitHubToken == nil || job.GitHubToken.Token != fmt.Sprintf("ghs_%d", i+1) ||
			!job.GitHubToken.ExpiresAt.Equal(start.Add(time.Hour)) {
			t.Fatalf("%s: job %+v", c.role, job)
		}
		g.set(func() {
			if g.asked["contents"] != c.access || g.asked["pull_requests"] != c.access {
				t.Errorf("%s asked for %v", c.role, g.asked)
			}
		})
	}
	e.holdsNoToken()
}

func TestOnlyTheHolderOfTheLeaseGetsANewToken(t *testing.T) {
	t.Parallel()
	e, _ := newTokenEnv(t)
	holder := e.worker("owner", "laptop", 2, repo)
	other := e.worker("owner", "server", 2, repo)
	e.enqueueRole(1, "implement", "pull_request")
	e.enqueueRole(2, "implement", "pull_request")
	first, second := e.pull(holder, 2), e.pull(holder, 1)

	status, resp, _ := e.newToken(holder, leaseOf(first), first.JobID)
	if status != http.StatusOK || resp.Status != protocol.StatusOK || resp.GitHubToken.Token != "ghs_3" {
		t.Fatalf("holder: %d %+v", status, resp)
	}
	stale := leaseOf(first)
	stale.FencingToken++
	for name, c := range map[string]struct {
		worker string
		lease  protocol.Lease
		job    string
	}{
		"without the lease":    {other, leaseOf(first), first.JobID},
		"with no lease of us":  {holder, protocol.Lease{LeaseID: "lease-999", FencingToken: 1}, first.JobID},
		"with a stale fencing": {holder, stale, first.JobID},
		"for another job":      {holder, leaseOf(first), second.JobID},
	} {
		status, resp, body := e.newToken(c.worker, c.lease, c.job)
		if status != http.StatusOK || resp.Status != protocol.StatusLeaseLost || strings.Contains(body, "ghs_") {
			t.Errorf("%s: %d %s", name, status, body)
		}
	}
	e.clock.Advance(time.Hour)
	_, resp, body := e.newToken(holder, leaseOf(first), first.JobID)
	if resp.Status != protocol.StatusLeaseLost || strings.Contains(body, "ghs_") {
		t.Errorf("with a lost lease: %s", body)
	}
	e.holdsNoToken()
}

func TestAJobWaitsWhenGitHubGivesNoToken(t *testing.T) {
	t.Parallel()
	e, g := newTokenEnv(t)
	worker := e.worker("owner", "laptop", 4, repo)
	e.enqueueRole(1, "implement", "pull_request")
	g.set(func() { g.broken = true })
	if job := e.pull(worker, 1); job != nil {
		t.Fatalf("job %+v", job)
	}
	if log := e.log.String(); !strings.Contains(log, "no token of the session app") || !strings.Contains(log, "HTTP 500") {
		t.Errorf("the reason is not logged:\n%s", log)
	}
	// Another role, which GitHub was not asked for yet, is tried on its own.
	g.set(func() { g.broken = false })
	e.enqueueRole(2, "review", "verdict")
	if job := e.pull(worker, 1); job == nil || job.Session.Role != "review" {
		t.Fatalf("job %+v", job)
	}
	if job := e.pull(worker, 1); job != nil {
		t.Fatalf("GitHub was asked again at once: %+v", job)
	}
	e.clock.Advance(sessionTokenRetry)
	job := e.pull(worker, 1)
	if job == nil || job.Session.Role != "implement" || job.GitHubToken == nil {
		t.Fatalf("the job is lost: %+v", job)
	}

	g.set(func() { g.broken = true })
	status, _, body := e.newToken(worker, leaseOf(job), job.JobID)
	if status != http.StatusServiceUnavailable || strings.Contains(body, "ghs_") {
		t.Errorf("renewal: %d %s", status, body)
	}
	e.holdsNoToken()
}

func TestWithoutASessionAppAJobCarriesNoToken(t *testing.T) {
	t.Parallel()
	e := newEnv(t, Options{})
	worker := e.worker("owner", "laptop", 1, repo)
	e.enqueue(1)
	_, data := e.post(protocol.PathPull, worker, protocol.PullRequest{Header: header, FreeSlots: 1, Accounts: []protocol.Account{}})
	var resp protocol.PullResponse
	if err := protocol.Decode(data, &resp); err != nil {
		t.Fatal(err)
	}
	if resp.Job == nil || strings.Contains(string(data), "github_token") {
		t.Fatalf("pull: %s", data)
	}
	if status, _, _ := e.newToken(worker, leaseOf(resp.Job), resp.Job.JobID); status != http.StatusNotFound {
		t.Errorf("status %d", status)
	}
}
