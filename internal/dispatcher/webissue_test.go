package dispatcher

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/GravionLabs/partition/internal/config"
	"github.com/GravionLabs/partition/internal/events"
	"github.com/GravionLabs/partition/internal/github"
	"github.com/GravionLabs/partition/internal/protocol"
	"github.com/GravionLabs/partition/internal/store"
)

const shownTitle, shownBody = "A title", "First line.\r\nSecond.\r\n"

// The hash a client computes of shownBody: with LF line endings.
func shownHash() string {
	sum := sha256.Sum256([]byte("First line.\nSecond.\n"))
	return hex.EncodeToString(sum[:])
}

// issueRepos are repo and otherRepo, with refinement in repo only.
type issueRepos struct {
	ReactorRepositories
	off bool
}

func (s *issueRepos) Name(name string) (string, bool) {
	for _, r := range []string{repo, otherRepo} {
		if strings.EqualFold(r, name) {
			return r, true
		}
	}
	return "", false
}
func (s *issueRepos) Accepting(string) bool       { return !s.off }
func (s *issueRepos) Labels(string) config.Labels { return config.DefaultLabels() }
func (s *issueRepos) Refinement(name string) (config.Refinement, bool) {
	return config.Refinement{Label: "partition:refine"}, name == repo && !s.off
}

// issueHost is a GitHub with one issue per number.
type issueHost struct {
	mu                 sync.Mutex
	issues             map[int]github.RefineIssue
	blockers, requires []string
	stands             bool
	fail               error
	added              []string
}

func (h *issueHost) RefineIssue(_ context.Context, _ string, n int) (github.RefineIssue, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	i, ok := h.issues[n]
	if !ok {
		return i, github.ErrNotFound
	}
	return i, nil
}

func (h *issueHost) IssueHolds(context.Context, string, int) ([]string, []string, error) {
	return h.blockers, h.requires, h.fail
}

func (h *issueHost) MarkStands(context.Context, store.ItemRef, string, func(string) (bool, error)) (bool, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.stands, nil
}

func (h *issueHost) AddIssueLabel(_ context.Context, _ string, n int, label string) error {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.fail != nil {
		return h.fail
	}
	i := h.issues[n]
	i.Labels = append(i.Labels, label)
	h.issues[n] = i
	h.added = append(h.added, label)
	return nil
}

// appliedMarks writes marks as the app does: the label and the mark then stand.
type appliedMarks struct {
	marks
	host *issueHost
}

func (m *appliedMarks) WriteReleaseMark(ctx context.Context, item store.ItemRef, hash string, accept []string, record int64) error {
	if err := m.marks.WriteReleaseMark(ctx, item, hash, accept, record); err != nil {
		return err
	}
	m.host.mu.Lock()
	defer m.host.mu.Unlock()
	i := m.host.issues[item.Number]
	if len(accept) > 0 {
		i.Labels = append(i.Labels, accept[0])
	}
	m.host.issues[item.Number] = i
	m.host.stands = true
	return nil
}

type issueEnv struct {
	*webEnv
	host    *issueHost
	marks   *appliedMarks
	repos   *issueRepos
	reactor *Reactor
}

type lateWrites struct{ IssueWrites }

// newIssueEnv has the open issue 7; the items of twoUsers are 1 and 2.
func newIssueEnv(t *testing.T) *issueEnv {
	t.Helper()
	late := &lateWrites{}
	e := &issueEnv{
		webEnv: newPeopleEnv(t, Options{Issues: late}),
		host:   &issueHost{issues: map[int]github.RefineIssue{}},
		repos:  &issueRepos{},
	}
	e.host.issues[7] = github.RefineIssue{Number: 7, Title: shownTitle, Body: shownBody, State: "open"}
	e.marks = &appliedMarks{marks: marks{store: e.store}, host: e.host}
	reactor, err := NewReactor(ReactorOptions{
		Store: e.store, Marks: e.marks, Writes: e.host,
		Repositories: func() ReactorRepositories { return e.repos },
	}, RoutineOptions{})
	if err != nil {
		t.Fatal(err)
	}
	e.reactor, late.IssueWrites = reactor, reactor.IssueReleases()
	return e
}

func readyBody(repository string, number int, title, hash string) string {
	data, _ := json.Marshal(protocol.ReadyRequest{Repo: repository, Number: number, Title: title, BodySHA256: hash})
	return string(data)
}

func refineBody(repository string, number int) string {
	return `{"repo":"` + repository + `","number":` + strconv.Itoa(number) + `}`
}

func (e *issueEnv) ready(number int) (int, string) {
	return e.write(e.access("owner", "hand"), protocol.PathReady, readyBody(repo, number, shownTitle, shownHash()))
}

func (e *issueEnv) refine(number int) (int, string) {
	return e.write(e.access("owner", "hand"), protocol.PathRefine, refineBody(repo, number))
}

func TestTheReadyMarkOfTheWebRecordsThePersonAndWrites(t *testing.T) {
	t.Parallel()
	e := newIssueEnv(t)
	before := e.events()
	status, body := e.ready(7)
	want := `{"version":1,"repo":"` + repo + `","number":7,"mark":"written","skip_labels":[],"blockers":[],"requires":[]}`
	if status != http.StatusOK || strings.TrimSpace(body) != want {
		t.Fatalf("%d %s", status, body)
	}
	if err := protocol.ValidateReadyResponse([]byte(body)); err != nil {
		t.Fatal(err)
	}
	records := e.payloads(events.IssueReleased)
	if len(records) != 1 || records[0]["by"] != "owner" || records[0]["by_kind"] != events.ByUser ||
		records[0]["reason"] != webReleaseReason ||
		records[0]["body_sha256"] != shownHash() || e.events() != before+2 {
		t.Fatalf("records %v", records)
	}
	if want := []string{repo + "#7 " + shownHash()[:4] + " " + config.DefaultAcceptLabel + " recorded=true"}; !slices.Equal(e.marks.calls, want) {
		t.Fatalf("calls %q", e.marks.calls)
	}
	// Repeated: nothing is recorded or written again.
	before = e.events()
	status, again := e.ready(7)
	if status != http.StatusOK || again != body || e.events() != before || len(e.marks.calls) != 1 {
		t.Errorf("again: %d %s, calls %q", status, again, e.marks.calls)
	}
	// A label a person removed since is written again when they ask.
	i := e.host.issues[7]
	i.Labels = nil
	e.host.issues[7] = i
	if status, body := e.ready(7); status != http.StatusOK || len(e.marks.calls) != 2 {
		t.Errorf("after removal: %d %s, calls %q", status, body, e.marks.calls)
	}
}

func TestConcurrentReadyMarksRecordOneRelease(t *testing.T) {
	t.Parallel()
	e := newIssueEnv(t)
	token := e.access("owner", "hand")
	var wg sync.WaitGroup
	for range 4 {
		wg.Go(func() {
			status, body := e.write(token, protocol.PathReady, readyBody(repo, 7, shownTitle, shownHash()))
			if status != http.StatusOK {
				t.Errorf("%d %s", status, body)
			}
		})
	}
	wg.Wait()
	if n := len(e.payloads(events.IssueReleased)); n != 1 || len(e.marks.calls) != 1 {
		t.Errorf("%d records, calls %q", n, e.marks.calls)
	}
}

func TestAPendingMarkIsSaidAndWrittenLater(t *testing.T) {
	t.Parallel()
	e := newIssueEnv(t)
	e.marks.fail = errors.New("GitHub is away")
	for range 2 {
		status, body := e.ready(7)
		if status != http.StatusOK || !strings.Contains(body, `"mark":"pending"`) {
			t.Fatalf("%d %s", status, body)
		}
	}
	if n := len(e.payloads(events.IssueReleased)); n != 1 {
		t.Fatalf("%d records", n)
	}
	e.marks.fail = nil
	e.reactor.issueReleases.retries.now = func() time.Time { return time.Now().Add(2 * closeRetryMax) }
	if err := e.reactor.issueReleases.finishReleases(e.ctx); err != nil {
		t.Fatal(err)
	}
	if n := len(e.payloads(events.IssueReleaseMarked)); n != 1 {
		t.Fatalf("%d written", n)
	}
}

func TestAReleaseThatEndsAtTheWriteIsRefused(t *testing.T) {
	t.Parallel()
	e := newIssueEnv(t)
	e.marks.fail = events.ErrReleaseEnded
	status, body := e.ready(7)
	if status != http.StatusConflict || !strings.Contains(body, protocol.RefusedReleaseEnded) {
		t.Fatalf("%d %s", status, body)
	}
}

func TestTheReadyMarkNamesWhatHoldsTheIssueBack(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]struct {
		labels, blockers, requires []string
		want                       string
		accept                     string
	}{
		"a skip label":    {labels: []string{"needs-decision"}, want: `"skip_labels":["needs-decision"],"blockers":[],"requires":[]`, accept: config.DefaultAcceptLabel},
		"interactive":     {labels: []string{"interactive"}, want: `"skip_labels":["interactive"],"blockers":[],"requires":[]`},
		"an open blocker": {blockers: []string{repo + "#9"}, want: `"skip_labels":[],"blockers":["` + repo + `#9"],"requires":[]`, accept: config.DefaultAcceptLabel},
		"a Requires line": {requires: []string{"a/b#3"}, want: `"skip_labels":[],"blockers":[],"requires":["a/b#3"]`, accept: config.DefaultAcceptLabel},
	} {
		t.Run(name, func(t *testing.T) {
			e := newIssueEnv(t)
			i := e.host.issues[7]
			i.Labels = c.labels
			e.host.issues[7] = i
			e.host.blockers, e.host.requires = c.blockers, c.requires
			status, body := e.ready(7)
			if status != http.StatusOK || !strings.Contains(body, c.want) {
				t.Fatalf("%d %s", status, body)
			}
			if want := repo + "#7 " + shownHash()[:4] + " " + c.accept + " recorded=true"; len(e.marks.calls) != 1 || e.marks.calls[0] != want {
				t.Errorf("calls %q", e.marks.calls)
			}
			// The labels that hold it back stay.
			for _, l := range c.labels {
				if !hasName(e.host.issues[7].Labels, l) {
					t.Errorf("label %s is gone", l)
				}
			}
		})
	}
}

func TestAnotherTitleOrTextThanShownIsRefused(t *testing.T) {
	t.Parallel()
	e := newIssueEnv(t)
	token := e.access("owner", "hand")
	for name, body := range map[string]string{
		"title": readyBody(repo, 7, "Another title", shownHash()),
		"text":  readyBody(repo, 7, shownTitle, strings.Repeat("a", 64)),
	} {
		before := e.events()
		status, answer := e.write(token, protocol.PathReady, body)
		e.outcome(name, status, answer, http.StatusConflict, protocol.RefusedIssueChanged, before)
	}
	if len(e.marks.calls) != 0 {
		t.Errorf("calls %q", e.marks.calls)
	}
}

func TestAFailedReadRecordsNothing(t *testing.T) {
	t.Parallel()
	e := newIssueEnv(t)
	e.host.fail = errors.New("GitHub is away")
	before := e.events()
	status, body := e.ready(7)
	e.outcome("holds", status, body, http.StatusBadGateway, protocol.RefusedGitHubRead, before)
	status, body = e.refine(7)
	e.outcome("label", status, body, http.StatusBadGateway, protocol.RefusedGitHubWrite, before)
}

func TestWritesOnAnIssueThatTakesNoneAreRefused(t *testing.T) {
	t.Parallel()
	e := newIssueEnv(t)
	open := e.host.issues[7]
	issue := func(n int, change func(*github.RefineIssue)) {
		i := open
		i.Number = n
		change(&i)
		e.host.issues[n] = i
	}
	issue(1, func(*github.RefineIssue) {})
	issue(8, func(i *github.RefineIssue) { i.State = "closed" })
	issue(9, func(i *github.RefineIssue) { i.Pull = true })
	issue(10, func(i *github.RefineIssue) { i.Labels = []string{config.RefinementLabel} })
	issue(11, func(*github.RefineIssue) {})
	// A collecting issue of an open run whose label was removed.
	if _, _, err := e.store.AppendEvent(e.ctx, store.NewEvent{
		Source: store.SourceDispatcher, Key: "listed", Type: EventRefineListed,
		Payload: []byte(`{"repo":"` + repo + `","run":1,"collecting":11}`),
	}); err != nil {
		t.Fatal(err)
	}
	for number, c := range map[int]struct {
		status int
		code   string
	}{
		8:  {409, protocol.RefusedIssueClosed},
		9:  {409, protocol.RefusedPullRequest},
		10: {409, protocol.RefusedCollecting},
		11: {409, protocol.RefusedCollecting},
		1:  {409, protocol.RefusedAlreadyItem},
		99: {404, protocol.RefusedNoIssue},
	} {
		before := e.events()
		status, body := e.ready(number)
		e.outcome("ready "+strconv.Itoa(number), status, body, c.status, c.code, before)
		status, body = e.refine(number)
		e.outcome("refine "+strconv.Itoa(number), status, body, c.status, c.code, before)
	}
	if len(e.marks.calls) != 0 || len(e.host.added) != 0 {
		t.Errorf("written: %q %q", e.marks.calls, e.host.added)
	}
}

func TestRefineAddsTheLabelOnce(t *testing.T) {
	t.Parallel()
	e := newIssueEnv(t)
	for _, added := range []string{"true", "false"} {
		status, body := e.refine(7)
		want := `{"version":1,"repo":"` + repo + `","number":7,"label":"partition:refine","added":` + added + `}`
		if status != http.StatusOK || strings.TrimSpace(body) != want {
			t.Fatalf("%d %s", status, body)
		}
		if err := protocol.ValidateRefineResponse([]byte(body)); err != nil {
			t.Fatal(err)
		}
	}
	if !slices.Equal(e.host.added, []string{"partition:refine"}) {
		t.Errorf("added %q", e.host.added)
	}
}

func TestASwitchedOffRefinementOrRepositoryIsRefused(t *testing.T) {
	t.Parallel()
	e := newIssueEnv(t)
	before := e.events()
	status, body := e.write(e.access("owner", "boss"), protocol.PathRefine, refineBody(otherRepo, 7))
	e.outcome("refinement off", status, body, 409, protocol.RefusedRefinementOff, before)
	e.repos.off = true
	status, body = e.ready(7)
	e.outcome("repository off", status, body, 409, protocol.RefusedRepositoryOff, before)
	status, body = e.refine(7)
	e.outcome("repository off, refine", status, body, 409, protocol.RefusedRefinementOff, before)
}

func TestTheWritesOnAnIssueFollowTheRoles(t *testing.T) {
	t.Parallel()
	for _, path := range []string{protocol.PathReady, protocol.PathRefine} {
		e := newIssueEnv(t)
		of := func(repository string) string {
			if path == protocol.PathReady {
				return readyBody(repository, 7, shownTitle, shownHash())
			}
			return refineBody(repository, 7)
		}
		for _, c := range []struct {
			name  string
			roles []string
			body  string
			want  int
			code  string
		}{
			{"no role", nil, of(repo), 403, protocol.RefusedNoRight},
			{"operator, another's repository", []string{"hand"}, of(otherRepo), 403, protocol.RefusedNoRight},
			{"operator, unknown repository", []string{"hand"}, of("no/where"), 403, protocol.RefusedNoRight},
			{"admin, unknown repository", []string{"boss"}, of("no/where"), 404, protocol.RefusedNoRepo},
			{"unknown field", []string{"boss"}, `{"repo":"` + repo + `","number":7,"by":"x"}`, 400, protocol.RefusedInvalid},
			{"no JSON", []string{"boss"}, `{`, 400, protocol.RefusedInvalid},
			{"operator, own repository", []string{"hand"}, of(repo), 200, ""},
		} {
			before := e.events()
			status, body := e.write(e.access("owner", c.roles...), path, c.body)
			e.outcome(path+" "+c.name, status, body, c.want, c.code, before)
		}
	}
}

func TestWithoutAGitHubAppAWriteOnAnIssueIsRefused(t *testing.T) {
	t.Parallel()
	e := newPeopleEnv(t, Options{})
	before := e.events()
	status, body := e.write(e.access("owner", "hand"), protocol.PathRefine, refineBody(repo, 7))
	e.outcome("no app", status, body, 404, protocol.RefusedNoGitHub, before)
}

func TestAnOperatorWithAGrantHandsAnIssueOfAnotherUsersRepositoryOver(t *testing.T) {
	t.Parallel()
	for _, path := range []string{protocol.PathReady, protocol.PathRefine} {
		e := newIssueEnv(t)
		body := readyBody(repo, 7, shownTitle, shownHash())
		if path == protocol.PathRefine {
			body = refineBody(repo, 7)
		}
		before := e.events()
		status, answer := e.write(e.access("guest", "hand"), path, body)
		e.outcome(path+" without a grant", status, answer, 403, protocol.RefusedNoRight, before)
		if err := e.store.GrantRepo(e.ctx, "guest", repo); err != nil {
			t.Fatal(err)
		}
		status, answer = e.write(e.access("guest"), path, body)
		e.outcome(path+" without a role", status, answer, 403, protocol.RefusedNoRight, before)
		if status, answer := e.write(e.access("guest", "hand"), path, body); status != http.StatusOK {
			t.Errorf("%s with a grant: %d %s", path, status, answer)
		}
		if path == protocol.PathReady {
			if records := e.payloads(events.IssueReleased); len(records) != 1 || records[0]["by"] != "guest" {
				t.Errorf("records %v", records)
			}
		}
	}
}
