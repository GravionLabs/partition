package github

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/GravionLabs/partition/internal/events"
	"github.com/GravionLabs/partition/internal/store"
)

// appMarkJSON is a ready mark written through the app with the id.
func appMarkJSON(body string, app int, clientID string) m {
	return m{"id": 50, "body": "<!-- ready: sha256=" + bodyHash(body) + " -->\nReady.", "author_association": "NONE",
		"user": m{"login": "some-app[bot]", "type": "Bot"}, "performed_via_github_app": m{"id": app, "client_id": clientID}}
}

func logRelease(t *testing.T, log *memory, repository string, number int, body string) {
	t.Helper()
	data, err := json.Marshal(events.Release{Repo: repository, Issue: number, BodySHA256: bodyHash(body), By: "owner", Reason: "test"})
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := log.AppendEvent(context.Background(), store.NewEvent{Source: store.SourceDispatcher,
		Key: events.ReleaseKey(repository, number, bodyHash(body)), Type: events.IssueReleased, Payload: data}); err != nil {
		t.Fatal(err)
	}
}

func observe7(t *testing.T, s *Source) {
	t.Helper()
	if err := s.ObserveItem(context.Background(), ViaReader, repo, 7); err != nil {
		t.Fatal(err)
	}
}

// gitHubEvents are the keys of the events of GitHub, without the releases the
// test recorded.
func gitHubEvents(log *memory) []string {
	log.mu.Lock()
	defer log.mu.Unlock()
	var out []string
	for _, ev := range log.events {
		if ev.Source == events.SourceGitHub && ev.Type != store.EventGitHubCalls {
			out = append(out, ev.Type+" "+ev.Key)
		}
	}
	return out
}

func TestAMarkOfTheAppCountsOnlyWithARecord(t *testing.T) {
	other := "another text"
	for name, c := range map[string]struct {
		mark    m
		record  func(*testing.T, *memory)
		accepts bool
	}{
		"with a record": {appMarkJSON(body7, 1, "Iv1"), func(t *testing.T, l *memory) { logRelease(t, l, repo, 7, body7) }, true},
		"a record in another case of the repository": {appMarkJSON(body7, 1, "Iv1"),
			func(t *testing.T, l *memory) { logRelease(t, l, strings.ToUpper(repo), 7, body7) }, true},
		"without a record":   {appMarkJSON(body7, 1, "Iv1"), func(*testing.T, *memory) {}, false},
		"another hash":       {appMarkJSON(body7, 1, "Iv1"), func(t *testing.T, l *memory) { logRelease(t, l, repo, 7, other) }, false},
		"another repository": {appMarkJSON(body7, 1, "Iv1"), func(t *testing.T, l *memory) { logRelease(t, l, "GravionLabs/other", 7, body7) }, false},
		"another issue":      {appMarkJSON(body7, 1, "Iv1"), func(t *testing.T, l *memory) { logRelease(t, l, repo, 8, body7) }, false},
		"another app":        {appMarkJSON(body7, 2, "Iv2"), func(t *testing.T, l *memory) { logRelease(t, l, repo, 7, body7) }, false},
		"a bot without an app, trusted and with write access": {
			m{"body": appMarkJSON(body7, 1, "")["body"], "author_association": "COLLABORATOR", "user": m{"login": "owner", "type": "Bot"}},
			func(t *testing.T, l *memory) { logRelease(t, l, repo, 7, body7) }, false},
	} {
		t.Run(name, func(t *testing.T) {
			f := newFake(t)
			f.ready(body7)
			f.set("/issues/7/comments?per_page=100", []m{c.mark})
			s, log := newSource(t, f)
			c.record(t, log)
			observe7(t, s)
			if c.accepts {
				equal(t, gitHubEvents(log), accepted(hash7))
			} else {
				equal(t, gitHubEvents(log))
			}
		})
	}
}

func TestTheClientIDOfTheAppNamesItsMarks(t *testing.T) {
	c := &Client{appID: "Iv1"}
	var co comment
	data, _ := json.Marshal(appMarkJSON(body7, 9, "Iv1"))
	if err := json.Unmarshal(data, &co); err != nil || !ownsMark(t, c, co) {
		t.Errorf("own = false, %v", err)
	}
}

func TestAChangedTextEndsTheReleaseOfTheApp(t *testing.T) {
	f := newFake(t)
	f.ready(body7)
	f.set("/issues/7/comments?per_page=100", []m{appMarkJSON(body7, 1, "")})
	s, log := newSource(t, f)
	logRelease(t, log, repo, 7, body7)
	observe7(t, s)
	f.set("/issues/7", issueJSON(7, "open", "changed", "ready"))
	observe7(t, s)
	equal(t, gitHubEvents(log), accepted(hash7), withdrawn(hash7))
}

func TestTheLastMarkThatCountsDecides(t *testing.T) {
	old := "an older text"
	person := func(body string) m { return markJSON(body, "OWNER", "owner") }
	for name, c := range map[string]struct {
		marks   []m
		accepts bool
	}{
		"a person after the app":                    {[]m{appMarkJSON(old, 1, ""), person(body7)}, true},
		"a person with another text after the app":  {[]m{appMarkJSON(body7, 1, ""), person(old)}, false},
		"the app with another text after a person":  {[]m{person(body7), appMarkJSON(old, 1, "")}, false},
		"the app after a person with another text":  {[]m{person(old), appMarkJSON(body7, 1, "")}, true},
		"an app mark without record after a person": {[]m{person(body7), appMarkJSON("never", 1, "")}, true},
		"another app after a person":                {[]m{person(body7), appMarkJSON(old, 2, "")}, true},
	} {
		t.Run(name, func(t *testing.T) {
			f := newFake(t)
			f.ready(body7)
			f.set("/issues/7/comments?per_page=100", c.marks)
			s, log := newSource(t, f)
			logRelease(t, log, repo, 7, body7)
			logRelease(t, log, repo, 7, old)
			observe7(t, s)
			if c.accepts {
				equal(t, gitHubEvents(log), accepted(hash7))
			} else {
				equal(t, gitHubEvents(log))
			}
		})
	}
}

// brokenLog fails the lookup of a release.
type brokenLog struct{ *memory }

func (brokenLog) EventByKey(context.Context, string, string) (*store.Event, error) {
	return nil, errors.New("the database is down")
}

func TestAFailedReadOfTheRecordIsAnError(t *testing.T) {
	f := newFake(t)
	f.ready(body7)
	f.set("/issues/7/comments?per_page=100", []m{appMarkJSON(body7, 1, "")})
	log := &memory{}
	client := newAppClient(t, f)
	s, err := NewSource(checksOf(client), issuesOf(client), brokenLog{log}, []string{repo}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.ObserveItem(context.Background(), ViaReader, repo, 7); err == nil || !strings.Contains(err.Error(), "down") {
		t.Errorf("err = %v", err)
	}
	equal(t, gitHubEvents(log))
}

// appWrites serves issue 7 and takes the writes of the app.
type appWrites struct {
	body, state string
	labels      []string
	comments    []m
	writes      []string
	fail        string
}

func (a *appWrites) serve(f *fake) {
	base := "/repos/" + repo
	f.override = func(w http.ResponseWriter, r *http.Request) bool {
		switch {
		case r.Method == http.MethodGet && r.URL.Path == base+"/issues/7":
			_ = json.NewEncoder(w).Encode(issueJSON(7, a.state, a.body, a.labels...))
		case r.Method == http.MethodGet && r.URL.Path == base+"/issues/7/comments":
			_ = json.NewEncoder(w).Encode(append([]m{}, a.comments...))
		case r.Method != http.MethodPost || !strings.HasPrefix(r.URL.Path, base+"/issues/7/"):
			return false
		default:
			path := strings.TrimPrefix(r.URL.Path, base)
			if a.fail == path {
				w.WriteHeader(http.StatusBadGateway)
				return true
			}
			if !strings.HasPrefix(r.Header.Get("Authorization"), "Bearer ghs_") {
				f.t.Error("not written with the app")
			}
			a.writes = append(a.writes, "POST "+path)
			data, _ := io.ReadAll(r.Body)
			var in struct {
				Body   string   `json:"body"`
				Labels []string `json:"labels"`
			}
			_ = json.Unmarshal(data, &in)
			if in.Body != "" {
				a.comments = append(a.comments, m{"id": 100 + len(a.comments), "body": in.Body, "author_association": "NONE",
					"user": m{"login": "partition[bot]", "type": "Bot"}, "performed_via_github_app": m{"id": 1}})
			}
			a.labels = append(a.labels, in.Labels...)
			fmt.Fprint(w, `{}`)
		}
		return true
	}
}

func TestWriteReleaseMarkWritesLabelThenMarkOnce(t *testing.T) {
	f := newFake(t)
	f.ready(body7)
	a := &appWrites{body: body7, state: "open"}
	a.serve(f)
	c := newAppClient(t, f)
	ctx := context.Background()

	// Cut off between the label and the mark, then finished.
	a.fail = "/issues/7/comments"
	if err := issuesOf(c).WriteReleaseMark(ctx, item7, hash7, []string{"ready"}, 4); err == nil || errors.Is(err, events.ErrReleaseEnded) {
		t.Fatalf("err = %v", err)
	}
	a.fail = ""
	if err := issuesOf(c).WriteReleaseMark(ctx, item7, hash7, []string{"ready"}, 4); err != nil {
		t.Fatal(err)
	}
	equal(t, a.writes, "POST /issues/7/labels", "POST /issues/7/comments")

	// A person removes the label; the written release adds nothing again.
	a.labels, a.writes = nil, nil
	if err := issuesOf(c).WriteReleaseMark(ctx, item7, hash7, []string{"ready"}, 4); err != nil {
		t.Fatal(err)
	}
	equal(t, a.writes)

	// A new release of the same text is written anew.
	if err := issuesOf(c).WriteReleaseMark(ctx, item7, hash7, []string{"ready"}, 9); err != nil {
		t.Fatal(err)
	}
	equal(t, a.writes, "POST /issues/7/labels", "POST /issues/7/comments")

	s, log := newSource(t, f)
	logRelease(t, log, repo, 7, body7)
	observe7(t, s)
	equal(t, gitHubEvents(log), accepted(hash7))
}

func TestWriteReleaseMarkLeavesAnOldNameOfTheAcceptLabel(t *testing.T) {
	f := newFake(t)
	a := &appWrites{body: body7, state: "open", labels: []string{"agent:auto"}}
	a.serve(f)
	if err := issuesOf(newAppClient(t, f)).WriteReleaseMark(context.Background(), item7, hash7, []string{"partition:auto", "agent:auto"}, 4); err != nil {
		t.Fatal(err)
	}
	equal(t, a.writes, "POST /issues/7/comments")
}

func TestWriteReleaseMarkWritesNothingForAnotherIssueThanReleased(t *testing.T) {
	for name, a := range map[string]*appWrites{
		"changed": {body: "changed", state: "open"},
		"closed":  {body: body7, state: "closed"},
	} {
		t.Run(name, func(t *testing.T) {
			f := newFake(t)
			a.serve(f)
			err := issuesOf(newAppClient(t, f)).WriteReleaseMark(context.Background(), item7, hash7, []string{"ready"}, 4)
			if !errors.Is(err, events.ErrReleaseEnded) {
				t.Errorf("err = %v", err)
			}
			equal(t, a.writes)
		})
	}
	t.Run("gone", func(t *testing.T) {
		err := issuesOf(newAppClient(t, newFake(t))).WriteReleaseMark(context.Background(), item7, hash7, []string{"ready"}, 4)
		if !errors.Is(err, events.ErrReleaseEnded) {
			t.Errorf("err = %v", err)
		}
	})
}

func TestReadinessSaysThatOnlyTheDispatcherJudgesAMarkOfAnApp(t *testing.T) {
	old := "an older text"
	for name, c := range map[string]struct {
		marks []m
		want  string
	}{
		"only an app":                      {[]m{appMarkJSON(body7, 1, "")}, ReasonAppMark},
		"app after a person of an older":   {[]m{markJSON(old, "OWNER", "owner"), appMarkJSON(body7, 1, "")}, ReasonAppMark},
		"app of an older after a person":   {[]m{markJSON(body7, "OWNER", "owner"), appMarkJSON(old, 1, "")}, ReasonAppMark},
		"a person after the app":           {[]m{appMarkJSON(old, 1, ""), markJSON(body7, "OWNER", "owner")}, ""},
		"app with the hash of the person":  {[]m{markJSON(body7, "OWNER", "owner"), appMarkJSON(body7, 1, "")}, ""},
		"app of an older text and nothing": {[]m{appMarkJSON(old, 1, "")}, "mark: no ready mark holds for the current text"},
	} {
		t.Run(name, func(t *testing.T) {
			f := readyFake(t, body7, "ready")
			f.set("/issues/7/comments?per_page=100", c.marks)
			got, err := issuesOf(newPerson(t, f)).markReason(context.Background(), item7, hash7)
			if err != nil || got != c.want {
				t.Errorf("reason = %q, %v; want %q", got, err, c.want)
			}
		})
	}
}

func TestSetReadyOutranksALaterMarkOfAnApp(t *testing.T) {
	f := readyFake(t, body7, "ready")
	writes := f.writable("owner", m{"id": 1, "body": markJSON(body7, "", "")["body"], "author_association": "OWNER", "user": m{"login": "owner"}},
		appMarkJSON("an older text", 1, ""))
	if done := setReady(t, newPerson(t, f)); done != (Marked{Comment: "added"}) {
		t.Errorf("done = %+v", done)
	}
	equal(t, *writes, "POST /issues/7/comments")
}

func ownsMark(t *testing.T, c *Client, co comment) bool {
	t.Helper()
	own, err := c.own(context.Background(), co.User, co.App)
	if err != nil {
		t.Fatal(err)
	}
	return own
}
