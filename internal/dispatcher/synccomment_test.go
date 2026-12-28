package dispatcher

import (
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/GravionLabs/partition/internal/events"
	"github.com/GravionLabs/partition/internal/github"
	"github.com/GravionLabs/partition/internal/store"
)

// owed records a stop whose comment was not written, as an older version left
// it, and returns its key. The conflict before it is over, so that it starts no
// session.
func (e *reactEnv) owed(pull int) string {
	e.t.Helper()
	e.conflict(pull, head(1), head(2))
	e.clean(pull, 1)
	key := fmt.Sprintf("sync-stopped/%s#%d/0", repo, pull)
	e.append(store.SourceDispatcher, key, events.SyncStopped, "", 0,
		`{"repo":"`+repo+`","pull":`+strconv.Itoa(pull)+`,"reason":"budget","budget":5}`)
	return key
}

// dropped is the record of a comment that is given up, nil without one.
func (e *reactEnv) dropped(stop string) *events.CommentDropped {
	e.t.Helper()
	ev, err := e.store.EventByKey(e.ctx, store.SourceDispatcher, "commented/"+stop)
	if err != nil {
		e.t.Fatal(err)
	}
	if ev == nil || ev.Type != events.SyncCommentDropped {
		return nil
	}
	var d events.CommentDropped
	if err := json.Unmarshal(ev.Payload, &d); err != nil {
		e.t.Fatal(err)
	}
	return &d
}

func TestAnOwedCommentIsWrittenOnceAndOnlyWhileThePullRequestIsOpen(t *testing.T) {
	t.Parallel()
	e := newReactEnv(t, syncOptions(0))
	open, closed := e.owed(3), e.owed(4)
	e.host.SetReleaseOpen(repo, 4, false)
	e.react()
	e.restartSync(syncOptions(0))
	// Settled is settled, also when the pull request is opened again.
	e.host.SetReleaseOpen(repo, 4, true)
	e.clock.Advance(closeRetryMax)
	e.react()

	if c := e.host.Comments(repo, 3); len(c) != 1 || !strings.Contains(c[0], "budget of 5 sessions") {
		t.Errorf("comments on the open one: %q", c)
	}
	if d := e.dropped(open); d != nil || e.events(EventSyncCommented) != 1 {
		t.Errorf("dropped %+v, %d written", d, e.events(EventSyncCommented))
	}
	if c := e.host.Comments(repo, 4); len(c) != 0 {
		t.Errorf("comments on the closed one: %q", c)
	}
	if d := e.dropped(closed); d == nil || d.Code != "closed" || d.Repo != repo || d.Pull != 4 {
		t.Errorf("the closed one: %+v", d)
	}
}

func TestACommentThatIsRefusedForGoodIsNotTriedAgainAndShownInTheState(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		code    string
		failure error
		settled string
	}{
		{"forbidden", github.ErrForbidden, events.PullMerged},
		{"not_found", github.ErrNotFound, events.ReleaseClean},
	} {
		t.Run(tc.code, func(t *testing.T) {
			e := newReactOn(t, newEnv(t, readOptions()), syncOptions(0))
			for _, user := range []string{"admin", "guest"} {
				if err := e.store.CreateUser(e.ctx, user); err != nil {
					t.Fatal(err)
				}
			}
			all, owner, guest := e.readToken("admin", true), e.readToken("owner", false), e.readToken("guest", false)
			stop := e.owed(3)
			e.host.FailComments(fmt.Errorf("POST: %w", tc.failure))
			e.react()

			// It would work now, but partition has stopped.
			e.host.FailComments(nil)
			e.clock.Advance(closeRetryMax)
			e.react()
			e.restartSync(syncOptions(0))
			e.react()
			if c := e.host.Comments(repo, 3); len(c) != 0 {
				t.Errorf("tried again: %q", c)
			}
			if d := e.dropped(stop); d == nil || d.Code != tc.code || !strings.Contains(d.Text, "A person has to resolve it") {
				t.Fatalf("dropped %+v", d)
			}
			for _, token := range []string{all, owner} {
				got := e.state(token).UntoldReleases
				if len(got) != 1 || got[0].Repo != repo || got[0].Pull != 3 || got[0].Code != tc.code || got[0].Reason == "" ||
					!strings.Contains(got[0].Text, "budget of 5 sessions") || got[0].Since.IsZero() {
					t.Errorf("state %+v", got)
				}
			}
			if got := e.state(guest).UntoldReleases; len(got) != 0 {
				t.Errorf("guest sees %+v", got)
			}

			// Another pull request whose number starts the same settles nothing.
			e.append(events.SourceGitHub, repo+"#31/x", tc.settled, "", 0, `{}`)
			if got := e.state(all).UntoldReleases; len(got) != 1 {
				t.Errorf("after an event of #31: %+v", got)
			}
			e.append(events.SourceGitHub, repo+"#3/x", tc.settled, "", 0, `{}`)
			if got := e.state(all).UntoldReleases; len(got) != 0 {
				t.Errorf("after %s: %+v", tc.settled, got)
			}
		})
	}
}

func TestTheStateNamesNoCommentOfAClosedPullRequestAndEachPullRequestOnce(t *testing.T) {
	t.Parallel()
	e := newReactOn(t, newEnv(t, readOptions()), syncOptions(0))
	e.owed(4)
	e.host.SetReleaseOpen(repo, 4, false)
	e.owed(3)
	e.append(store.SourceDispatcher, "sync-left/"+repo+"#task-1", events.SyncStopped, "", 0,
		`{"repo":"`+repo+`","pull":3,"reason":"left","proposed":21,"why":"its checks failed"}`)
	e.host.FailComments(github.ErrForbidden)
	e.react()
	got := e.state(e.readToken("owner", false)).UntoldReleases
	if len(got) != 1 || got[0].Pull != 3 || !strings.Contains(got[0].Text, "its checks failed") {
		t.Errorf("state %+v", got)
	}
}

func TestACommentIsTriedAgainAfterARateLimit(t *testing.T) {
	t.Parallel()
	e := newReactEnv(t, syncOptions(0))
	stop := e.owed(3)
	e.host.FailComments(&github.RateLimitError{Quota: "core", Reset: e.clock.Now().Add(time.Minute)})
	if err := e.reactor.ProcessAll(e.ctx); err == nil {
		t.Error("a rate limit is no error")
	}
	if d := e.dropped(stop); d != nil {
		t.Fatalf("dropped %+v", d)
	}
	e.host.FailComments(nil)
	e.clock.Advance(2 * time.Minute)
	e.react()
	if c := e.host.Comments(repo, 3); len(c) != 1 {
		t.Errorf("comments %q", c)
	}
}
