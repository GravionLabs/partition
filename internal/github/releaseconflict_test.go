package github

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/GravionLabs/partition/internal/events"
	"github.com/GravionLabs/partition/internal/store"
	"github.com/GravionLabs/partition/internal/store/storetest"
)

const mainRef = "/git/ref/heads/main"

// releaseJSON is a pull request as the list of GitHub shows it, from the ref
// of the repository from into the branch into, with the default branch main.
func releaseJSON(number int, ref, from, into, head string) m {
	return m{"number": number, "state": "open", "body": "", "head": m{"sha": head, "ref": ref,
		"repo": m{"full_name": from}}, "base": m{"ref": into, "repo": m{"default_branch": "main"}}}
}

// conflictHub answers the query of the mergeable state of the release pull
// requests of the fake.
type conflictHub struct {
	*fake
	// answers are mergeable, head and base of each number; asked the numbers
	// queried. Both are guarded by fake.mu.
	answers map[int][3]string
	asked   []int
}

func newConflictHub(t *testing.T) *conflictHub {
	h := &conflictHub{fake: newFake(t), answers: map[int][3]string{}}
	h.override = func(w http.ResponseWriter, r *http.Request) bool {
		if strings.HasSuffix(r.URL.Path, "/check-suites") {
			_ = json.NewEncoder(w).Encode(m{"check_suites": []m{}})
			return true
		}
		if r.URL.Path != "/graphql" {
			return false
		}
		data, _ := io.ReadAll(r.Body)
		var q struct {
			Variables struct {
				Number int `json:"number"`
			} `json:"variables"`
		}
		if err := json.Unmarshal(data, &q); err != nil {
			t.Error(err)
		}
		n := q.Variables.Number
		h.asked = append(h.asked, n)
		a := h.answers[n]
		_ = json.NewEncoder(w).Encode(m{"data": m{"repository": m{"pullRequest": m{
			"state": "OPEN", "mergeable": a[0], "headRefOid": a[1], "baseRef": m{"target": m{"oid": a[2]}}}}}})
		return true
	}
	h.set("/issues?state=open&labels=ready&per_page=100", []m{})
	return h
}

// release sets the one release pull request #3, from release/next, with its
// heads and what GitHub says about its conflicts.
func (h *conflictHub) release(mergeable, head, base string) {
	h.pulls(releaseJSON(3, "release/next", repo, "main", head))
	h.set(mainRef, m{"object": m{"sha": base}})
	h.answer(3, mergeable, head, base)
}

func (h *conflictHub) answer(n int, mergeable, head, base string) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.answers[n] = [3]string{mergeable, head, base}
}

func (h *conflictHub) queried() []int {
	h.mu.Lock()
	defer h.mu.Unlock()
	return slices.Clone(h.asked)
}

func (h *conflictHub) source(t *testing.T, log events.Log) *Source {
	t.Helper()
	client := newAppClient(t, h.fake)
	s, err := NewSource(checksOf(client), issuesOf(client), log, []string{repo}, nil)
	if err != nil {
		t.Fatal(err)
	}
	return s
}

// releaseEvents are the keys of the events of release pull requests.
func releaseEvents(log *memory) []string {
	var out []string
	for _, k := range log.keys() {
		if strings.HasPrefix(k, "release.") {
			out = append(out, k)
		}
	}
	return out
}

func conflictKey(n int, head, base string) string {
	return "release.conflicting " + repo + "#" + strconv.Itoa(n) + "/release.conflicting/" + head + "/" + base
}

// cleanKey is the key of the event that ends the conflict recorded as the
// position-th event of the log.
func cleanKey(n, position int) string {
	return "release.clean " + repo + "#" + strconv.Itoa(n) + "/release.clean/" + strconv.Itoa(position)
}

// position is that of the first event of the type in the log.
func position(t *testing.T, log *memory, typ string) int {
	t.Helper()
	log.mu.Lock()
	defer log.mu.Unlock()
	i := slices.IndexFunc(log.events, func(e store.NewEvent) bool { return e.Type == typ })
	if i < 0 {
		t.Fatalf("no %s", typ)
	}
	return i + 1
}

func TestEveryReleaseBranchIntoTheDefaultBranchIsWatched(t *testing.T) {
	h := newConflictHub(t)
	h.pulls(
		releaseJSON(3, "release/next", repo, "main", sha1),
		releaseJSON(4, "release/2.x", repo, "main", sha2),
		releaseJSON(5, "release/next", "someone/fork", "main", sha3),
		releaseJSON(6, "release/next", repo, "release/2.x", sha3),
		releaseJSON(8, "feat/1-x", repo, "main", sha3),
		releaseJSON(9, "releases/x", repo, "main", sha3),
	)
	h.set(mainRef, m{"object": m{"sha": sha4}})
	for n, head := range map[int]string{3: sha1, 4: sha2, 5: sha3, 6: sha3, 8: sha3, 9: sha3} {
		h.answer(n, events.Conflicting, head, sha4)
	}
	log := &memory{}
	reconcile(t, h.source(t, log))
	equal(t, releaseEvents(log), conflictKey(3, sha1, sha4), conflictKey(4, sha2, sha4))
	if got := h.queried(); !slices.Equal(got, []int{3, 4}) {
		t.Errorf("asked about %v", got)
	}
	var got events.ReleasePull
	if err := json.Unmarshal(log.events[position(t, log, events.ReleaseConflicting)-1].Payload, &got); err != nil {
		t.Fatal(err)
	}
	want := events.ReleasePull{Repo: repo, Pull: 3, Branch: "release/next", Head: sha1, BaseBranch: "main", Base: sha4}
	if got != want {
		t.Errorf("payload %+v", got)
	}
}

func TestAMoveOfEitherHeadIsReadAndAnUnknownAnswerIsAskedAgain(t *testing.T) {
	h := newConflictHub(t)
	log := &memory{}
	s := h.source(t, log)
	asked := func(want int) {
		t.Helper()
		reconcile(t, s)
		if got := len(h.queried()); got != want {
			t.Fatalf("%d queries, want %d", got, want)
		}
	}

	h.release("MERGEABLE", sha1, sha2)
	asked(1)
	asked(1) // nothing moved

	// The default branch moves: GitHub does not know yet, and is asked again.
	h.release(events.Unknown, sha1, sha3)
	asked(2)
	asked(3)
	equal(t, releaseEvents(log))
	h.release(events.Conflicting, sha1, sha3)
	asked(4)
	asked(4)

	// The release branch moves: an unknown answer is not clean.
	h.release(events.Unknown, sha4, sha3)
	asked(5)
	equal(t, releaseEvents(log), conflictKey(3, sha1, sha3))
	h.release("MERGEABLE", sha4, sha3)
	asked(6)
	equal(t, releaseEvents(log), conflictKey(3, sha1, sha3), cleanKey(3, position(t, log, events.ReleaseConflicting)))
}

func TestAConflictIsRecordedOncePerPairAndCleanOnceAfterIt(t *testing.T) {
	h := newConflictHub(t)
	log := &memory{}
	s := h.source(t, log)
	step := func(mergeable, head, base string) {
		t.Helper()
		h.release(mergeable, head, base)
		reconcile(t, s)
	}
	step("MERGEABLE", sha1, sha2) // no clean without a conflict
	step(events.Conflicting, sha1, sha3)
	step(events.Conflicting, sha4, sha3)
	step("MERGEABLE", side, sha3)
	last := 0
	for i, e := range log.events {
		if e.Type == events.ReleaseConflicting {
			last = i + 1
		}
	}
	step("MERGEABLE", sha2, sha3)
	step(events.Conflicting, sha2, sha1)
	equal(t, releaseEvents(log), conflictKey(3, sha1, sha3), conflictKey(3, sha4, sha3), cleanKey(3, last),
		conflictKey(3, sha2, sha1))
}

// offRepositories are the repositories of a source with repo switched off.
type embedded = Repositories

type offRepositories struct{ embedded }

func (offRepositories) Accepting(string) bool { return false }

type pauses struct{ held store.Pauses }

func (p *pauses) Pauses(context.Context) (store.Pauses, error) { return p.held, nil }

func TestARepositorySwitchedOffOrPausedIsNotWatched(t *testing.T) {
	h := newConflictHub(t)
	h.release(events.Conflicting, sha1, sha2)

	off := &memory{}
	s := h.source(t, off)
	current := s.current()
	s.UseRepositories(func() Repositories { return offRepositories{current} })
	reconcile(t, s)
	equal(t, releaseEvents(off))

	log := &memory{}
	s = h.source(t, log)
	held := &pauses{}
	s.UsePauses(held)
	for _, scope := range []string{"", strings.ToLower(repo)} {
		held.held = store.Pauses{{Repo: scope}}
		reconcile(t, s)
		equal(t, releaseEvents(log))
	}
	if got := h.queried(); len(got) != 0 || h.count("GET /repos/"+repo+mainRef) != 0 {
		t.Errorf("read while held back: %v", got)
	}
	// A pause of another repository holds nothing back.
	held.held = store.Pauses{{Repo: "o/other"}}
	reconcile(t, s)
	equal(t, releaseEvents(log), conflictKey(3, sha1, sha2))
}

func TestARestartRecordsNoConflictAndNoCleanTwice(t *testing.T) {
	h := newConflictHub(t)
	log := &memory{}
	restart := func() {
		t.Helper()
		reconcile(t, h.source(t, log))
		reconcile(t, h.source(t, log))
	}
	h.release(events.Conflicting, sha1, sha2)
	// An append that fails is tried again by the same process.
	s := h.source(t, log)
	log.fail = true
	if err := s.Reconcile(context.Background()); err == nil {
		t.Fatal("no error")
	}
	log.fail = false
	reconcile(t, s)
	restart()
	equal(t, releaseEvents(log), conflictKey(3, sha1, sha2))
	h.release("MERGEABLE", sha3, sha2)
	restart()
	equal(t, releaseEvents(log), conflictKey(3, sha1, sha2), cleanKey(3, position(t, log, events.ReleaseConflicting)))
}

func TestARestartRecordsNothingTwiceInTheStore(t *testing.T) {
	ctx := context.Background()
	pool, err := pgxpool.New(ctx, storetest.NewDatabase(t))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	if _, err := store.Migrate(ctx, pool); err != nil {
		t.Fatal(err)
	}
	db, err := store.New(pool, store.Options{})
	if err != nil {
		t.Fatal(err)
	}
	h := newConflictHub(t)
	read := func() {
		t.Helper()
		s := h.source(t, db)
		s.UsePauses(db)
		reconcile(t, s)
	}
	h.release(events.Conflicting, sha1, sha2)
	read()
	read()
	h.release("MERGEABLE", sha3, sha2)
	read()
	read()
	var got []string
	rows, err := pool.Query(ctx, `SELECT type FROM events WHERE type LIKE 'release.%' ORDER BY position`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	for rows.Next() {
		var typ string
		if err := rows.Scan(&typ); err != nil {
			t.Fatal(err)
		}
		got = append(got, typ)
	}
	equal(t, got, events.ReleaseConflicting, events.ReleaseClean)
}
