package github

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strconv"
	"testing"
	"time"
)

func TestAnUnchangedAnswerIsReadFromTheCache(t *testing.T) {
	f := newFake(t)
	f.ready(body7)
	f.pulls()
	f.bugs()
	s, _ := newSource(t, f)
	reconcile(t, s)
	s.client.TakeCounts()
	reconcile(t, s)
	var calls, notModified int
	for _, n := range s.client.TakeCounts() {
		if n.Token != "installation:gravionlabs/sandbox" {
			t.Errorf("token %q", n.Token)
		}
		calls, notModified = calls+n.Calls, notModified+n.NotModified
		if n.Route == "GET /repos/{repo}/issues/{n}/comments" && (n.Calls != 1 || n.NotModified != 1) {
			t.Errorf("comments: %+v", n)
		}
	}
	if calls == 0 || calls != notModified {
		t.Errorf("%d calls, %d of them 304", calls, notModified)
	}
}

func TestTheTokenIsRenewedBeforeItExpires(t *testing.T) {
	f := newFake(t)
	f.set("/issues/7", issueJSON(7, "open", "x"))
	c := newAppClient(t, f)
	read := func() {
		t.Helper()
		if _, err := c.issue(context.Background(), repo, 7); err != nil {
			t.Fatal(err)
		}
	}
	read()
	f.advance(49 * time.Minute)
	read()
	if f.tokens != 1 {
		t.Fatalf("%d tokens after 49 minutes, want 1", f.tokens)
	}
	f.advance(2 * time.Minute)
	read()
	if f.tokens != 2 {
		t.Errorf("%d tokens after 51 minutes, want 2", f.tokens)
	}
}

func TestARefusedTokenIsReplacedOnce(t *testing.T) {
	f := newFake(t)
	f.set("/issues/7", issueJSON(7, "open", "x"))
	refused := 0
	f.override = func(w http.ResponseWriter, r *http.Request) bool {
		if r.Header.Get("Authorization") == "Bearer ghs_1" {
			refused++
			w.WriteHeader(http.StatusUnauthorized)
			return true
		}
		return false
	}
	if _, err := newAppClient(t, f).issue(context.Background(), repo, 7); err != nil || refused != 1 || f.tokens != 2 {
		t.Errorf("err %v, refused %d, tokens %d", err, refused, f.tokens)
	}
}

func TestPagesAreFollowedOnTheAPIOnly(t *testing.T) {
	f := newFake(t)
	next := f.server.URL + "/repos/" + repo + "/tags?page=2"
	f.override = func(w http.ResponseWriter, r *http.Request) bool {
		if r.URL.RequestURI() != "/repos/"+repo+"/tags?per_page=100" {
			return false
		}
		w.Header().Set("Link", "<"+next+">; rel=\"next\"")
		fmt.Fprint(w, `[{"name":"v1.9.0"}]`)
		return true
	}
	f.set("/tags?page=2", []m{{"name": "v1.10.0"}, {"name": "v2.0.0-rc.1"}, {"name": "v2"}})
	c := newAppClient(t, f)
	if tag, err := NewRequirements(c).newestRelease(context.Background(), repo); err != nil || tag != "v1.10.0" {
		t.Errorf("tag %q, %v", tag, err)
	}
	next = "https://elsewhere.example/steal"
	if _, err := NewRequirements(c).newestRelease(context.Background(), repo); err == nil {
		t.Error("a next page on another host was followed")
	}
}

func TestARateLimitIsWaitedOut(t *testing.T) {
	answers := map[string]struct {
		status int
		header map[string]string
		body   string
		wait   time.Duration
	}{
		"primary":     {403, map[string]string{"X-RateLimit-Remaining": "0", "X-RateLimit-Reset": "RESET"}, "{}", 20 * time.Minute},
		"retry after": {429, map[string]string{"Retry-After": "90"}, "{}", 90 * time.Second},
		"secondary":   {403, nil, `{"message":"You have exceeded a secondary rate limit"}`, time.Minute},
	}
	for name, a := range answers {
		t.Run(name, func(t *testing.T) {
			f := newFake(t)
			f.ready(body7)
			f.pulls()
			s, log := newSource(t, f)
			limited := true
			f.override = func(w http.ResponseWriter, r *http.Request) bool {
				if !limited || r.URL.Path != "/repos/"+repo+"/issues" {
					return false
				}
				for k, v := range a.header {
					if v == "RESET" {
						v = strconv.FormatInt(f.now.Add(a.wait).Unix(), 10)
					}
					w.Header().Set(k, v)
				}
				w.WriteHeader(a.status)
				fmt.Fprint(w, a.body)
				return true
			}
			err := s.Reconcile(context.Background())
			var limit *RateLimitError
			if !errors.As(err, &limit) {
				t.Fatalf("err = %v", err)
			}
			if got := s.wait(err, time.Second); got != a.wait {
				t.Errorf("wait = %s, want %s", got, a.wait)
			}
			// Nothing is sent before the reset.
			sent := len(f.calls)
			f.advance(a.wait - time.Second)
			if err := s.Reconcile(context.Background()); !errors.As(err, &limit) || len(f.calls) != sent {
				t.Errorf("before the reset: %v, %d more calls", err, len(f.calls)-sent)
			}
			limited = false
			f.advance(time.Second)
			reconcile(t, s)
			equal(t, log.keys(), accepted(hash7))
		})
	}
}

func TestAForbiddenAnswerIsNoRateLimit(t *testing.T) {
	f := newFake(t)
	f.override = func(w http.ResponseWriter, r *http.Request) bool {
		if r.URL.Path != "/repos/"+repo+"/issues/7" {
			return false
		}
		w.WriteHeader(http.StatusForbidden)
		fmt.Fprint(w, `{"message":"Resource not accessible by integration"}`)
		return true
	}
	_, err := newAppClient(t, f).issue(context.Background(), repo, 7)
	var limit *RateLimitError
	if err == nil || errors.As(err, &limit) {
		t.Errorf("err = %v", err)
	}
}

func TestAFailedItemDoesNotStopTheOthers(t *testing.T) {
	f := newFake(t)
	f.ready(body7)
	f.pulls()
	f.set("/issues?state=open&labels=ready&per_page=100",
		[]m{issueJSON(5, "open", "x", "ready"), issueJSON(7, "open", body7, "ready")})
	f.override = func(w http.ResponseWriter, r *http.Request) bool {
		if r.URL.Path != "/repos/"+repo+"/issues/5" {
			return false
		}
		w.WriteHeader(http.StatusBadGateway)
		return true
	}
	s, log := newSource(t, f)
	if err := s.Reconcile(context.Background()); err == nil {
		t.Error("the failure is not reported")
	}
	equal(t, log.keys(), accepted(hash7))
}

func TestRequiresHoldsBackUntilMet(t *testing.T) {
	const upstream = "/repos/GravionLabs/upstream"
	put := func(f *fake, path string, v any) {
		data, _ := json.Marshal(v)
		f.bodies[path] = string(data)
	}
	feature := func(f *fake) {
		put(f, upstream+"/issues/3", m{"number": 3, "title": "[Feature] y", "state": "closed", "state_reason": "completed"})
		put(f, upstream+"/issues/3/sub_issues?per_page=100", []m{{
			"number": 4, "title": "[PBI] z", "state": "closed", "closed_at": "2026-12-01T00:00:00Z",
			"repository_url": "https://api.github.com/repos/GravionLabs/upstream", "milestone": m{"title": "M2 (1.2.0)"},
		}})
	}
	tests := map[string]struct {
		body, parent string
		setup        func(f *fake)
		accepts      bool
	}{
		"milestone open": {body: "Requires: GravionLabs/upstream@M002 released", setup: func(f *fake) {
			put(f, upstream+"/milestones?state=all&per_page=100", []m{{"title": "M2 Topic", "state": "open"}})
		}},
		"milestone closed": {body: "- Requires: `GravionLabs/upstream@M002 rc`", setup: func(f *fake) {
			put(f, upstream+"/milestones?state=all&per_page=100", []m{{"title": "M2 Topic", "state": "closed"}})
		}, accepts: true},
		"of the Feature": {parent: "Requires: GravionLabs/upstream#3"},
		"feature tagged": {body: "Requires: GravionLabs/upstream#3", setup: func(f *fake) {
			feature(f)
			put(f, upstream+"/git/ref/tags/v1.2.0", m{"ref": "refs/tags/v1.2.0"})
		}, accepts: true},
		"feature in a release by its commit": {body: "Requires: GravionLabs/upstream#3", setup: func(f *fake) {
			feature(f)
			f.graphql = `{"data":{"repository":{"issue":null},"search":{"nodes":[{"title":"feat (#4)","mergeCommit":{"oid":"abc"}}]}}}`
			put(f, upstream+"/tags?per_page=100", []m{{"name": "v1.1.0"}})
			put(f, upstream+"/compare/v1.1.0...abc?per_page=1", m{"status": "behind"})
		}, accepts: true},
		"feature not yet released": {body: "Requires: GravionLabs/upstream#3", setup: func(f *fake) {
			feature(f)
			f.graphql = `{"data":{"repository":{"issue":null},"search":{"nodes":[]}}}`
		}},
		"an example only":   {body: "<!-- Requires: GravionLabs/upstream#3 -->\n```\nRequires: a/b#1\n```", accepts: true},
		"not a requirement": {body: "Requires: a person\nRequires: ../x#1", accepts: true},
	}
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			f := newFake(t)
			f.ready(tt.body)
			if tt.parent != "" {
				f.set("/issues/7/parent", m{"number": 1, "title": "[Feature] p", "body": tt.parent})
			}
			if tt.setup != nil {
				tt.setup(f)
			}
			s, log := newSource(t, f)
			if code := deliver(t, s, "issues", "issues_labeled.json", secret); code != http.StatusOK {
				t.Fatalf("code %d", code)
			}
			var want []string
			if tt.accepts {
				want = []string{accepted(bodyHash(tt.body))}
			}
			if got := log.keys(); !slices.Equal(got, want) {
				t.Errorf("events = %q, want %q", got, want)
			}
		})
	}
}

func TestPullState(t *testing.T) {
	f := newFake(t)
	node := func(oid, contexts string, more bool) string {
		return fmt.Sprintf(`{"data":{"repository":{"pullRequest":{"state":"OPEN","headRefOid":%q,"mergeable":"MERGEABLE",
			"commits":{"nodes":[{"commit":{"oid":%q,"statusCheckRollup":{"state":"PENDING","contexts":{"pageInfo":{"hasNextPage":%t},
			"nodes":[%s]}}}}]}}}}}`, sha1, oid, more, contexts)
	}
	f.graphql = node(sha1, `{"__typename":"CheckRun","name":"verify","status":"COMPLETED","conclusion":"SUCCESS"},
		{"__typename":"StatusContext","context":"ci","state":"PENDING"}`, false)
	c := newAppClient(t, f)
	got, err := pullsOf(c).PullState(context.Background(), repo, 9)
	if err != nil {
		t.Fatal(err)
	}
	want := []Check{{Name: "verify", Status: "COMPLETED", Conclusion: "SUCCESS"}, {Name: "ci", Status: "IN_PROGRESS"}}
	if got.Head != sha1 || got.State != "OPEN" || got.Mergeable != "MERGEABLE" || got.Rollup != "PENDING" || !slices.Equal(got.Checks, want) {
		t.Errorf("state = %+v", got)
	}
	if n := f.count("POST /graphql"); n != 1 {
		t.Errorf("%d queries, want 1", n)
	}
	for name, answer := range map[string]string{
		"more checks":    node(sha1, "", true),
		"another commit": node(sha2, "", false),
		"no pull":        `{"data":{"repository":{"pullRequest":null}}}`,
		"an error":       `{"errors":[{"type":"FORBIDDEN","message":"no"}]}`,
	} {
		f.graphql = answer
		if _, err := pullsOf(c).PullState(context.Background(), repo, 9); err == nil {
			t.Errorf("%s was accepted", name)
		}
	}
	f.graphql = `{"errors":[{"type":"RATE_LIMITED","message":"slow down"}]}`
	var limit *RateLimitError
	if _, err := pullsOf(c).PullState(context.Background(), repo, 9); !errors.As(err, &limit) {
		t.Errorf("err = %v", err)
	}
}

func TestNewClientRefusesAWrongKey(t *testing.T) {
	for _, key := range []string{"", "not a key", "-----BEGIN RSA PRIVATE KEY-----\nAAAA\n-----END RSA PRIVATE KEY-----\n"} {
		if _, err := NewClient(ClientOptions{AppID: "1", Key: []byte(key)}); err == nil {
			t.Errorf("%q was accepted", key)
		}
	}
	if _, err := NewClient(ClientOptions{Key: testKey()}); err == nil {
		t.Error("no app id was accepted")
	}
}
