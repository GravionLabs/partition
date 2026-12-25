package github

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/GravionLabs/partition/internal/protocol"
	"github.com/GravionLabs/partition/internal/store"
)

// healthy sets up a repository that every read succeeds for.
func (f *fake) healthy() {
	f.ready(body7)
	f.pulls()
	f.set(bugsPath, []m{})
}

// answering answers every request whose path ends in suffix with status.
func answering(suffix string, status int, header map[string]string, body string) func(http.ResponseWriter, *http.Request) bool {
	return func(w http.ResponseWriter, r *http.Request) bool {
		if !strings.HasSuffix(r.URL.Path, suffix) {
			return false
		}
		for name, value := range header {
			w.Header().Set(name, value)
		}
		w.WriteHeader(status)
		fmt.Fprint(w, body)
		return true
	}
}

func (f *fake) fail(override func(http.ResponseWriter, *http.Request) bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.override = override
}

func failedRead(t *testing.T, s *Source) {
	t.Helper()
	if err := s.Reconcile(context.Background()); err == nil {
		t.Fatal("the read did not fail")
	}
}

// oneUnreadable is the only entry of the repository.
func oneUnreadable(t *testing.T, s *Source) store.UnreadableRepo {
	t.Helper()
	got := s.UnreadableOf([]string{repo})
	if len(got) != 1 {
		t.Fatalf("unreadable %+v", got)
	}
	return got[0]
}

func TestAFailedReadNamesItsCode(t *testing.T) {
	for name, c := range map[string]struct {
		base         string
		override     func(http.ResponseWriter, *http.Request) bool
		code, branch string
	}{
		"the base branch is gone":  {base: "release/next", code: protocol.UnreadableBaseBranchMissing, branch: "release/next"},
		"the app is not installed": {override: answering("/installation", 404, nil, ""), code: protocol.UnreadableNotReachable},
		"the repository is gone":   {override: answering("/pulls", 404, nil, ""), code: protocol.UnreadableNotReachable},
		"gone, with a base":        {base: "release/next", override: answering("/installation", 404, nil, ""), code: protocol.UnreadableNotReachable},
		"the app may not read it":  {override: answering("/pulls", 403, nil, `{"message":"Resource not accessible"}`), code: protocol.UnreadableNoPermission},
		"the base may not be read": {base: "release/next", override: answering("/release/next", 403, nil, ""), code: protocol.UnreadableNoPermission},
		"an item is not read":      {override: answering("/issues/7", 500, nil, ""), code: protocol.UnreadableReadFailed},
		"the server fails":         {override: answering("/pulls", 502, nil, ""), code: protocol.UnreadableReadFailed},
		"the checks are not found": {base: "main", override: answering("/check-runs", 404, nil, ""), code: protocol.UnreadableReadFailed},
	} {
		t.Run(name, func(t *testing.T) {
			f := newFake(t)
			f.healthy()
			if c.base == "main" {
				f.set("/git/ref/heads/main", m{"object": m{"sha": sha1}})
			}
			f.override = c.override
			s, _ := newSource(t, f)
			s.UseBases(func(string) string { return c.base })

			failedRead(t, s)

			got := oneUnreadable(t, s)
			want := store.UnreadableRepo{Repo: repo, Code: c.code, Reason: unreadableReasons[c.code], Branch: c.branch, Since: f.Now()}
			if got != want || got.Reason == "" {
				t.Errorf("got %+v, want %+v", got, want)
			}
		})
	}
}

func TestARefusedQueryIsNoPermission(t *testing.T) {
	err := errors.Join(errors.New("other"), fmt.Errorf("x: %w", &graphqlError{name: "q", kind: "FORBIDDEN"}))
	if code, _ := unreadableCode(err); code != protocol.UnreadableNoPermission {
		t.Errorf("code %s", code)
	}
}

func TestAnUnreadableEntryLastsUntilAReadWithoutAnError(t *testing.T) {
	f := newFake(t)
	f.healthy()
	s, _ := newSource(t, f)
	reconcile(t, s)
	if got := s.UnreadableOf([]string{repo}); len(got) != 0 {
		t.Fatalf("unreadable %+v", got)
	}

	f.fail(answering("/pulls", 500, nil, ""))
	f.advance(time.Minute)
	failedRead(t, s)
	first := f.Now()
	if got := oneUnreadable(t, s); !got.Since.Equal(first) {
		t.Errorf("since %v", got.Since)
	}

	// A read at once after a wake, failing for another reason.
	f.fail(answering("/pulls", 403, nil, ""))
	f.advance(time.Minute)
	s.Wake(repo)
	if err := s.reconcileWoken(context.Background()); err == nil {
		t.Fatal("no error")
	}
	if got := oneUnreadable(t, s); !got.Since.Equal(first) || got.Code != protocol.UnreadableNoPermission {
		t.Errorf("entry %+v, first at %v", got, first)
	}

	f.fail(nil)
	reconcile(t, s)
	if got := s.UnreadableOf([]string{repo}); len(got) != 0 {
		t.Errorf("after a good read %+v", got)
	}

	f.fail(answering("/pulls", 500, nil, ""))
	f.advance(time.Minute)
	failedRead(t, s)
	if got := oneUnreadable(t, s); !got.Since.Equal(f.Now()) {
		t.Errorf("a new row of failures since %v", got.Since)
	}
}

func TestARateLimitAndACanceledReadChangeNoUnreadableEntry(t *testing.T) {
	limit := answering("/pulls", 429, map[string]string{"Retry-After": "60"}, "")
	canceled, cancel := context.WithCancel(context.Background())
	cancel()
	f := newFake(t)
	f.healthy()
	s, _ := newSource(t, f)
	reconcile(t, s)

	interrupted := func() {
		t.Helper()
		f.fail(limit)
		var hit *RateLimitError
		if err := s.Reconcile(context.Background()); !errors.As(err, &hit) {
			t.Fatalf("no rate limit: %v", err)
		}
		f.advance(2 * time.Minute)
		f.fail(nil)
		if err := s.Reconcile(canceled); err == nil {
			t.Fatal("the canceled read did not fail")
		}
	}
	interrupted()
	if got := s.UnreadableOf([]string{repo}); len(got) != 0 {
		t.Errorf("added %+v", got)
	}

	f.fail(answering("/pulls", 500, nil, ""))
	failedRead(t, s)
	before := oneUnreadable(t, s)
	interrupted()
	if got := oneUnreadable(t, s); got != before {
		t.Errorf("changed to %+v from %+v", got, before)
	}
}

// changeable are the repositories of a source with repo that can be switched
// off.
type changeable struct {
	fixed
	off *bool
}

func (c changeable) Accepting(string) bool { return !*c.off }

func TestARepositorySwitchedOffHasNoUnreadableEntry(t *testing.T) {
	f := newFake(t)
	f.healthy()
	s, _ := newSource(t, f)
	off := false
	set := changeable{fixed{s}, &off}
	s.UseRepositories(func() Repositories { return set })
	broken := answering("/pulls", 500, nil, "")

	for name, forget := range map[string]func(){
		"seen by a change": func() { s.KeepUnreadable(set) },
		"seen by a read":   func() { failedRead(t, s) },
	} {
		off = false
		f.fail(broken)
		failedRead(t, s)
		oneUnreadable(t, s)

		off = true
		forget()
		if got := s.UnreadableOf([]string{repo}); len(got) != 0 {
			t.Errorf("%s: switched off %+v", name, got)
		}
		off = false
		if got := s.UnreadableOf([]string{repo}); len(got) != 0 {
			t.Errorf("%s: added again %+v", name, got)
		}
	}
}

// The read that runs during a change still has the repositories of before.
func TestAReadThatEndsAfterARepositoryWasSwitchedOffAddsNoEntry(t *testing.T) {
	f := newFake(t)
	f.healthy()
	s, _ := newSource(t, f)
	off := true
	s.KeepUnreadable(changeable{fixed{s}, &off})
	f.fail(answering("/pulls", 500, nil, ""))

	failedRead(t, s)

	if got := s.UnreadableOf([]string{repo}); len(got) != 0 {
		t.Errorf("unreadable %+v", got)
	}
}

func TestTheReasonOfAnUnreadableRepositoryHoldsNoErrorText(t *testing.T) {
	const leak = `{"message":"token ghs_leaked at https://example.invalid/secret"}`
	for name, setup := range map[string]func(f *fake){
		"a text of GitHub":  func(f *fake) { f.override = answering("/pulls", 403, nil, leak) },
		"a transport error": func(f *fake) { f.server.Close() },
	} {
		f := newFake(t)
		f.healthy()
		setup(f)
		s, _ := newSource(t, f)

		err := s.Reconcile(context.Background())

		if err == nil || !strings.Contains(err.Error(), "http") {
			t.Fatalf("%s: the error holds no URL: %v", name, err)
		}
		got := oneUnreadable(t, s)
		if text := fmt.Sprintf("%+v", got); strings.Contains(text, "ghs_") || strings.Contains(text, "http") {
			t.Errorf("%s: %s", name, text)
		}
	}
}
