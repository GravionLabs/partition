package github

import (
	"context"
	"net/http"
	"slices"
	"strings"
	"testing"

	"github.com/GravionLabs/partition/internal/store"
)

const blockedByURI = "/issues/7/dependencies/blocked_by?per_page=100"

// blockedIssue7 sets up issue 7 as ready but for two open blockers, one of them
// elsewhere, in the shape GitHub gives an issue without a parent.
func (f *fake) blockedIssue7(body string) m {
	f.ready(body)
	f.pulls()
	issue := issueJSON(7, "open", body, "ready")
	issue["sub_issues_summary"] = m{"total": 0}
	f.set("/issues?state=open&labels=ready&per_page=100", []m{issue})
	f.set("/issues/7", issue)
	other := issueJSON(2, "open", "")
	other["repository_url"] = "https://api.github.com/repos/acme/lib"
	f.set(blockedByURI, []m{issueJSON(3, "open", ""), issueJSON(4, "closed", ""), other})
	return issue
}

func listedRefs(s *Source) []string {
	issues, _ := s.Blocked()
	out := []string{}
	for _, i := range issues {
		out = append(out, i.Ref.String()+" "+strings.Join(i.Blockers, " "))
	}
	return out
}

var wantBlocked = repo + "#7 " + repo + "#3 acme/lib#2"

func TestAnIssueThatWaitsForABlockerIsListedAndAppendsNothing(t *testing.T) {
	f := newFake(t)
	f.blockedIssue7(body7)
	s, log := newSource(t, f)

	issues, unread := s.Blocked()
	if len(issues) != 0 || !slices.Equal(unread, []string{repo}) {
		t.Fatalf("before the first read: %v, unread %v", issues, unread)
	}
	reconcile(t, s)

	issues, unread = s.Blocked()
	if len(unread) != 0 {
		t.Errorf("unread %v", unread)
	}
	equal(t, listedRefs(s), wantBlocked)
	if issues[0].Title != "[PBI] feat: x" || !issues[0].ReadAt.Equal(f.Now()) {
		t.Errorf("entry %+v", issues[0])
	}
	// No acceptance, so no item and no job can follow.
	equal(t, log.keys())

	// After a restart the first read lists it again.
	restarted, _ := newSource(t, f)
	reconcile(t, restarted)
	equal(t, listedRefs(restarted), wantBlocked)
}

func TestAnUnchangedBlockedIssueCostsNoQuota(t *testing.T) {
	for name, parent := range map[string]bool{"without a parent": false, "with a parent": true} {
		t.Run(name, func(t *testing.T) {
			f := newFake(t)
			issue := f.blockedIssue7(body7)
			if parent {
				issue["parent_issue_url"] = "https://api.github.com/repos/" + repo + "/issues/5"
				f.set("/issues/7", issue)
				f.set("/issues/7/parent", issueJSON(5, "open", ""))
			}
			s, _ := newSource(t, f)
			reconcile(t, s)
			s.client.TakeCounts()

			f.advance(1)
			reconcile(t, s)

			equal(t, listedRefs(s), wantBlocked)
			seen := 0
			for _, c := range s.client.TakeCounts() {
				if !strings.Contains(c.Route, "/issues") && !strings.Contains(c.Route, "/collaborators") {
					continue
				}
				seen++
				if c.Calls != c.NotModified {
					t.Errorf("%s: %d calls, %d not modified", c.Route, c.Calls, c.NotModified)
				}
			}
			if seen == 0 {
				t.Error("nothing was read")
			}
		})
	}
}

func TestWhatElseHoldsAnIssueBackKeepsItOffTheList(t *testing.T) {
	feature := issueJSON(5, "open", "Requires: "+repo+"@M001 released")
	feature["title"] = "[Feature] x"
	for name, change := range map[string]func(f *fake, issue m){
		"no mark": func(f *fake, _ m) { f.set("/issues/7/comments?per_page=100", []m{}) },
		"a Requires: line": func(f *fake, issue m) {
			issue["body"] = "Requires: " + repo + "@M001 released"
			f.set("/issues/7", issue)
			f.set("/issues/7/comments?per_page=100", []m{markJSON(issue["body"].(string), "OWNER", "owner")})
			f.set("/milestones?state=all&per_page=100", []m{})
		},
		"a Requires: line of the Feature": func(f *fake, issue m) {
			issue["parent_issue_url"] = "https://api.github.com/repos/" + repo + "/issues/5"
			f.set("/issues/7", issue)
			f.set("/issues/7/parent", feature)
			f.set("/milestones?state=all&per_page=100", []m{})
		},
		"a skip label": func(f *fake, issue m) {
			issue["labels"] = []m{{"name": "ready"}, {"name": "needs-decision"}}
			f.set("/issues/7", issue)
		},
	} {
		t.Run(name, func(t *testing.T) {
			f := newFake(t)
			issue := f.blockedIssue7(body7)
			s, log := newSource(t, f)
			reconcile(t, s)
			equal(t, listedRefs(s), wantBlocked)

			change(f, issue)
			reconcile(t, s)

			equal(t, listedRefs(s))
			equal(t, log.keys())
		})
	}
}

func TestAnIssueLeavesTheList(t *testing.T) {
	for name, c := range map[string]struct {
		change func(f *fake)
		events []string
	}{
		"accepted": {func(f *fake) { f.set(blockedByURI, []m{}) }, []string{accepted(hash7)}},
		"closed": {func(f *fake) {
			f.set("/issues?state=open&labels=ready&per_page=100", []m{})
			f.set("/issues/7", issueJSON(7, "closed", body7, "ready"))
		}, nil},
		"without the label": {func(f *fake) {
			f.set("/issues?state=open&labels=ready&per_page=100", []m{})
			f.set("/issues/7", issueJSON(7, "open", body7))
		}, nil},
	} {
		t.Run(name, func(t *testing.T) {
			f := newFake(t)
			f.blockedIssue7(body7)
			s, log := newSource(t, f)
			reconcile(t, s)
			equal(t, listedRefs(s), wantBlocked)

			c.change(f)
			reconcile(t, s)

			equal(t, listedRefs(s))
			equal(t, log.keys(), c.events...)
		})
	}
}

func TestAWebhookTakesAClosedIssueOffTheList(t *testing.T) {
	f := newFake(t)
	f.blockedIssue7(body7)
	s, _ := newSource(t, f)
	reconcile(t, s)
	f.set("/issues/7", issueJSON(7, "closed", body7, "ready"))

	if err := s.ObserveItem(context.Background(), ViaWebhook, repo, 7); err != nil {
		t.Fatal(err)
	}
	equal(t, listedRefs(s))
}

func TestAFailedReadLeavesTheListAndTheRepositoryAsItWas(t *testing.T) {
	for name, path := range map[string]string{
		"the candidates": "/issues", "the issue": "/issues/7", "the blockers": "/issues/7/dependencies/blocked_by",
	} {
		t.Run(name, func(t *testing.T) {
			f := newFake(t)
			f.blockedIssue7(body7)
			s, _ := newSource(t, f)
			fail := func(w http.ResponseWriter, r *http.Request) bool {
				if r.URL.Path != "/repos/"+repo+path {
					return false
				}
				w.WriteHeader(http.StatusBadGateway)
				return true
			}

			// A first read that fails leaves the repository unknown.
			f.override = fail
			if err := s.Reconcile(context.Background()); err == nil {
				t.Fatal("no error")
			}
			if _, unread := s.Blocked(); !slices.Equal(unread, []string{repo}) {
				t.Errorf("unread %v", unread)
			}

			f.override = nil
			reconcile(t, s)
			f.override = fail
			if err := s.Reconcile(context.Background()); err == nil {
				t.Fatal("no error")
			}
			equal(t, listedRefs(s), wantBlocked)
			if _, unread := s.Blocked(); len(unread) != 0 {
				t.Errorf("unread %v", unread)
			}
		})
	}
}

func TestAnEntryWrittenDuringAReadIsNotDropped(t *testing.T) {
	f := newFake(t)
	f.blockedIssue7(body7)
	s, _ := newSource(t, f)
	mark := s.blockedMark()
	if err := s.ObserveItem(context.Background(), ViaWebhook, repo, 7); err != nil {
		t.Fatal(err)
	}

	s.dropBlocked(repo, map[int]bool{}, mark, true)

	equal(t, listedRefs(s), wantBlocked)
}

func TestBothReadersListTheSameBlockedIssues(t *testing.T) {
	f := newFake(t)
	f.blockedIssue7(body7)
	rest, _ := newSource(t, f)
	p := newFakePinax(t)
	p.list(listed(7, []string{"Ready"}, "closed", "open"), listed(8, []string{"bug"}))
	copied, log, _ := pinaxSource(t, f, Pinax{})

	reconcile(t, rest)
	reconcile(t, copied)

	want, _ := rest.Blocked()
	got, unread := copied.Blocked()
	if len(want) != 1 || len(unread) != 0 || !slices.EqualFunc(got, want, func(a, b store.BlockedIssue) bool {
		return a.Ref == b.Ref && a.Title == b.Title && slices.Equal(a.Blockers, b.Blockers)
	}) {
		t.Errorf("pinax %+v (unread %v), rest %+v", got, unread, want)
	}
	equal(t, log.keys())
}
