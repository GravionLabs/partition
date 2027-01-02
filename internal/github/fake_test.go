package github

import (
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/x509"
	"encoding/hex"
	"encoding/json"
	"encoding/pem"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/GravionLabs/partition/internal/events"
	"github.com/GravionLabs/partition/internal/store"
)

const (
	repo   = "GravionLabs/sandbox"
	sha1   = "1111111111111111111111111111111111111111"
	sha2   = "2222222222222222222222222222222222222222"
	body7  = "## Acceptance\r\n- it works\r\n"
	secret = "hook-secret"
)

var testKey = sync.OnceValue(func() []byte {
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		panic(err)
	}
	return pem.EncodeToMemory(&pem.Block{Type: "RSA PRIVATE KEY", Bytes: x509.MarshalPKCS1PrivateKey(key)})
})

// fake is GitHub: a body per request URI, with ETags and 304.
type fake struct {
	t      *testing.T
	server *httptest.Server

	mu       sync.Mutex
	bodies   map[string]string
	graphql  string
	override func(w http.ResponseWriter, r *http.Request) bool
	// hold, when set, runs before a request is served, without the lock: it may
	// hold one up while others are served.
	hold    func(r *http.Request)
	calls   []string
	asked   []string
	tokens  int
	expires time.Duration
	now     time.Time
}

func (f *fake) Now() time.Time {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.now
}

func (f *fake) advance(d time.Duration) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.now = f.now.Add(d)
}

func newFake(t *testing.T) *fake {
	f := &fake{t: t, bodies: map[string]string{}, expires: time.Hour, now: time.Date(2026, 12, 19, 12, 0, 0, 0, time.UTC)}
	f.server = httptest.NewServer(http.HandlerFunc(f.serve))
	t.Cleanup(f.server.Close)
	return f
}

func (f *fake) serve(w http.ResponseWriter, r *http.Request) {
	if f.hold != nil {
		f.hold(r)
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	uri := r.URL.RequestURI()
	f.calls = append(f.calls, r.Method+" "+uri)
	if f.override != nil && f.override(w, r) {
		return
	}
	switch {
	case uri == "/app":
		fmt.Fprint(w, `{"slug":"partition","html_url":"https://github.com/apps/partition"}`)
		return
	case strings.HasSuffix(uri, "/installation"):
		fmt.Fprint(w, `{"id":5,"permissions":{"issues":"write","contents":"write","pull_requests":"write","checks":"read","members":"read"}}`)
		return
	case uri == "/app/installations/5/access_tokens":
		body, _ := io.ReadAll(r.Body)
		var asked struct {
			Permissions map[string]string `json:"permissions"`
		}
		_ = json.Unmarshal(body, &asked)
		writeIssues := len(asked.Permissions) == 1 && asked.Permissions["issues"] == "write"
		merge := len(asked.Permissions) == 2 && asked.Permissions["contents"] == "write" && asked.Permissions["pull_requests"] == "write"
		workflows := len(asked.Permissions) == 3 && asked.Permissions["contents"] == "write" && asked.Permissions["pull_requests"] == "write" &&
			asked.Permissions["workflows"] == "write"
		actions := len(asked.Permissions) == 1 && asked.Permissions["actions"] == "write"
		pulls := len(asked.Permissions) == 1 && asked.Permissions["pull_requests"] == "write"
		statuses := len(asked.Permissions) == 1 && asked.Permissions["statuses"] == "write"
		for p, level := range asked.Permissions {
			if p == "members" || (level != "read" && !writeIssues && !merge && !workflows && !actions && !pulls && !statuses) {
				f.t.Errorf("the token asks for %s", body)
			}
		}
		f.asked = append(f.asked, string(body))
		f.tokens++
		w.WriteHeader(http.StatusCreated)
		fmt.Fprintf(w, `{"token":"ghs_%d","expires_at":%q}`, f.tokens, f.now.Add(f.expires).Format(time.RFC3339))
		return
	}
	if auth := r.Header.Get("Authorization"); !strings.HasPrefix(auth, "Bearer ghs_") && auth != "Bearer "+personToken {
		f.t.Errorf("%s was not read with an installation token", uri)
	}
	if uri == "/graphql" {
		fmt.Fprint(w, f.graphql)
		return
	}
	body, ok := f.bodies[uri]
	if !ok {
		w.WriteHeader(http.StatusNotFound)
		return
	}
	sum := sha256.Sum256([]byte(body))
	etag := `"` + hex.EncodeToString(sum[:8]) + `"`
	w.Header().Set("ETag", etag)
	if r.Header.Get("If-None-Match") == etag {
		w.WriteHeader(http.StatusNotModified)
		return
	}
	fmt.Fprint(w, body)
}

func (f *fake) set(path string, value any) {
	f.t.Helper()
	data, err := json.Marshal(value)
	if err != nil {
		f.t.Fatal(err)
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	f.bodies["/repos/"+repo+path] = string(data)
}

func (f *fake) count(prefix string) int {
	f.mu.Lock()
	defer f.mu.Unlock()
	n := 0
	for _, c := range f.calls {
		if strings.HasPrefix(c, prefix) {
			n++
		}
	}
	return n
}

type m = map[string]any

func issueJSON(number int, state, body string, labels ...string) m {
	names := []m{}
	for _, l := range labels {
		names = append(names, m{"name": l})
	}
	return m{"number": number, "title": "[PBI] feat: x", "created_at": "2026-12-01T00:00:00Z", "state": state, "body": body, "labels": names,
		"repository_url": "https://api.github.com/repos/" + repo}
}

func markJSON(body, association, login string) m {
	return m{"body": "<!-- ready: sha256=" + bodyHash(body) + " -->\nReady.", "author_association": association,
		"user": m{"login": login}}
}

// byApp makes what is given the work of the app of the test client, when a bot
// did it.
func byApp(v m) m {
	for _, key := range []string{"user", "actor"} {
		if who, ok := v[key].(m); ok && who["type"] == "Bot" {
			v["performed_via_github_app"] = m{"id": 1}
		}
	}
	return v
}

func pullJSON(number int, state, head string) m {
	return m{"number": number, "state": state, "body": "Closes #7", "head": m{"sha": head, "ref": "feat/7-x",
		"repo": m{"full_name": repo}}, "base": m{"ref": "release/next"}}
}

// ready sets up issue 7 as accepted by the owner and not held back.
func (f *fake) ready(body string, labels ...string) {
	labels = append([]string{"ready"}, labels...)
	f.set("/issues?state=open&labels=ready&per_page=100", []m{issueJSON(7, "open", body, labels...)})
	f.set("/issues/7", issueJSON(7, "open", body, labels...))
	f.set("/issues/7/comments?per_page=100", []m{markJSON(body, "OWNER", "owner")})
	f.set("/collaborators/owner/permission", m{"permission": "admin"})
	f.set("/issues/7/dependencies/blocked_by?per_page=100", []m{})
}

func (f *fake) pulls(open ...m) {
	if open == nil {
		open = []m{}
	}
	f.set("/pulls?state=open&per_page=100", open)
}

// memory is an event log in memory with the rules of the store.
type memory struct {
	mu     sync.Mutex
	events []store.NewEvent
	fail   bool
}

func (l *memory) AppendEvent(_ context.Context, ev store.NewEvent) (int64, bool, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.fail {
		return 0, false, errors.New("the database is down")
	}
	for i, old := range l.events {
		if old.Source == ev.Source && old.Key == ev.Key {
			return int64(i + 1), true, nil
		}
	}
	l.events = append(l.events, ev)
	return int64(len(l.events)), false, nil
}

func (l *memory) LatestPerSubject(_ context.Context, source, repo string, types ...string) (map[int]store.Event, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	latest := map[int]store.Event{}
	for i, ev := range l.events {
		rest, ok := strings.CutPrefix(ev.Key, repo+"#")
		number, _, _ := strings.Cut(rest, "/")
		n, err := strconv.Atoi(number)
		if ok && err == nil && ev.Source == source && slices.Contains(types, ev.Type) {
			latest[n] = store.Event{Position: int64(i + 1), Key: ev.Key, Type: ev.Type, Item: ev.Item, Payload: ev.Payload}
		}
	}
	return latest, nil
}

func (l *memory) EventByKey(_ context.Context, source, key string) (*store.Event, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	for i, ev := range l.events {
		if ev.Source == source && ev.Key == key {
			return &store.Event{Position: int64(i + 1), Key: ev.Key, Type: ev.Type, Item: ev.Item, Payload: ev.Payload}, nil
		}
	}
	return nil, nil
}

func (l *memory) RepoEventsSince(_ context.Context, source, typ string, _ time.Time) ([]store.Event, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	var out []store.Event
	for i, ev := range l.events {
		if ev.Source == source && ev.Type == typ && ev.Item == nil {
			out = append(out, store.Event{Position: int64(i + 1), Key: ev.Key, Type: ev.Type, Payload: ev.Payload})
		}
	}
	return out, nil
}

// keys lists type and key of the stored events.
func (l *memory) keys() []string {
	l.mu.Lock()
	defer l.mu.Unlock()
	var out []string
	for _, ev := range l.events {
		// The record of the calls is no event of GitHub.
		if ev.Type == store.EventGitHubCalls {
			continue
		}
		if ev.Source != events.SourceGitHub {
			panic("source " + ev.Source)
		}
		out = append(out, ev.Type+" "+ev.Key)
	}
	return out
}

func newAppClient(t *testing.T, f *fake) *Client {
	t.Helper()
	c, err := NewClient(ClientOptions{AppID: "1", Key: testKey(), APIURL: f.server.URL, Now: f.Now})
	if err != nil {
		t.Fatal(err)
	}
	return c
}

// checksOf returns the checks of a client without merge trains.
func checksOf(c *Client) *Checks { return NewChecks(c, nil) }

// pullsOf returns the pull requests of a client without merge trains.
func pullsOf(c *Client) *Pulls { return NewPulls(checksOf(c)) }

// issuesOf returns the issues of a client with requirements that remember
// nothing yet.
func issuesOf(c *Client) *Issues { return NewIssues(NewRequirements(c)) }

func newSource(t *testing.T, f *fake) (*Source, *memory) {
	t.Helper()
	log := &memory{}
	c := newAppClient(t, f)
	s, err := NewSource(checksOf(c), issuesOf(c), log, []string{repo}, nil)
	if err != nil {
		t.Fatal(err)
	}
	return s, log
}

// deliver posts a payload of testdata, or the value, to the webhook signed
// with the key.
func deliver(t *testing.T, s *Source, event string, payload any, key string) int {
	t.Helper()
	var body []byte
	var err error
	if name, ok := payload.(string); ok {
		body, err = os.ReadFile("testdata/" + name)
	} else {
		body, err = json.Marshal(payload)
	}
	if err != nil {
		t.Fatal(err)
	}
	req := httptest.NewRequest(http.MethodPost, WebhookPath, strings.NewReader(string(body)))
	req.Header.Set("X-GitHub-Event", event)
	if key != "" {
		mac := hmac.New(sha256.New, []byte(key))
		mac.Write(body)
		req.Header.Set("X-Hub-Signature-256", "sha256="+hex.EncodeToString(mac.Sum(nil)))
	}
	rec := httptest.NewRecorder()
	s.Webhook([]byte(secret)).ServeHTTP(rec, req)
	return rec.Code
}

func reconcile(t *testing.T, s *Source) {
	t.Helper()
	if err := s.Reconcile(context.Background()); err != nil {
		t.Fatal(err)
	}
}

func equal(t *testing.T, got []string, want ...string) {
	t.Helper()
	if !slices.Equal(got, want) {
		t.Errorf("events:\n got %q\nwant %q", got, want)
	}
}
