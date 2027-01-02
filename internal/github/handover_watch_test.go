package github

import (
	"context"
	"log/slog"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/GravionLabs/partition/internal/events"
	"github.com/GravionLabs/partition/internal/store"
)

// handovers are the items of a test of the watch.
type handovers struct {
	knownItems
	mu    sync.Mutex
	pulls []store.ItemPull
}

func (h *handovers) HandoverPulls(context.Context) ([]store.ItemPull, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	return slices.Clone(h.pulls), nil
}

const readPull9 = "GET /repos/" + repo + "/pulls/9"

// watched is a source that watches pull request 9 of a handed-over item.
func watched(t *testing.T, f *fake, repositories ...string) (*Source, *memory) {
	t.Helper()
	log := &memory{}
	client := newAppClient(t, f)
	s, err := NewSource(checksOf(client), issuesOf(client), log, repositories, slog.New(slog.DiscardHandler))
	if err != nil {
		t.Fatal(err)
	}
	s.UseItems(&handovers{pulls: []store.ItemPull{{Repo: repo, Pull: 9}}})
	s.handoverEvery = 5 * time.Millisecond
	return s, log
}

func run(t *testing.T, s *Source) {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		defer close(done)
		s.Run(ctx, time.Hour)
	}()
	t.Cleanup(func() { cancel(); <-done })
}

func ended(merged bool) m {
	p := pullJSON(9, "closed", sha1)
	p["merged"] = merged
	return p
}

// The round of the reader is held up in as many other repositories as it reads
// at the same time: the merge and the
// close of the pull request of a handed-over item are recorded all the same.
func TestTheEndOfAHandedOverPullRequestIsSeenWhileARoundIsHeldUp(t *testing.T) {
	for name, c := range map[string]struct {
		merged bool
		want   string
	}{
		"merged": {true, events.PullMerged},
		"closed": {false, events.PullClosed},
	} {
		t.Run(name, func(t *testing.T) {
			f := newFake(t)
			f.set("/pulls/9", pullJSON(9, "open", sha1))
			release := make(chan struct{})
			f.hold = func(r *http.Request) {
				if strings.HasPrefix(r.URL.Path, "/repos/GravionLabs/other") && !strings.HasSuffix(r.URL.Path, "/installation") {
					<-release
				}
			}
			var repositories []string
			for i := range readsAtOnce {
				repositories = append(repositories, "GravionLabs/other"+strconv.Itoa(i))
			}
			s, log := watched(t, f, append(repositories, repo)...)
			run(t, s)
			t.Cleanup(func() { close(release) })
			eventually(t, "the pull request is read while open", func() bool { return f.count(readPull9) >= 2 })
			if got := log.keys(); len(got) != 0 {
				t.Fatalf("events while open: %q", got)
			}
			f.set("/pulls/9", ended(c.merged))
			eventually(t, "the end is recorded", func() bool { return len(log.keys()) == 1 })
			if got := log.keys()[0]; !strings.HasPrefix(got, c.want+" "+repo+"#9") {
				t.Errorf("event %q, want %s", got, c.want)
			}
			if f.count("GET /repos/"+repo+"/issues") != 0 {
				t.Error("the round reached the repository")
			}
			// The log has the end: nothing is read any more.
			eventually(t, "the reads end", func() bool {
				n := f.count(readPull9)
				time.Sleep(50 * time.Millisecond)
				return f.count(readPull9) == n
			})
		})
	}
}

func TestAnUnchangedHandedOverPullRequestIsReadConditionally(t *testing.T) {
	f := newFake(t)
	f.set("/pulls/9", pullJSON(9, "open", sha1))
	s, _ := watched(t, f, repo)
	for range 3 {
		if err := s.readHandovers(context.Background()); err != nil {
			t.Fatal(err)
		}
	}
	calls := s.client.TakeCounts()
	i := slices.IndexFunc(calls, func(c CallCount) bool { return c.Route == "GET /repos/{repo}/pulls/{n}" })
	if i < 0 || calls[i].Calls != 3 || calls[i].NotModified != 2 {
		t.Errorf("counts %+v, want 3 calls, 2 of them not modified", calls)
	}
}

func TestWithoutAnOpenHandedOverPullRequestNothingIsRead(t *testing.T) {
	for name, c := range map[string]struct {
		pulls  []store.ItemPull
		logged string
	}{
		"no handover":             {},
		"merged already":          {pulls: []store.ItemPull{{Repo: repo, Pull: 9}}, logged: events.PullMerged},
		"closed already":          {pulls: []store.ItemPull{{Repo: repo, Pull: 9}}, logged: events.PullClosed},
		"a repository not worked": {pulls: []store.ItemPull{{Repo: "GravionLabs/gone", Pull: 9}}},
	} {
		t.Run(name, func(t *testing.T) {
			f := newFake(t)
			s, log := watched(t, f, repo)
			s.UseItems(&handovers{pulls: c.pulls})
			if c.logged != "" {
				if _, _, err := log.AppendEvent(context.Background(), store.NewEvent{
					Source: events.SourceGitHub, Key: events.MergedKey(repo, 9), Type: c.logged,
					Payload: []byte(`{"pull":` + strconv.Itoa(9) + `}`),
				}); err != nil {
					t.Fatal(err)
				}
			}
			if err := s.readHandovers(context.Background()); err != nil {
				t.Fatal(err)
			}
			if n := f.count(""); n != 0 {
				t.Errorf("%d calls, want none", n)
			}
		})
	}
}

func TestNoHandedOverPullRequestIsReadDuringARateLimit(t *testing.T) {
	f := newFake(t)
	f.set("/pulls/9", pullJSON(9, "open", sha1))
	limited := true
	f.override = func(w http.ResponseWriter, r *http.Request) bool {
		if !limited || r.URL.Path != "/repos/"+repo+"/pulls/9" {
			return false
		}
		limited = false
		w.Header().Set("Retry-After", "60")
		w.WriteHeader(http.StatusTooManyRequests)
		return true
	}
	s, _ := watched(t, f, repo)
	for range 3 {
		if err := s.readHandovers(context.Background()); err != nil {
			t.Fatal(err)
		}
	}
	if n := f.count(readPull9); n != 1 {
		t.Fatalf("%d reads during the limit, want the one that met it", n)
	}
	f.advance(61 * time.Second)
	if err := s.readHandovers(context.Background()); err != nil {
		t.Fatal(err)
	}
	if n := f.count(readPull9); n != 2 {
		t.Errorf("%d reads after the reset, want 2", n)
	}
}

// The read of the handovers, the reader and a webhook all see one merge: it is
// one event.
func TestAMergeThatAllPathsSeeIsOneEvent(t *testing.T) {
	f := newFake(t)
	f.set("/issues?state=open&labels=ready&per_page=100", []m{})
	f.set("/pulls/9", pullJSON(9, "open", sha1))
	f.pulls(pullJSON(9, "open", sha1))
	s, log := watched(t, f, repo)
	ctx := context.Background()
	// The reader has seen the pull request open; its other reads do not matter.
	_ = s.reconcilePulls(ctx, repo)
	before := len(log.keys())
	f.set("/pulls/9", ended(true))
	f.pulls()
	if err := s.readHandovers(ctx); err != nil {
		t.Fatal(err)
	}
	s.TakeCounts()
	_ = s.reconcilePulls(ctx, repo)
	if status := deliver(t, s, "pull_request", m{"action": "closed", "repository": m{"full_name": repo},
		"pull_request": ended(true)}, secret); status >= http.StatusBadRequest {
		t.Fatalf("webhook: %d", status)
	}
	if got := log.keys()[before:]; len(got) != 1 || !strings.HasPrefix(got[0], events.PullMerged+" ") {
		t.Errorf("events after the merge: %q", got)
	}
	counts := s.TakeCounts()
	if counts[ViaReader].Duplicate != 1 || counts[ViaWebhook].Duplicate != 1 {
		t.Errorf("counts %+v, want the reader and the webhook to have seen it", counts)
	}
}
