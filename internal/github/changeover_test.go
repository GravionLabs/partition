package github

// The changeover from agent:<action> to partition:<action> (#582).

import (
	"context"
	"encoding/json"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/GravionLabs/partition/internal/config"
	"github.com/GravionLabs/partition/internal/events"
	"github.com/GravionLabs/partition/internal/store"
)

// changeover makes s read repo with the accept label agent:auto and planning
// sessions, its changeover ended or not.
func changeover(t *testing.T, s *Source, ended bool) {
	t.Helper()
	accept := "agent:auto"
	f, err := new(config.File).WithStored(config.Stored{Repos: []config.Repo{{
		Repo: repo, Base: "main", User: "u", AcceptLabel: &accept, PlanIssues: true, OldLabelsEnded: ended,
	}}})
	if err != nil {
		t.Fatal(err)
	}
	s.UseRepositories(func() Repositories { return f })
}

func observe(t *testing.T, s *Source, number int) {
	t.Helper()
	if err := s.ObserveItem(context.Background(), ViaReader, repo, number); err != nil {
		t.Fatal(err)
	}
}

func TestAnIssueThatChangesTheNameOfTheAcceptLabelStaysAccepted(t *testing.T) {
	f := newFake(t)
	f.ready(body7)
	f.set("/issues/7/events?per_page=100", []m{})
	s, log := newSource(t, f)
	changeover(t, s, false)
	for _, labels := range [][]string{{"agent:auto"}, {"agent:auto", "partition:auto"}, {"Partition:Auto"}, {"agent:auto"}} {
		f.set("/issues/7", issueJSON(7, "open", body7, labels...))
		observe(t, s, 7)
		equal(t, log.keys(), accepted(hash7))
	}
}

func TestAfterTheChangeoverOnlyTheNewAcceptLabelCounts(t *testing.T) {
	f := newFake(t)
	f.ready(body7)
	f.set("/issues/7/events?per_page=100", []m{})
	s, log := newSource(t, f)
	changeover(t, s, false)
	f.set("/issues/7", issueJSON(7, "open", body7, "agent:auto"))
	observe(t, s, 7)
	changeover(t, s, true)
	observe(t, s, 7)
	equal(t, log.keys(), accepted(hash7), withdrawn(hash7))
}

func TestTheReaderListsBothNamesUntilTheChangeoverEnds(t *testing.T) {
	list := func(label string) string { return "/issues?state=open&labels=" + label + "&per_page=100" }
	for ended, want := range map[bool]int{false: 1, true: 0} {
		f := newFake(t)
		f.ready(body7)
		f.set("/issues/7", issueJSON(7, "open", body7, "agent:auto"))
		f.set("/issues/7/events?per_page=100", []m{})
		f.set(list("partition%3Aauto"), []m{})
		f.set(list("partition%3Aplan"), []m{})
		f.set(list("partition%3Aaccepted"), []m{})
		f.set(closedCollecting, []m{})
		if !ended {
			f.set(list("agent%3Aauto"), []m{{"number": 7}})
			f.set(list("agent%3Aplan"), []m{})
		}
		s, log := newSource(t, f)
		changeover(t, s, ended)
		// A list of an old name is not served once it has ended.
		if err := s.reconcileItems(context.Background(), repo); err != nil {
			t.Fatal(ended, err)
		}
		if len(log.events) != want {
			t.Errorf("ended %t: %d events, want %d", ended, len(log.events), want)
		}
	}
}

// Criterion 2: an issue that changes the name of the plan label is not planned
// again, while taking the label off and setting it anew still asks.
func TestTheChangeOfTheNameOfThePlanLabelAsksForNoSecondPlan(t *testing.T) {
	start := time.Date(2026, 12, 24, 10, 0, 0, 0, time.UTC)
	event := func(id int, kind, name, actor string, after time.Duration) m {
		return byApp(m{"id": id, "event": kind, "label": m{"name": name}, "actor": m{"type": actor}, "created_at": start.Add(after)})
	}
	old := event(1, "labeled", "agent:plan", "User", 0)
	for name, c := range map[string]struct {
		events []m
		labels []string
		want   int
	}{
		"the new name beside the old": {
			[]m{old, event(2, "labeled", "partition:plan", "User", time.Hour)}, []string{"agent:plan", "partition:plan"}, 1},
		"then the old name off": {
			[]m{old, event(2, "labeled", "partition:plan", "User", time.Hour), event(3, "unlabeled", "agent:plan", "User", 2*time.Hour)},
			[]string{"partition:plan"}, 1},
		"a person exchanges the names": {
			[]m{old, event(2, "unlabeled", "agent:plan", "User", time.Hour), event(3, "labeled", "partition:plan", "User", time.Hour+time.Minute)},
			[]string{"partition:plan"}, 1},
		"the other name long after": {
			[]m{old, event(2, "unlabeled", "agent:plan", "User", time.Hour), event(3, "labeled", "partition:plan", "User", 2*time.Hour)},
			[]string{"partition:plan"}, 2},
		"asked again after partition took it off": {
			[]m{old, event(2, "unlabeled", "agent:plan", "Bot", time.Hour), event(3, "labeled", "partition:plan", "User", time.Hour+time.Minute)},
			[]string{"partition:plan"}, 2},
		// A rename of the label writes no event.
		"asked again after partition took the renamed label off": {
			[]m{old, event(2, "unlabeled", "partition:plan", "Bot", time.Hour), event(3, "labeled", "partition:plan", "User", 2*time.Hour)},
			[]string{"partition:plan"}, 2},
		"a person exchanges the renamed label back": {
			[]m{old, event(2, "unlabeled", "partition:plan", "User", time.Hour), event(3, "labeled", "agent:plan", "User", time.Hour+time.Minute)},
			[]string{"agent:plan"}, 1},
		"the same name set again": {
			[]m{old, event(2, "unlabeled", "agent:plan", "User", time.Hour), event(3, "labeled", "agent:plan", "User", time.Hour+time.Minute)},
			[]string{"agent:plan"}, 2},
	} {
		t.Run(name, func(t *testing.T) {
			f := newFake(t)
			s, log := newSource(t, f)
			changeover(t, s, false)
			f.issue12("open", "one", "agent:plan")
			f.labelEvents(old)
			observe(t, s, 12)
			f.issue12("open", "one", c.labels...)
			f.labelEvents(c.events...)
			observe(t, s, 12)
			observe(t, s, 12)
			if len(log.events) != c.want {
				t.Errorf("%d plans asked for, want %d", len(log.events), c.want)
			}
			// The history counts both names also once the old one is over.
			if name == "then the old name off" {
				changeover(t, s, true)
				observe(t, s, 12)
				if len(log.events) != 1 {
					t.Errorf("asked again at the end of the changeover: %d", len(log.events))
				}
			}
		})
	}
}

func TestAPlanUnderTheOldNameEndsWithTheChangeover(t *testing.T) {
	f := newFake(t)
	s, log := newSource(t, f)
	f.issue12("open", "one", "agent:plan")
	f.labelEvents()
	changeover(t, s, true)
	observe(t, s, 12)
	if len(log.events) != 0 {
		t.Fatalf("%+v", log.events)
	}
	changeover(t, s, false)
	observe(t, s, 12)
	var plan events.Plan
	if len(log.events) != 1 || json.Unmarshal(log.events[0].Payload, &plan) != nil || plan.Label != "agent:plan" {
		t.Errorf("%+v %+v", log.events, plan)
	}
}

func TestThePlanLabelIsRemovedUnderTheNamesTheIssueHas(t *testing.T) {
	for name, c := range map[string]struct {
		asked        string
		labels, want []string
	}{
		"asked under the old, has the new": {"agent:plan", []string{"partition:plan"}, []string{"partition:plan"}},
		"asked under the new, has the old": {"partition:plan", []string{"agent:plan"}, []string{"agent:plan"}},
		"has both":                         {"partition:plan", []string{"agent:plan", "partition:plan"}, []string{"partition:plan", "agent:plan"}},
		"has neither":                      {"partition:plan", []string{"bug"}, nil},
	} {
		t.Run(name, func(t *testing.T) {
			f := newFake(t)
			f.issue12("open", "one", c.labels...)
			var deleted []string
			f.override = func(w http.ResponseWriter, r *http.Request) bool {
				if r.Method != http.MethodDelete {
					return false
				}
				deleted = append(deleted, r.URL.EscapedPath())
				w.Write([]byte(`[]`))
				return true
			}
			removed, err := newAppClient(t, f).RemovePlanLabel(context.Background(), store.ItemRef{Repo: repo, Number: 12},
				c.asked, textHash(issue{Title: "[PBI] feat: x", Body: "one"}))
			var want []string
			for _, l := range c.want {
				want = append(want, issue12+"/labels/"+l)
			}
			if err != nil || removed != (want != nil) || !slices.Equal(deleted, want) {
				t.Errorf("removed %t %v, %v; want %v", removed, deleted, err, want)
			}
		})
	}
}

func TestProposalsUnderTheOldNameAreStillFound(t *testing.T) {
	f := newFake(t)
	mark := events.ProposalMark{Entry: "task-1/5/1", Fingerprints: []string{strings.Repeat("a", 64)}}
	issue := func(number int) m {
		return byApp(m{"number": number, "state": "open", "body": mark.String(), "user": m{"type": "Bot"}})
	}
	path := func(label string) string {
		return "/issues?state=all&labels=" + label + "&sort=created&direction=asc&per_page=100"
	}
	f.set(path("partition%3Aproposal"), []m{issue(2), issue(3)})
	f.set(path("agent%3Aproposal"), []m{issue(1), issue(2)})
	got, err := newAppClient(t, f).Proposals(context.Background(), repo, config.LabelNames(config.ProposalLabel, false), nil)
	if err != nil {
		t.Fatal(err)
	}
	var numbers []int
	for _, p := range got {
		numbers = append(numbers, p.Number)
	}
	if !slices.Equal(numbers, []int{1, 2, 3}) {
		t.Errorf("%v", numbers)
	}
}

func TestSetReadyAddsNoSecondNameAndWritesTheNewOne(t *testing.T) {
	accept := config.LabelNames("agent:auto", false)
	for name, c := range map[string]struct {
		labels []string
		added  bool
	}{"has the old name": {[]string{"agent:auto"}, false}, "has none": {nil, true}} {
		t.Run(name, func(t *testing.T) {
			f := readyFake(t, body7, c.labels...)
			f.writable("owner")
			write := f.override
			var sent []string
			f.override = func(w http.ResponseWriter, r *http.Request) bool {
				if r.Method != http.MethodPost || !strings.HasSuffix(r.URL.Path, "/labels") {
					return write(w, r)
				}
				var body struct {
					Labels []string `json:"labels"`
				}
				_ = json.NewDecoder(r.Body).Decode(&body)
				sent = append(sent, body.Labels...)
				w.Write([]byte(`{}`))
				return true
			}
			person := newPerson(t, f)
			shown, err := issuesOf(person).Show(context.Background(), item7)
			if err != nil {
				t.Fatal(err)
			}
			done, err := issuesOf(person).SetReady(context.Background(), item7, shown, accept, "owner", time.Now())
			if err != nil {
				t.Fatal(err)
			}
			if done.Label != c.added || (c.added && !slices.Equal(sent, []string{"partition:auto"})) || (!c.added && len(sent) != 0) {
				t.Errorf("added %t, sent %v", done.Label, sent)
			}
		})
	}
}
