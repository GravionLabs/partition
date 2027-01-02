package github

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/GravionLabs/partition/internal/store"
	"github.com/GravionLabs/partition/internal/store/storetest"
)

// fakeReads notes what a round reads; how says how the read of a repository
// goes, and one it does not name takes a second.
type fakeReads struct {
	mu            sync.Mutex
	begun         []string
	running, most int
	how           map[string]func(ctx context.Context) error
}

func (r *fakeReads) read(ctx context.Context, repo string) error {
	r.mu.Lock()
	r.begun = append(r.begun, repo)
	r.running++
	r.most = max(r.most, r.running)
	r.mu.Unlock()
	defer func() {
		r.mu.Lock()
		defer r.mu.Unlock()
		r.running--
	}()
	if how := r.how[repo]; how != nil {
		return how(ctx)
	}
	time.Sleep(time.Second)
	return nil
}

func TestARoundReadsEachRepositoryOnceAndFourAtTheSameTime(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		reads := &fakeReads{}
		repos := []string{"o/a", "o/b", "o/c", "O/A", "o/d", "o/e", "o/f", "o/g", "o/h", "o/i"}
		began := time.Now()
		if err := readRound(t.Context(), repos, 4, reads.read); err != nil {
			t.Fatal(err)
		}
		slices.Sort(reads.begun)
		equal(t, reads.begun, "o/a", "o/b", "o/c", "o/d", "o/e", "o/f", "o/g", "o/h", "o/i")
		// Nine reads of a second, four at a time.
		if took := time.Since(began); reads.most != 4 || took != 3*time.Second {
			t.Errorf("%d at the same time, took %s", reads.most, took)
		}
	})
}

func TestASlowOrFailedReadHoldsUpNoOtherRepository(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		broken := errors.New("broken")
		slowDone := false
		reads := &fakeReads{how: map[string]func(context.Context) error{
			"o/slow": func(context.Context) error {
				time.Sleep(time.Hour)
				slowDone = true
				return nil
			},
			"o/broken": func(context.Context) error { return broken },
		}}
		round := make(chan error, 1)
		go func() {
			round <- readRound(t.Context(), []string{"o/slow", "o/broken", "o/c", "o/d", "o/e", "o/f", "o/g"}, 4, reads.read)
		}()
		time.Sleep(3 * time.Second)
		synctest.Wait()
		reads.mu.Lock()
		if len(reads.begun) != 7 || reads.running != 1 {
			t.Errorf("begun %q, %d still running", reads.begun, reads.running)
		}
		reads.mu.Unlock()
		if err := <-round; !errors.Is(err, broken) || !slowDone {
			t.Errorf("the round ended with %v, the slow read done: %t", err, slowDone)
		}
	})
}

func TestARateLimitBeginsNoFurtherReadAndCancelsThoseThatRun(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		limit := &RateLimitError{Quota: "o/core", Reset: time.Now().Add(time.Hour)}
		untilCanceled := func(ctx context.Context) error {
			<-ctx.Done()
			return ctx.Err()
		}
		reads := &fakeReads{how: map[string]func(context.Context) error{
			"o/a": untilCanceled, "o/c": untilCanceled, "o/d": untilCanceled,
			"o/b": func(context.Context) error {
				time.Sleep(time.Second)
				return fmt.Errorf("read: %w", limit)
			},
		}}
		err := readRound(t.Context(), []string{"o/a", "o/b", "o/c", "o/d", "o/e", "o/f"}, 4, reads.read)
		if err != error(limit) {
			t.Errorf("the round ended with %v, want the rate limit", err)
		}
		slices.Sort(reads.begun)
		equal(t, reads.begun, "o/a", "o/b", "o/c", "o/d")
	})
}

func TestARoundWhoseContextEndedBeginsNothingAndIsNoSuccess(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	reads := &fakeReads{}
	if err := readRound(ctx, []string{"o/a"}, 4, reads.read); !errors.Is(err, context.Canceled) || len(reads.begun) != 0 {
		t.Errorf("%v, begun %q", err, reads.begun)
	}
}

// severalRepos are repo and copies of it.
var severalRepos = []string{repo, "GravionLabs/b", "GravionLabs/c", "GravionLabs/d", "Other/e", "Other/f"}

// copies makes every other of severalRepos answer as repo does now.
func (f *fake) copies() {
	f.mu.Lock()
	defer f.mu.Unlock()
	for uri, body := range f.bodies {
		if !strings.HasPrefix(uri, "/repos/"+repo+"/") {
			continue
		}
		for _, other := range severalRepos[1:] {
			f.bodies[strings.ReplaceAll(uri, repo, other)] = strings.ReplaceAll(body, repo, other)
		}
	}
}

func severalSource(t *testing.T, f *fake, out *syncBuffer) *Source {
	t.Helper()
	client := newAppClient(t, f)
	s, err := NewSource(checksOf(client), issuesOf(client), &memory{}, severalRepos, slog.New(slog.NewTextHandler(out, nil)))
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func TestARepositoryWhoseTokenIsSlowHoldsUpNoOther(t *testing.T) {
	f := newFake(t)
	f.ready(body7)
	f.pulls()
	f.copies()
	release := make(chan struct{})
	f.hold = func(r *http.Request) {
		if r.URL.Path == "/repos/"+repo+"/installation" {
			<-release
		}
	}
	out := &syncBuffer{}
	s := severalSource(t, f, out)
	round := make(chan error, 1)
	go func() { round <- s.Reconcile(context.Background()) }()
	others := func() bool {
		_, unread := s.BlockedOf(severalRepos)
		return slices.Equal(unread, []string{repo})
	}
	for deadline := time.Now().Add(10 * time.Second); !others() && time.Now().Before(deadline); {
		time.Sleep(time.Millisecond)
	}
	if !others() {
		t.Error("the other repositories were not read beside the slow one")
	}
	close(release)
	if err := <-round; err != nil {
		t.Fatal(err)
	}
	if want := `msg="reader round" took=0s repositories=6 of=6`; !strings.Contains(out.String(), want) {
		t.Errorf("the log lacks %q:\n%s", want, out.String())
	}
}

func TestARateLimitOfOneRepositoryIsNoFailureOfTheOthers(t *testing.T) {
	f := newFake(t)
	f.ready(body7)
	f.pulls()
	f.copies()
	const limited = "GravionLabs/b"
	// The others wait until the limit cancels them, and the limit is answered
	// only after each of those beside it has begun: has sent its first call.
	begun := make(chan struct{}, len(severalRepos))
	f.hold = func(r *http.Request) {
		switch {
		case strings.HasPrefix(r.URL.Path, "/repos/"+limited+"/issues"):
			for range readsAtOnce - 1 {
				select {
				case <-begun:
				case <-time.After(10 * time.Second):
					t.Error("the reads beside the limited one did not begin")
					return
				}
			}
		case strings.HasPrefix(r.URL.Path, "/repos/") && !strings.HasPrefix(r.URL.Path, "/repos/"+limited+"/"):
			begun <- struct{}{}
			select {
			case <-r.Context().Done():
			case <-time.After(10 * time.Second):
				t.Error("a read went on after the rate limit")
			}
		}
	}
	f.override = func(w http.ResponseWriter, r *http.Request) bool {
		if !strings.HasPrefix(r.URL.Path, "/repos/"+limited+"/issues") {
			return false
		}
		w.Header().Set("Retry-After", "60")
		w.WriteHeader(http.StatusTooManyRequests)
		return true
	}
	out := &syncBuffer{}
	s := severalSource(t, f, out)
	items := newPriorityItems(set(7, store.PriorityHigh))
	s.UseItems(items)

	err := s.Reconcile(context.Background())

	if wait := s.wait(err, time.Hour); wait != time.Minute {
		t.Errorf("waits %s after %v, want the time to the reset", wait, err)
	}
	if got := s.UnreadableOf(severalRepos); len(got) != 0 {
		t.Errorf("noted as unreadable: %+v", got)
	}
	if !s.LastRead().IsZero() || f.count("GET /repos/Other/") != 0 {
		t.Errorf("last read %s, calls %q", s.LastRead(), f.calls)
	}
	if want := "repositories=4 of=6"; !strings.Contains(out.String(), want) {
		t.Errorf("the log lacks %q:\n%s", want, out.String())
	}
}

// A close asks for a read at once while a round runs.
func TestAReadAtOnceNeverRunsBesideARound(t *testing.T) {
	f := newFake(t)
	f.ready(body7)
	f.pulls()
	f.copies()
	var mu sync.Mutex
	running, most, lists := 0, 0, 0
	inRound, woken := make(chan struct{}), make(chan struct{})
	f.hold = func(r *http.Request) {
		if !strings.HasPrefix(r.URL.Path, "/repos/"+repo+"/") {
			return
		}
		mu.Lock()
		running++
		most = max(most, running)
		first := false
		if r.URL.Path == "/repos/"+repo+"/pulls" {
			lists++
			first = lists == 1
		}
		mu.Unlock()
		if first {
			close(inRound)
			<-woken
			// Time for a read at once to begin, if one could.
			time.Sleep(50 * time.Millisecond)
		}
		mu.Lock()
		running--
		mu.Unlock()
	}
	s := severalSource(t, f, &syncBuffer{})
	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan struct{})
	go func() {
		defer close(done)
		s.Run(ctx, time.Hour)
	}()
	<-inRound
	s.Wake(repo)
	close(woken)
	read := func() int {
		mu.Lock()
		defer mu.Unlock()
		return lists
	}
	for deadline := time.Now().Add(10 * time.Second); read() < 2 && time.Now().Before(deadline); {
		time.Sleep(time.Millisecond)
	}
	cancel()
	<-done
	// The fake may still answer a call that the end of the run gave up.
	mu.Lock()
	defer mu.Unlock()
	if lists != 2 || most != 1 {
		t.Errorf("%d reads of the repository, %d calls for it at the same time", lists, most)
	}
}

// appended returns the events in the store by repository, in their order,
// without the time a failed check was recorded, which is that of the database.
func appended(t *testing.T, pool *pgxpool.Pool) map[string][]string {
	t.Helper()
	rows, err := pool.Query(t.Context(), `SELECT type, key, (payload - 'failed_at')::text FROM events ORDER BY position`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	out := map[string][]string{}
	for rows.Next() {
		var typ, key, payload string
		if err := rows.Scan(&typ, &key, &payload); err != nil {
			t.Fatal(err)
		}
		of, _, _ := strings.Cut(key, "#")
		out[of] = append(out[of], typ+" "+key+" "+payload)
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	return out
}

func TestARoundAppendsTheEventsOfReadsOneAfterAnother(t *testing.T) {
	read := func(atOnce int) map[string][]string {
		t.Helper()
		ctx := t.Context()
		pool, err := pgxpool.New(ctx, storetest.NewDatabase(t))
		if err != nil {
			t.Fatal(err)
		}
		defer pool.Close()
		if _, err := store.Migrate(ctx, pool); err != nil {
			t.Fatal(err)
		}
		db, err := store.New(pool, store.Options{})
		if err != nil {
			t.Fatal(err)
		}
		f := newFake(t)
		client := newAppClient(t, f)
		s, err := NewSource(checksOf(client), issuesOf(client), db, severalRepos, nil)
		if err != nil {
			t.Fatal(err)
		}
		s.UseItems(db)
		reconcileAll := func() {
			t.Helper()
			f.copies()
			if atOnce > 1 {
				reconcile(t, s)
				return
			}
			for _, name := range severalRepos {
				if err := s.reconcileRepo(ctx, name); err != nil {
					t.Fatal(err)
				}
			}
		}

		// An accepted issue, a pull request with a red check and a bug issue.
		f.ready(body7)
		f.pulls(pullJSON(9, "open", sha1))
		commitOf{runs: []runOf{{1, 5, "pull_request", "failure", "ci"}}}.serve(f)
		f.set(strings.TrimPrefix(bugsPath, "/repos/"+repo), []m{issueJSON(20, "open", "Caused by: #7\n", "bug")})
		reconcileAll()
		// The check passes, then the pull request is merged and the issue closed.
		commitOf{runs: []runOf{{1, 6, "pull_request", "success", "ci"}}}.serve(f)
		reconcileAll()
		merged := pullJSON(9, "closed", sha1)
		merged["merged"], merged["merge_commit_sha"] = true, sha2
		f.pulls()
		f.set("/pulls/9", merged)
		closed := issueJSON(7, "closed", body7, "ready")
		closed["state_reason"], closed["closed_at"] = "completed", "2026-12-19T11:00:00Z"
		f.set("/issues?state=open&labels=ready&per_page=100", []m{})
		f.set("/issues?state=open&per_page=100", []m{})
		f.set("/issues/7", closed)
		reconcileAll()
		reconcileAll()
		return appended(t, pool)
	}
	one, several := read(1), read(readsAtOnce)
	for _, name := range severalRepos {
		if len(one[name]) < 7 {
			t.Errorf("%s has only the events %q", name, one[name])
		}
		equal(t, several[name], one[name]...)
	}
	if len(several) != len(one) {
		t.Errorf("events of %d repositories, want %d", len(several), len(one))
	}
}

// atTheSameTime runs ask four times at once.
func atTheSameTime(ask func()) {
	var asking sync.WaitGroup
	for range 4 {
		asking.Go(ask)
	}
	asking.Wait()
}

func TestReadsAtTheSameTimeAskOnceForWhatIsKept(t *testing.T) {
	f := newFake(t)
	f.requiresFeature(f.blockedIssue7(body7))
	c := newAppClient(t, f)
	// Every call takes long enough for the others to come beside it.
	f.hold = func(*http.Request) { time.Sleep(5 * time.Millisecond) }

	atTheSameTime(func() {
		if _, err := c.token(t.Context(), repo, scopeRead); err != nil {
			t.Error(err)
		}
		if login, err := c.botLogin(t.Context()); err != nil || login != "partition[bot]" {
			t.Errorf("%q, %v", login, err)
		}
	})
	if tokens, app := f.count("POST /app/installations/5/access_tokens"), f.count("GET /app"); tokens != 1 || app-f.count("GET /app/") != 1 {
		t.Errorf("%d tokens, calls %q", tokens, f.calls)
	}

	requirements := NewRequirements(c)
	i, err := c.issue(t.Context(), repo, 7)
	if err != nil {
		t.Fatal(err)
	}
	atTheSameTime(func() {
		if _, err := requirements.requiresMetBlocked(t.Context(), repo, i); err != nil {
			t.Error(err)
		}
	})
	if n := f.count("POST /graphql"); n != 1 {
		t.Errorf("%d queries for the release of one Feature, want 1", n)
	}
}

func TestAWaitForAKeyEndsWithItsContextAndHoldsNoOtherKey(t *testing.T) {
	var l keyedLock
	unlock, err := l.lock(t.Context(), "a")
	if err != nil {
		t.Fatal(err)
	}
	other, err := l.lock(t.Context(), "b")
	if err != nil {
		t.Fatal(err)
	}
	other()
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := l.lock(ctx, "a"); !errors.Is(err, context.Canceled) {
		t.Errorf("got %v", err)
	}
	unlock()
	if _, err := l.lock(t.Context(), "a"); err != nil {
		t.Error(err)
	}
}

// ctxItems refuse a write whose context ended, as the store does.
type ctxItems struct{ *priorityItems }

func (p ctxItems) UnreleaseBlocked(ctx context.Context, ref store.ItemRef) error {
	if ctx.Err() != nil {
		return ctx.Err()
	}
	return p.priorityItems.UnreleaseBlocked(ctx, ref)
}

// A rate limit of another repository can cancel a read right after an issue
// left the list; no later read would come back to it.
func TestAnIssueThatLeftTheListIsUnreleasedAlsoWhenTheReadIsCanceled(t *testing.T) {
	s, _ := newSource(t, newFake(t))
	items := newPriorityItems()
	items.released[repo+"#7"] = true
	s.UseItems(ctxItems{items})
	s.blocked[repo] = map[int]blockedIssue{7: {}}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	s.dropBlocked(ctx, repo, map[int]bool{}, 0, true)
	if items.released[repo+"#7"] {
		t.Error("the issue is still released in the store")
	}
}

func TestARoundWithPinaxReadsEveryCopy(t *testing.T) {
	f := newFake(t)
	f.ready(body7)
	f.pulls()
	f.copies()
	p := newFakePinax(t)
	p.list(listed(7, []string{"ready"}))
	out := &syncBuffer{}
	s := severalSource(t, f, out)
	if err := s.UsePinax(Pinax{Dir: filepath.Join(t.TempDir(), "pinax")}); err != nil {
		t.Fatal(err)
	}
	reconcile(t, s)
	if n := strings.Count(out.String(), `msg="pinax refresh"`); n != len(severalRepos) || strings.Contains(out.String(), "pinax failed") {
		t.Errorf("%d copies refreshed:\n%s", n, out.String())
	}
	if _, unread := s.BlockedOf(severalRepos); len(unread) != 0 {
		t.Errorf("not read: %q", unread)
	}
}
