package github

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/GravionLabs/partition/internal/config"
	"github.com/GravionLabs/partition/internal/events"
	"github.com/GravionLabs/partition/internal/store"
)

const acceptedLabel = config.DefaultAcceptedLabel

// acceptedSource is a source whose repository has the open issue 12 with the
// accepted label, set by alice with the event 5.
func acceptedSource(t *testing.T, f *fake) (*Source, *memory) {
	t.Helper()
	f.issue12("open", "one", "Partition:Accepted")
	f.labelEvents(acceptedEvent(5, "alice", "User"))
	f.set("/collaborators/alice/permission", m{"permission": "write"})
	f.edited("one", "", "")
	source, log := newSource(t, f)
	file, err := new(config.File).WithStored(config.Stored{Repos: []config.Repo{{Repo: repo, Base: "main", User: "u"}}})
	if err != nil {
		t.Fatal(err)
	}
	source.UseRepositories(func() Repositories { return file })
	return source, log
}

func acceptedEvent(id int, login, kind string) m {
	return m{"id": id, "event": "labeled", "created_at": "2030-01-02T10:00:00Z", "label": m{"name": acceptedLabel},
		"actor": m{"login": login, "type": kind}}
}

// edited is the answer about the text, with the time of its last edit and of
// the last change of the title, empty for never.
func (f *fake) edited(body, at, renamed string) {
	edit, renames := "null", ""
	if at != "" {
		edit = `"` + at + `"`
	}
	if renamed != "" {
		renames = `{"createdAt":"` + renamed + `"}`
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	f.graphql = fmt.Sprintf(`{"data":{"repository":{"issue":{"title":"[PBI] feat: x","body":%q,"lastEditedAt":%s,"timelineItems":{"nodes":[%s]}}}}}`,
		body, edit, renames)
}

func acceptedFacts(t *testing.T, log *memory) []events.AcceptedLabel {
	t.Helper()
	var out []events.AcceptedLabel
	for _, ev := range log.events {
		if ev.Type != events.AcceptedLabeled {
			continue
		}
		var p events.AcceptedLabel
		if err := json.Unmarshal(ev.Payload, &p); err != nil || ev.Item != nil {
			t.Fatal(err, ev.Item)
		}
		out = append(out, p)
	}
	return out
}

func observeAccepted(t *testing.T, s *Source) {
	t.Helper()
	for _, via := range []Via{ViaReader, ViaWebhook} {
		if err := s.ObserveItem(context.Background(), via, repo, 12); err != nil {
			t.Fatal(err)
		}
	}
}

func TestASettingOfTheAcceptedLabelIsRecordedOnceWithItsFacts(t *testing.T) {
	f := newFake(t)
	source, log := acceptedSource(t, f)
	f.edited("one", "2030-01-02T09:00:00Z", "2030-01-02T09:30:00Z")
	observeAccepted(t, source)
	at := time.Date(2030, 1, 2, 10, 0, 0, 0, time.UTC)
	want := events.AcceptedLabel{Repo: repo, Issue: 12, Label: acceptedLabel, LabelEvent: 5, At: at,
		By: "alice", ByKind: events.SetByPerson, WriteAccess: true,
		TextSHA256: textHash(issue{Title: "[PBI] feat: x", Body: "one"}), BodySHA256: bodyHash("one"),
		EditedAt: at.Add(-time.Hour), RenamedAt: at.Add(-30 * time.Minute)}
	if got := acceptedFacts(t, log); len(got) != 1 || got[0] != want {
		t.Fatalf("%+v", got)
	}
	// What is recorded is not read again.
	if n := f.count("POST /graphql"); n != 1 {
		t.Errorf("%d reads of the text", n)
	}
	// Taken off and set again it is another setting, a changed text is not.
	f.issue12("open", "two", acceptedLabel)
	observeAccepted(t, source)
	f.labelEvents(acceptedEvent(5, "alice", "User"),
		m{"id": 6, "event": "unlabeled", "label": m{"name": acceptedLabel}}, acceptedEvent(7, "alice", "User"))
	observeAccepted(t, source)
	if got := acceptedFacts(t, log); len(got) != 2 || got[1].LabelEvent != 7 {
		t.Errorf("%+v", got)
	}
}

func TestWhoSetTheAcceptedLabelAndMayWrite(t *testing.T) {
	throughApp := acceptedEvent(5, "alice", "User")
	throughApp["performed_via_github_app"] = m{"id": 9}
	for name, c := range map[string]struct {
		event      m
		permission string
		kind       string
		write      bool
	}{
		"admin":                     {acceptedEvent(5, "alice", "User"), "admin", events.SetByPerson, true},
		"triage":                    {acceptedEvent(5, "alice", "User"), "read", events.SetByPerson, false},
		"no collaborator":           {acceptedEvent(5, "bob", "User"), "", events.SetByPerson, false},
		"a bot":                     {acceptedEvent(5, "helper", "Bot"), "", events.SetByBot, false},
		"an app":                    {byApp(acceptedEvent(5, "helper[bot]", "Bot")), "", events.SetByApp, false},
		"a person through an app":   {throughApp, "admin", events.SetByApp, false},
		"somebody GitHub names not": {acceptedEvent(5, "", ""), "", events.SetByBot, false},
	} {
		f := newFake(t)
		source, log := acceptedSource(t, f)
		f.labelEvents(c.event)
		f.set("/collaborators/alice/permission", m{"permission": c.permission})
		observeAccepted(t, source)
		if got := acceptedFacts(t, log); len(got) != 1 || got[0].ByKind != c.kind || got[0].WriteAccess != c.write {
			t.Errorf("%s: %+v", name, got)
		}
	}
}

func TestAnAcceptedLabelWithoutAnEventIsRecordedAfterAWait(t *testing.T) {
	f := newFake(t)
	source, log := acceptedSource(t, f)
	// As after a rename of the label: the events keep the old name.
	old := acceptedEvent(5, "alice", "User")
	old["label"] = m{"name": "old"}
	f.labelEvents(m{"id": 3, "event": "unlabeled", "label": m{"name": acceptedLabel}}, old)
	observeAccepted(t, source)
	if got := acceptedFacts(t, log); len(got) != 0 {
		t.Fatalf("recorded before GitHub had time to name the event: %+v", got)
	}
	f.advance(unknownWait)
	observeAccepted(t, source)
	want := events.AcceptedLabel{Repo: repo, Issue: 12, Label: acceptedLabel, After: 3}
	if got := acceptedFacts(t, log); len(got) != 1 || got[0] != want {
		t.Errorf("%+v", got)
	}
}

func TestAFailedReadOfAnAcceptedLabelRecordsNothingAndIsTriedAgain(t *testing.T) {
	for _, path := range []string{"/issues/12/events", "/collaborators/alice/permission", "/graphql"} {
		f := newFake(t)
		source, log := acceptedSource(t, f)
		f.override = func(w http.ResponseWriter, r *http.Request) bool {
			if !strings.HasSuffix(r.URL.Path, path) {
				return false
			}
			w.WriteHeader(http.StatusInternalServerError)
			return true
		}
		if err := source.ObserveItem(context.Background(), ViaReader, repo, 12); err == nil || len(log.events) != 0 {
			t.Errorf("%s: %v, %d events", path, err, len(log.events))
		}
		if f.count("POST /repos/"+repo+"/issues") != 0 {
			t.Errorf("%s: a comment was written", path)
		}
		f.mu.Lock()
		f.override = nil
		f.mu.Unlock()
		observeAccepted(t, source)
		if got := acceptedFacts(t, log); len(got) != 1 {
			t.Errorf("%s: %+v", path, got)
		}
	}
}

func TestWhereTheAcceptedLabelAsksNothing(t *testing.T) {
	pull := issueJSON(12, "open", "one", acceptedLabel)
	pull["pull_request"] = m{}
	for name, issue := range map[string]m{
		"closed":         issueJSON(12, "closed", "one", acceptedLabel),
		"taken off":      issueJSON(12, "open", "one"),
		"a pull request": pull,
	} {
		f := newFake(t)
		source, log := acceptedSource(t, f)
		f.set("/issues/12", issue)
		observeAccepted(t, source)
		if got := acceptedFacts(t, log); len(got) != 0 {
			t.Errorf("%s: %+v", name, got)
		}
	}
}

// The dispatcher closes the collecting issue of a run that ended.
func TestTheAcceptedLabelOnAClosedCollectingIssueIsRecorded(t *testing.T) {
	f := newFake(t)
	source, log := acceptedSource(t, f)
	f.issue12("closed", "one", acceptedLabel, config.RefinementLabel)
	f.set("/issues?state=open&labels=ready&per_page=100", []m{})
	f.set("/issues?state=open&labels=partition%3Aaccepted&per_page=100", []m{})
	f.set(closedCollecting, []m{{"number": 12}})
	if err := source.reconcileItems(context.Background(), repo); err != nil {
		t.Fatal(err)
	}
	// The listing alone finds it: without webhooks nothing else does.
	if got := acceptedFacts(t, log); len(got) != 1 || !got[0].Collecting || got[0].LabelEvent != 5 {
		t.Errorf("%+v", got)
	}
}

// closedCollecting lists the closed collecting issues with the accepted label.
const closedCollecting = "/issues?state=closed&labels=partition%3Aaccepted%2Cpartition%3Arefinement&per_page=100"

func TestTheReaderListsTheAcceptedLabelOnlyWhileItIsOn(t *testing.T) {
	const listed = "/issues?state=open&labels=partition%3Aaccepted&per_page=100"
	for _, on := range []bool{true, false} {
		f := newFake(t)
		source, log := acceptedSource(t, f)
		file, err := new(config.File).WithStored(config.Stored{Repos: []config.Repo{{Repo: repo, Base: "main", User: "u", AcceptByLabel: &on}}})
		if err != nil {
			t.Fatal(err)
		}
		source.UseRepositories(func() Repositories { return file })
		f.set("/issues?state=open&labels=ready&per_page=100", []m{})
		f.set(listed, []m{{"number": 12}})
		f.set(closedCollecting, []m{})
		if err := source.reconcileItems(context.Background(), repo); err != nil {
			t.Fatal(err)
		}
		if asked := f.count("GET /repos/"+repo+listed) == 1; asked != on || (len(acceptedFacts(t, log)) == 1) != on {
			t.Errorf("on %t: asked %t, %d events", on, asked, len(log.events))
		}
	}
}

func TestTheAcceptedLabelComesOffOnlyForItsSetting(t *testing.T) {
	f := newFake(t)
	acceptedSource(t, f)
	var deleted []string
	f.override = func(_ http.ResponseWriter, r *http.Request) bool {
		if r.Method == http.MethodDelete {
			deleted = append(deleted, r.URL.Path)
		}
		return r.Method == http.MethodDelete
	}
	c, item := newAppClient(t, f), store.ItemRef{Repo: repo, Number: 12}
	// Set anew since by the event 5.
	if err := c.RemoveAcceptedLabel(context.Background(), item, acceptedLabel, 4); err != nil || len(deleted) != 0 {
		t.Errorf("%v, %q", err, deleted)
	}
	if err := c.RemoveAcceptedLabel(context.Background(), item, acceptedLabel, 5); err != nil ||
		!slices.Equal(deleted, []string{"/repos/" + repo + "/issues/12/labels/partition:accepted"}) {
		t.Errorf("%v, %q", err, deleted)
	}
}
