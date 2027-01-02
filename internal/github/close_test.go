package github

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/GravionLabs/partition/internal/store"
)

// closable makes the fake keep what a close writes to issue 7: its comments
// and its state. fail answers the next n PATCH requests with 502.
func closable(f *fake, fail int) *[]string {
	var got []string
	comments := []m{}
	const path = "/repos/" + repo + "/issues/7"
	put := func(uri string, v any) {
		data, _ := json.Marshal(v)
		f.bodies[uri] = string(data)
	}
	put(path+"/comments?per_page=100", comments)
	f.override = func(w http.ResponseWriter, r *http.Request) bool {
		if r.Method == http.MethodGet || !strings.HasPrefix(r.URL.Path, path) {
			return false
		}
		data, _ := io.ReadAll(r.Body)
		got = append(got, r.Method+" "+strings.TrimPrefix(r.URL.Path, path)+" "+string(data))
		switch r.Method {
		case http.MethodPost:
			var c struct {
				Body string `json:"body"`
			}
			_ = json.Unmarshal(data, &c)
			comments = append(comments, byApp(m{"body": c.Body, "user": m{"type": "Bot"}}))
			put(path+"/comments?per_page=100", comments)
		case http.MethodPatch:
			if fail > 0 {
				fail--
				w.WriteHeader(http.StatusBadGateway)
				return true
			}
			put(path, issueJSON(7, "closed", body7, "ready"))
			put("/repos/"+repo+"/issues/9/dependencies/blocked_by?per_page=100", []m{issueJSON(7, "closed", body7)})
		}
		fmt.Fprint(w, `{}`)
		return true
	}
	return &got
}

func TestCloseCommentsOnceAndClosesAsCompleted(t *testing.T) {
	f := newFake(t)
	f.set("/issues/7", issueJSON(7, "open", body7, "ready"))
	got := closable(f, 1)
	c := newAppClient(t, f)
	item := store.ItemRef{Repo: repo, Number: 7}
	if err := issuesOf(c).Close(context.Background(), item, 12); err == nil || !strings.Contains(err.Error(), "HTTP 502") {
		t.Fatalf("Close = %v, want the 502", err)
	}
	// The repeat finds the comment; the call after it finds the issue closed.
	for range 2 {
		if err := issuesOf(c).Close(context.Background(), item, 12); err != nil {
			t.Fatal(err)
		}
	}
	const patch = `PATCH  {"state":"closed","state_reason":"completed"}`
	if len(*got) != 3 || !strings.HasPrefix((*got)[0], "POST /comments ") || !strings.Contains((*got)[0], "merged pull request #12") ||
		(*got)[1] != patch || (*got)[2] != patch {
		t.Errorf("writes %q, want one comment and two closes", *got)
	}
	if last := f.asked[len(f.asked)-1]; !strings.Contains(last, `"permissions":{"issues":"write"}`) {
		t.Errorf("the token of the close asks for %s", last)
	}
}

func TestCloseLeavesAnIssueAloneThatIsNotOpenHere(t *testing.T) {
	moved := issueJSON(7, "open", "x")
	moved["repository_url"] = "https://api.github.com/repos/GravionLabs/elsewhere"
	for name, issue := range map[string]m{"closed": issueJSON(7, "closed", "x"), "transferred": moved, "gone": nil} {
		t.Run(name, func(t *testing.T) {
			f := newFake(t)
			got := closable(f, 0)
			if issue != nil {
				f.set("/issues/7", issue)
			}
			if err := issuesOf(newAppClient(t, f)).Close(context.Background(), store.ItemRef{Repo: repo, Number: 7}, 12); err != nil {
				t.Fatal(err)
			}
			if len(*got) != 0 {
				t.Errorf("writes %q", *got)
			}
		})
	}
}

// eventually waits for a condition.
func eventually(t *testing.T, what string, ok func() bool) {
	t.Helper()
	for deadline := time.Now().Add(10 * time.Second); !ok(); time.Sleep(5 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatalf("not within 10 s: %s", what)
		}
	}
}

// listIssues is the list of the candidates, not that of the bug issues.
const listIssues = "GET /repos/" + repo + "/issues?state=open&labels="

// listBugs is the list of the bug issues, the last call of a read.
const listBugs = "GET /repos/" + repo + "/issues?state=all&labels="

// countedReads reports whether the client has counted both lists of the issues
// of a read. A call is counted after its answer, so the fake sees it earlier.
func countedReads(s *Source) bool {
	s.client.mu.Lock()
	defer s.client.mu.Unlock()
	n := 0
	for _, c := range s.client.counts {
		if c.Route == "GET /repos/{repo}/issues" {
			n += c.Calls
		}
	}
	return n == 2
}

// running starts Run and returns the source with its log once the first read
// is over.
func running(t *testing.T, f *fake, interval time.Duration) (*Source, *memory, *syncBuffer) {
	t.Helper()
	out, log := &syncBuffer{}, &memory{}
	client := newAppClient(t, f)
	s, err := NewSource(checksOf(client), issuesOf(client), log, []string{repo}, slog.New(slog.NewTextHandler(out, nil)))
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		defer close(done)
		s.Run(ctx, interval)
	}()
	t.Cleanup(func() { cancel(); <-done })
	eventually(t, "the first read", func() bool { return f.count(listBugs) == 1 })
	return s, log, out
}

// Issue 9 waits only for issue 7. With an interval of an hour it is accepted
// right after the close, by one more read of the repository.
func TestAWakeAfterTheCloseAcceptsWhatWaited(t *testing.T) {
	f := newFake(t)
	f.ready(body7)
	closable(f, 0)
	f.set("/issues?state=open&labels=ready&per_page=100", []m{issueJSON(9, "open", body7, "ready")})
	f.set("/issues/9", issueJSON(9, "open", body7, "ready"))
	f.set("/issues/9/comments?per_page=100", []m{markJSON(body7, "OWNER", "owner")})
	f.set("/issues/9/dependencies/blocked_by?per_page=100", []m{issueJSON(7, "open", body7)})
	f.pulls()
	s, log, out := running(t, f, time.Hour)
	if got := log.keys(); len(got) != 0 {
		t.Fatalf("events before the close: %q", got)
	}
	eventually(t, "the first read is counted", func() bool { return countedReads(s) })
	s.LogCounts()
	if err := s.issues.Close(context.Background(), store.ItemRef{Repo: repo, Number: 7}, 12); err != nil {
		t.Fatal(err)
	}
	s.Wake(strings.ToUpper(repo))
	eventually(t, "issue 9 is accepted", func() bool { return len(log.keys()) == 1 })
	if got := log.keys()[0]; !strings.HasPrefix(got, "item.accepted "+repo+"#9/ready/") {
		t.Errorf("event %q", got)
	}
	eventually(t, "the woken read ends", func() bool { return f.count(listBugs) == 2 })
	if n := f.count(listIssues); n != 2 {
		t.Errorf("%d lists of the issues, want one more after the wake", n)
	}
	eventually(t, "the woken read is counted", func() bool { return countedReads(s) })
	s.LogCounts()
	if want := `route="GET /repos/{repo}/issues" token=installation:gravionlabs/sandbox calls=2 `; strings.Count(out.String(), want) != 2 {
		t.Errorf("the counts do not show one read per period:\n%s", out.String())
	}
}

func TestWakesThatComeTogetherAreOneRead(t *testing.T) {
	f := newFake(t)
	f.set("/issues?state=open&labels=ready&per_page=100", []m{})
	f.pulls()
	entered, release := make(chan struct{}), make(chan struct{})
	first := true
	f.override = func(_ http.ResponseWriter, r *http.Request) bool {
		if first && r.URL.Path == "/repos/"+repo+"/issues" {
			first = false
			close(entered)
			<-release
		}
		return false
	}
	log := &memory{}
	client := newAppClient(t, f)
	s, err := NewSource(checksOf(client), issuesOf(client), log, []string{repo}, nil)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { defer close(done); s.Run(ctx, time.Hour) }()
	defer func() { cancel(); <-done }()
	<-entered
	// The reader is busy: none of these blocks, and they are one read after it.
	for range 20 {
		s.Wake(repo)
	}
	s.Wake("GravionLabs/unknown")
	close(release)
	eventually(t, "the second read", func() bool { return f.count("GET /repos/"+repo+"/pulls?") == 2 })
	time.Sleep(100 * time.Millisecond)
	if n := f.count(listIssues); n != 2 {
		t.Errorf("%d reads, want 2", n)
	}
}

func TestAWakeDuringARateLimitWaitsForItsReset(t *testing.T) {
	f := newFake(t)
	f.set("/issues?state=open&labels=ready&per_page=100", []m{})
	f.pulls()
	limited := false
	reads := 0
	f.override = func(w http.ResponseWriter, r *http.Request) bool {
		if r.URL.Path != "/repos/"+repo+"/issues" {
			return false
		}
		reads++
		if !limited {
			return false
		}
		limited = false
		w.Header().Set("Retry-After", "1")
		w.WriteHeader(http.StatusTooManyRequests)
		return true
	}
	s, _, out := running(t, f, time.Hour)
	f.mu.Lock()
	limited = true
	f.mu.Unlock()
	s.Wake(repo)
	eventually(t, "the rate limit", func() bool { return strings.Contains(out.String(), "reading at once failed") })
	calls := f.count("")
	for range 5 {
		s.Wake(repo)
		time.Sleep(20 * time.Millisecond)
	}
	if n := f.count(""); n != calls {
		t.Errorf("%d calls during the rate limit", n-calls)
	}
	if n := strings.Count(out.String(), "reading at once\""); n != 1 {
		t.Errorf("%d reads began, want the one that met the limit:\n%s", n, out.String())
	}
	// The clock of the client passes the reset with the timer.
	f.advance(2 * time.Second)
	eventually(t, "the read after the reset", func() bool { return f.count(listBugs) == 2 })
}
