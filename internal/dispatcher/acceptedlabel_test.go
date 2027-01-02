package dispatcher

import (
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"encoding/json"
	"encoding/pem"
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/GravionLabs/partition/internal/config"
	"github.com/GravionLabs/partition/internal/events"
	"github.com/GravionLabs/partition/internal/flow"
	"github.com/GravionLabs/partition/internal/github"
	"github.com/GravionLabs/partition/internal/store"
)

const (
	acceptedName = config.DefaultAcceptedLabel
	stamp        = "2006-01-02T15:04:05Z"
)

var acceptedKey = sync.OnceValue(func() []byte {
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		panic(err)
	}
	return pem.EncodeToMemory(&pem.Block{Type: "RSA PRIVATE KEY", Bytes: x509.MarshalPKCS1PrivateKey(key)})
})

// issueHub is a GitHub with the one issue 7, which keeps what is written to it.
type issueHub struct {
	mu              sync.Mutex
	title, body     string
	edited, renamed string
	labels          []string
	comments        []object
	events          []object
	permission      string
	// writes are the writes that took effect. fail is the one that answers with
	// an error, before or, with after, once it took effect.
	writes []string
	fail   string
	after  bool
	// reads counts those of the issue; onRead runs before each.
	reads  int
	onRead func(h *issueHub, n int)
}

func (h *issueHub) has(name string) bool {
	return slices.ContainsFunc(h.labels, func(l string) bool { return strings.EqualFold(l, name) })
}

// set sets the label at the time, as actor of the kind.
func (h *issueHub) set(name, login, kind string, at time.Time) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.labels = append(h.labels, name)
	h.event("labeled", name, login, kind, at)
}

func (h *issueHub) event(what, name, login, kind string, at time.Time) {
	e := object{"id": 100 + len(h.events), "event": what, "label": object{"name": name}, "created_at": at.Format(stamp),
		"actor": object{"login": login, "type": kind}}
	if kind == "Bot" {
		e["performed_via_github_app"] = object{"id": 1}
	}
	h.events = append(h.events, e)
}

func (h *issueHub) takeOff(name string) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.labels = slices.DeleteFunc(h.labels, func(l string) bool { return strings.EqualFold(l, name) })
	h.event("unlabeled", name, "alice", "User", start)
}

// said are the comments of the app that are no ready mark, marks the marks.
func (h *issueHub) said() (said, marks []string) {
	h.mu.Lock()
	defer h.mu.Unlock()
	for _, c := range h.comments {
		if body := c["body"].(string); strings.HasPrefix(body, "<!-- ready:") {
			marks = append(marks, body)
		} else {
			said = append(said, body)
		}
	}
	return said, marks
}

func (h *issueHub) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	h.mu.Lock()
	defer h.mu.Unlock()
	answer := func(v any) { _ = json.NewEncoder(w).Encode(v) }
	path := strings.TrimPrefix(r.URL.Path, "/repos/"+repo)
	var in struct {
		Body   string   `json:"body"`
		Labels []string `json:"labels"`
	}
	if r.Method == http.MethodPost && path != "/graphql" {
		_ = json.NewDecoder(r.Body).Decode(&in)
	}
	write := func(what string, do func()) {
		if h.fail == what && !h.after {
			w.WriteHeader(http.StatusBadGateway)
			return
		}
		do()
		h.writes = append(h.writes, what)
		if h.fail == what {
			w.WriteHeader(http.StatusBadGateway)
			return
		}
		answer([]object{})
	}
	switch {
	case path == "/app":
		answer(object{"slug": "partition"})
	case path == "/installation":
		answer(object{"id": 5, "permissions": object{"issues": "write", "contents": "write", "pull_requests": "write", "checks": "read"}})
	case path == "/app/installations/5/access_tokens":
		w.WriteHeader(http.StatusCreated)
		answer(object{"token": "ghs_1", "expires_at": "2100-01-01T00:00:00Z"})
	case path == "/graphql":
		of := func(at string) any {
			if at == "" {
				return nil
			}
			return at
		}
		renames := []object{}
		if h.renamed != "" {
			renames = append(renames, object{"createdAt": h.renamed})
		}
		answer(object{"data": object{"repository": object{"issue": object{"title": h.title, "body": h.body,
			"lastEditedAt": of(h.edited), "timelineItems": object{"nodes": renames}}}}})
	case path == "/issues/7":
		h.reads++
		if h.onRead != nil {
			h.onRead(h, h.reads)
		}
		labels := []object{}
		for _, l := range h.labels {
			labels = append(labels, object{"name": l})
		}
		answer(object{"number": 7, "title": h.title, "body": h.body, "state": "open", "labels": labels,
			"repository_url": "https://api.github.com/repos/" + repo})
	case path == "/issues/7/events":
		answer(append([]object{}, h.events...))
	case path == "/issues/7/comments" && r.Method == http.MethodGet:
		answer(append([]object{}, h.comments...))
	case path == "/issues/7/comments":
		what := "comment"
		if strings.HasPrefix(in.Body, "<!-- ready:") {
			what = "mark"
		}
		write(what, func() {
			h.comments = append(h.comments, object{"id": len(h.comments) + 1, "body": in.Body, "author_association": "NONE",
				"user": object{"login": "partition[bot]", "type": "Bot"}, "performed_via_github_app": object{"id": 1}})
		})
	case path == "/issues/7/labels":
		write("label", func() {
			for _, l := range in.Labels {
				h.labels = append(h.labels, l)
				h.event("labeled", l, "partition[bot]", "Bot", start)
			}
		})
	case strings.HasPrefix(path, "/issues/7/labels/"):
		name := strings.TrimPrefix(path, "/issues/7/labels/")
		if !h.has(name) {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		write("unlabel "+name, func() {
			h.labels = slices.DeleteFunc(h.labels, func(l string) bool { return strings.EqualFold(l, name) })
			h.event("unlabeled", name, "partition[bot]", "Bot", start)
		})
	case strings.HasPrefix(path, "/collaborators/"):
		answer(object{"permission": h.permission})
	case path == "/issues/7/dependencies/blocked_by", path == "/issues/7/dependencies/blocking":
		answer([]object{})
	default:
		w.WriteHeader(http.StatusNotFound)
	}
}

// acceptHost is the issues with what the client has of them, as cmd/partition
// puts them together.
type acceptHost struct {
	*github.Client
	*github.Issues
}

// acceptEnv is a source and a reaction loop on the hub and Postgres. The login
// alice is that of the user owner.
type acceptEnv struct {
	*env
	hub    *issueHub
	source *github.Source
	client *github.Client
	issues *github.Issues
	react  *Reactor
	// current are the repositories, those of a file until useStored.
	current func() *config.File
}

func newAcceptEnv(t *testing.T) *acceptEnv {
	t.Helper()
	le := newLiveEnv(t)
	e := &acceptEnv{env: le.env, current: le.live.Current, hub: &issueHub{title: shownTitle, body: shownBody, permission: "write", labels: []string{}}}
	api := httptest.NewServer(e.hub)
	t.Cleanup(api.Close)
	var err error
	if e.client, err = github.NewClient(github.ClientOptions{AppID: "1", APIURL: api.URL, Key: acceptedKey(), Now: e.clock.Now}); err != nil {
		t.Fatal(err)
	}
	e.issues = github.NewIssues(github.NewRequirements(e.client))
	if e.source, err = github.NewSource(github.NewChecks(e.client, nil), e.issues, e.store, []string{repo}, nil); err != nil {
		t.Fatal(err)
	}
	e.source.UseRepositories(func() github.Repositories { return e.current() })
	e.source.UseReleasers(e.store)
	if _, err := e.store.LinkGitHubLogin(e.ctx, "owner", "alice", "owner"); err != nil {
		t.Fatal(err)
	}
	e.restart()
	return e
}

// restart makes the reaction loop anew, as after a stop.
func (e *acceptEnv) restart() {
	e.t.Helper()
	var err error
	if e.react, err = NewReactor(ReactorOptions{Store: e.store, Now: e.clock.Now, Marks: e.issues, Writes: acceptHost{e.client, e.issues}, AcceptedLabels: e.client,
		Repositories: func() ReactorRepositories { return e.current() }}, RoutineOptions{}); err != nil {
		e.t.Fatal(err)
	}
}

// useStored takes the repositories from the store, which holds none yet.
func (e *acceptEnv) useStored() {
	e.t.Helper()
	repos, err := NewStoredRepositories(e.ctx, e.store, e.current(), nil)
	if err != nil {
		e.t.Fatal(err)
	}
	e.current = repos.Current
}

// change stores the repository as edit makes it from mine.
func (e *acceptEnv) change(edit func(*config.Repo)) {
	e.t.Helper()
	r := mine
	edit(&r)
	set, err := RepositorySetting(r)
	if err != nil {
		e.t.Fatal(err)
	}
	if _, err := e.store.SetSetting(e.ctx, set.Scope, set.Name, set.Value, "owner", nil); err != nil {
		e.t.Fatal(err)
	}
}

// see reads the issue as the reader and a webhook do.
func (e *acceptEnv) see() {
	e.t.Helper()
	for _, via := range []github.Via{github.ViaReader, github.ViaWebhook} {
		if err := e.source.ObserveItem(e.ctx, via, repo, 7); err != nil {
			e.t.Fatal(err)
		}
	}
}

// work runs some passes of the loop, the waits after a failure over, and reads
// the issue after each.
func (e *acceptEnv) work() {
	e.t.Helper()
	for range 3 {
		if err := e.react.ProcessAll(e.ctx); err != nil {
			e.t.Fatal(err)
		}
		e.see()
		e.clock.Advance(2 * time.Hour)
	}
}

func (e *acceptEnv) logged(typ string) int {
	return e.count(`SELECT count(*) FROM events WHERE type = $1`, typ)
}

// judged is the outcome and reason of the last setting that was judged.
func (e *acceptEnv) judged() string {
	e.t.Helper()
	var out string
	if err := e.pool.QueryRow(e.ctx, `SELECT concat_ws(' ', payload->>'outcome', payload->>'reason') FROM events
		WHERE type = $1 ORDER BY position DESC LIMIT 1`, EventAcceptedJudged).Scan(&out); err != nil {
		e.t.Fatal(err)
	}
	return out
}

// wantNothing checks that nothing was accepted, the label is off and one
// comment says why.
func (e *acceptEnv) wantNothing(reason, says string) {
	e.t.Helper()
	said, marks := e.hub.said()
	if e.logged(events.ItemAccepted) != 0 || len(marks) != 0 || e.hub.has("ready") {
		e.t.Errorf("accepted: marks %q, labels %q", marks, e.hub.labels)
	}
	if e.hub.has(acceptedName) || len(said) != 1 || !strings.Contains(said[0], says) || e.judged() != "refused "+reason {
		e.t.Errorf("labels %q, judged %q, comments %q, want one with %q", e.hub.labels, e.judged(), said, says)
	}
}

func TestTheAcceptedLabelAcceptsAsAMarkByHandDoes(t *testing.T) {
	t.Parallel()
	users := map[string]string{}
	for _, way := range []string{"label", "hand"} {
		e := newAcceptEnv(t)
		if way == "label" {
			e.hub.set("Partition:Accepted", "alice", "User", start)
		} else {
			e.hub.set("ready", "alice", "User", start)
			e.hub.comments = []object{{"id": 1, "body": "<!-- ready: sha256=" + shownHash() + " -->", "author_association": "OWNER",
				"user": object{"login": "alice", "type": "User"}}}
		}
		e.see()
		e.work()
		var by, kind, user string
		if err := e.pool.QueryRow(e.ctx, `SELECT payload->>'released_by', payload->>'released_by_kind', payload->>'user' FROM events WHERE type = $1`,
			events.ItemAccepted).Scan(&by, &kind, &user); err != nil {
			t.Fatal(way, err)
		}
		users[way] = by + " " + kind + " " + user
		if way == "hand" {
			continue
		}
		var hash, releasedBy, byKind, reason string
		if err := e.pool.QueryRow(e.ctx, `SELECT payload->>'body_sha256', payload->>'by', payload->>'by_kind', payload->>'reason' FROM events WHERE type = $1`,
			events.IssueReleased).Scan(&hash, &releasedBy, &byKind, &reason); err != nil {
			t.Fatal(err)
		}
		if hash != shownHash() || releasedBy != "alice" || byKind != events.ByGitHub || !strings.Contains(reason, acceptedName) {
			t.Errorf("record %s %s %s %q", hash, releasedBy, byKind, reason)
		}
		said, marks := e.hub.said()
		if len(marks) != 1 || len(said) != 0 || !slices.Equal(e.hub.labels, []string{"ready"}) || e.judged() != labelAccepted {
			t.Errorf("marks %q, comments %q, labels %q, judged %q", marks, said, e.hub.labels, e.judged())
		}
		if last := e.hub.writes[len(e.hub.writes)-1]; last != "unlabel "+acceptedName {
			t.Errorf("the last write is %q", last)
		}
	}
	if users["label"] != users["hand"] || users["label"] != "alice github owner" {
		t.Errorf("released by %v", users)
	}
}

func TestTheAcceptedLabelThatAcceptsNothingSaysWhy(t *testing.T) {
	t.Parallel()
	by := func(login, kind string) func(*acceptEnv) {
		return func(e *acceptEnv) { e.hub.set(acceptedName, login, kind, start) }
	}
	for name, c := range map[string]struct {
		setup        func(*acceptEnv)
		reason, says string
	}{
		"an app": {by("helper[bot]", "Bot"), flow.WhyNotPerson, "only a person"},
		"a bot":  {by("helper", "Mannequin"), flow.WhyNotPerson, "only a person"},
		"the role triage": {func(e *acceptEnv) {
			e.hub.permission = "read"
			by("alice", "User")(e)
		}, flow.WhyNoAccess, "`alice` has no write access"},
		"the text changed": {func(e *acceptEnv) {
			by("alice", "User")(e)
			e.hub.edited = start.Format(stamp)
		}, flow.WhyTextChanged, "text changed"},
		"the title changed": {func(e *acceptEnv) {
			by("alice", "User")(e)
			e.hub.renamed = start.Add(time.Second).Format(stamp)
		}, flow.WhyTextChanged, "title or the text changed"},
		"a collecting issue": {func(e *acceptEnv) {
			e.hub.labels = []string{config.RefinementLabel}
			by("alice", "User")(e)
		}, flow.WhyCollecting, "partition does not know"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			e := newAcceptEnv(t)
			c.setup(e)
			e.see()
			e.work()
			e.wantNothing(c.reason, c.says)
			if e.logged(events.IssueReleased) != 0 {
				t.Error("a release was recorded")
			}
		})
	}
	t.Run("a renamed label", func(t *testing.T) {
		t.Parallel()
		e := newAcceptEnv(t)
		e.hub.labels = []string{acceptedName}
		e.see()
		e.clock.Advance(2 * time.Minute)
		e.see()
		e.work()
		e.wantNothing(flow.WhyUnknownSetting, "Set it again")
	})
}

// The text or the title changes between the check and the write of the mark.
func TestATextThatChangesBeforeTheMarkIsNotAccepted(t *testing.T) {
	t.Parallel()
	for name, change := range map[string]func(*issueHub){
		"text":  func(h *issueHub) { h.body = "another" },
		"title": func(h *issueHub) { h.title = "another" },
	} {
		e := newAcceptEnv(t)
		e.hub.set(acceptedName, "alice", "User", start)
		e.see()
		// The first read of the reaction checks the text, the next one is
		// right before the write.
		first := e.hub.reads + 1
		e.hub.onRead = func(h *issueHub, n int) {
			if n == first+1 {
				change(h)
			}
		}
		e.work()
		e.wantNothing(flow.WhyTextChanged, "text changed")
		if e.logged(events.IssueReleased) != 1 || e.logged(events.IssueReleaseEnded) != 1 {
			t.Errorf("%s: the release did not end", name)
		}
	}
}

func TestTheAcceptedLabelAndTheLabelsThatHoldAnIssueBack(t *testing.T) {
	t.Parallel()
	e := newAcceptEnv(t)
	e.hub.labels = []string{"interactive", "needs-decision"}
	e.hub.set(acceptedName, "alice", "User", start)
	e.see()
	e.work()
	said, marks := e.hub.said()
	if len(marks) != 1 || !slices.Equal(e.hub.labels, []string{"interactive", "needs-decision"}) || e.judged() != labelAccepted {
		t.Errorf("marks %q, labels %q, judged %q", marks, e.hub.labels, e.judged())
	}
	if len(said) != 1 || !strings.Contains(said[0], "`interactive`, `needs-decision`") {
		t.Errorf("comments %q", said)
	}
}

func TestTheAcceptedLabelOnAnAcceptedIssueIsOnlyTakenOff(t *testing.T) {
	t.Parallel()
	e := newAcceptEnv(t)
	e.hub.labels = []string{"ready"}
	e.hub.comments = []object{{"id": 1, "body": "<!-- ready: sha256=" + shownHash() + " -->", "author_association": "OWNER",
		"user": object{"login": "alice", "type": "User"}}}
	e.hub.set(acceptedName, "alice", "User", start)
	e.see()
	e.work()
	if !slices.Equal(e.hub.writes, []string{"unlabel " + acceptedName}) || e.logged(events.IssueReleased) != 0 || e.judged() != labelStands {
		t.Errorf("writes %q, judged %q", e.hub.writes, e.judged())
	}
}

// A stop or an error at each write, on GitHub and in the log.
func TestASettingOfTheAcceptedLabelIsCarriedOutOnceAfterAStop(t *testing.T) {
	t.Parallel()
	type stop struct {
		write string
		after bool
		typ   string
	}
	var stops []stop
	for _, w := range []string{"label", "mark", "comment", "unlabel " + acceptedName} {
		stops = append(stops, stop{write: w}, stop{write: w, after: true})
	}
	for _, typ := range []string{events.IssueReleased, events.IssueReleaseMarked, EventAcceptedJudged, EventAcceptedClosed} {
		stops = append(stops, stop{typ: typ})
	}
	for _, s := range stops {
		t.Run(fmt.Sprintf("%s%s after=%t", s.write, s.typ, s.after), func(t *testing.T) {
			t.Parallel()
			e := newAcceptEnv(t)
			// The skip label brings in the comment.
			e.hub.labels = []string{"needs-decision"}
			e.hub.set(acceptedName, "alice", "User", start)
			e.see()
			e.hub.fail, e.hub.after = s.write, s.after
			if s.typ != "" {
				e.exec(`CREATE FUNCTION stop() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN RAISE EXCEPTION 'stop'; END $$`)
				e.exec(`CREATE TRIGGER stop BEFORE INSERT ON events FOR EACH ROW WHEN (NEW.type = '` + s.typ + `') EXECUTE FUNCTION stop()`)
			}
			// What a stop leaves, seen once more by the reader.
			if err := e.react.ProcessAll(e.ctx); err == nil && s.write != "label" && s.write != "mark" {
				t.Error("nothing was stopped")
			}
			e.see()
			e.hub.fail = ""
			if s.typ != "" {
				e.exec(`DROP TRIGGER stop ON events`)
			}
			e.restart()
			e.work()

			said, marks := e.hub.said()
			if len(marks) != 1 || len(said) != 1 || !slices.Equal(e.hub.labels, []string{"needs-decision", "ready"}) {
				t.Errorf("marks %q, comments %q, labels %q", marks, said, e.hub.labels)
			}
			for _, typ := range []string{events.AcceptedLabeled, events.IssueReleased, events.IssueReleaseMarked, EventAcceptedJudged, EventAcceptedClosed} {
				if n := e.logged(typ); n != 1 {
					t.Errorf("%d events %s", n, typ)
				}
			}
			if e.judged() != labelAccepted {
				t.Errorf("judged %q", e.judged())
			}
		})
	}
}

func (e *acceptEnv) exec(query string) {
	e.t.Helper()
	if _, err := e.pool.Exec(e.ctx, query); err != nil {
		e.t.Fatal(err)
	}
}

func TestTheAcceptedLabelSetAgainAcceptsTheTextOfThatTime(t *testing.T) {
	t.Parallel()
	e := newAcceptEnv(t)
	e.hub.set(acceptedName, "alice", "User", start)
	e.see()
	e.work()
	edit := func(body string, at time.Time) {
		e.hub.mu.Lock()
		e.hub.body, e.hub.edited = body, at.Format(stamp)
		e.hub.mu.Unlock()
	}
	edit("second", start.Add(time.Hour))
	e.see()
	if e.logged(events.ItemAccepted) != 1 || e.logged(events.ItemWithdrawn) != 1 {
		t.Fatal("an edit does not void the mark")
	}
	e.hub.set(acceptedName, "alice", "User", start.Add(2*time.Hour))
	e.see()
	e.work()
	if _, marks := e.hub.said(); len(marks) != 2 || e.logged(events.ItemAccepted) != 2 || e.hub.has(acceptedName) {
		t.Fatalf("marks %q, %d acceptances", marks, e.logged(events.ItemAccepted))
	}
	edit("third", start.Add(3*time.Hour))
	e.see()
	if e.logged(events.ItemWithdrawn) != 2 || e.logged(events.ItemAccepted) != 2 {
		t.Error("a later edit does not void the second mark")
	}
}

func TestAnAcceptedLabelTakenOffBeforeItIsWorkedAcceptsNothing(t *testing.T) {
	t.Parallel()
	for _, read := range []bool{false, true} {
		e := newAcceptEnv(t)
		e.hub.set(acceptedName, "alice", "User", start)
		if read {
			e.see()
		}
		e.hub.takeOff(acceptedName)
		e.see()
		e.work()
		if len(e.hub.writes) != 0 || e.logged(events.IssueReleased) != 0 || e.logged(EventAcceptedClosed) != map[bool]int{true: 1}[read] {
			t.Errorf("read before %t: writes %q", read, e.hub.writes)
		}
	}
}

func TestTheAcceptedLabelOfARepositoryThatIsOffOrPaused(t *testing.T) {
	t.Parallel()
	// Switched off before the label is read, and before it is worked.
	for _, read := range []bool{false, true} {
		e := newAcceptEnv(t)
		e.useStored()
		e.change(func(*config.Repo) {})
		e.clock.Advance(time.Hour)
		e.hub.set(acceptedName, "alice", "User", e.clock.Now())
		if read {
			e.see()
		}
		e.change(func(r *config.Repo) { r.Off = true })
		e.see()
		e.work()
		if len(e.hub.writes) != 0 || !e.hub.has(acceptedName) || e.logged(events.IssueReleased) != 0 {
			t.Errorf("off, read before %t: writes %q", read, e.hub.writes)
		}
		e.change(func(*config.Repo) {})
		e.see()
		e.work()
		if e.logged(events.ItemAccepted) != 1 || e.hub.has(acceptedName) {
			t.Errorf("on again, read before %t: labels %q", read, e.hub.labels)
		}
	}

	e := newAcceptEnv(t)
	token := e.token("owner", "paused", repo)
	if _, _, err := e.store.Pause(e.ctx, repo, "quiet", "owner"); err != nil {
		t.Fatal(err)
	}
	e.hub.set(acceptedName, "alice", "User", start)
	e.see()
	e.work()
	if _, err := e.store.GetItem(e.ctx, store.ItemRef{Repo: repo, Number: 7}); err != nil || e.logged(events.ItemAccepted) != 1 {
		t.Errorf("not accepted during a pause: %v", err)
	}
	if job := e.pull(token, 1); job != nil {
		t.Errorf("a session starts during a pause: %+v", job)
	}
}

// The label was on the issue before it was the accepted label of the repository.
func TestALabelFromBeforeItWasTheAcceptedLabelAcceptsNothing(t *testing.T) {
	t.Parallel()
	off := func(r *config.Repo) { r.AcceptByLabel = new(false) }
	on := func(*config.Repo) {}
	named := func(r *config.Repo) { r.AcceptedLabel = new("team:go") }
	for name, c := range map[string]struct {
		label         string
		before, after func(*config.Repo)
	}{
		"the switch": {acceptedName, off, on},
		"the name":   {"team:go", on, named},
		"another use": {acceptedName, func(r *config.Repo) {
			r.SkipLabels = []string{acceptedName}
		}, on},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			e := newAcceptEnv(t)
			e.useStored()
			e.change(c.before)
			e.clock.Advance(time.Hour)
			e.hub.set(c.label, "alice", "User", e.clock.Now())
			e.see()
			e.work()
			if len(e.hub.writes) != 0 {
				t.Fatalf("writes %q before the change", e.hub.writes)
			}
			e.clock.Advance(30 * 24 * time.Hour)
			e.change(c.after)
			e.see()
			e.work()
			said, marks := e.hub.said()
			if len(marks) != 0 || len(e.hub.labels) != 0 || e.logged(events.IssueReleased) != 0 || e.judged() != "refused "+flow.WhySetBefore ||
				len(said) != 1 || !strings.Contains(said[0], "set the label again") {
				t.Fatalf("marks %q, labels %q, comments %q, judged %q", marks, e.hub.labels, said, e.judged())
			}

			// A change of something else leaves the time of the label as it is.
			e.hub.set(c.label, "alice", "User", e.clock.Now())
			e.clock.Advance(time.Hour)
			e.change(func(r *config.Repo) { c.after(r); r.CloseIssues = true })
			e.see()
			e.work()
			if e.logged(events.ItemAccepted) != 1 || e.hub.has(c.label) {
				t.Errorf("set again: judged %q, labels %q", e.judged(), e.hub.labels)
			}
		})
	}
}

// The label was read and not yet worked when the switch went off and on.
func TestASwitchBetweenTheLabelAndItsWorkEndsTheRequest(t *testing.T) {
	t.Parallel()
	e := newAcceptEnv(t)
	e.useStored()
	e.change(func(*config.Repo) {})
	e.clock.Advance(time.Hour)
	e.hub.set(acceptedName, "alice", "User", e.clock.Now())
	e.see()
	e.change(func(r *config.Repo) { r.AcceptByLabel = new(false) })
	e.clock.Advance(time.Hour)
	e.change(func(*config.Repo) {})
	e.work()
	e.wantNothing(flow.WhySetBefore, "set the label again")
}
