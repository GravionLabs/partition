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
	f.set(bugsPath, []m{})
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

// requiresFeature makes issue 7 require the completed Feature 9, whose PBI is
// in no release yet.
func (f *fake) requiresFeature(issue m) {
	issue["body"] = "Requires: " + repo + "#9"
	f.set("/issues/7", issue)
	f.set("/issues/7/comments?per_page=100", []m{markJSON(issue["body"].(string), "OWNER", "owner")})
	f.set("/issues/9", m{"number": 9, "title": "[Feature] y", "state": "closed", "state_reason": "completed"})
	f.set("/issues/9/sub_issues?per_page=100", []m{{
		"number": 10, "title": "[PBI] z", "state": "closed", "closed_at": "2026-12-01T00:00:00Z",
		"repository_url": "https://api.github.com/repos/" + repo, "milestone": m{"title": "M2 (1.2.0)"},
	}})
	f.set("/tags?per_page=100", []m{})
	f.graphql = `{"data":{"repository":{"issue":null},"search":{"nodes":[]}}}`
}

// requires makes issue 7 carry one Requires: line, with a mark that holds.
func (f *fake) requires(issue m, of string) {
	issue["body"] = "Requires: " + of
	f.set("/issues/7", issue)
	f.set("/issues/7/comments?per_page=100", []m{markJSON(issue["body"].(string), "OWNER", "owner")})
}

// featureRequires gives issue 7 the Feature 5 with one Requires: line.
func (f *fake) featureRequires(issue m, of string) {
	issue["parent_issue_url"] = "https://api.github.com/repos/" + repo + "/issues/5"
	f.set("/issues/7", issue)
	feature := issueJSON(5, "open", "Requires: "+of)
	feature["title"] = "[Feature] x"
	f.set("/issues/7/parent", feature)
}

// releaseByTag tags the version of the milestone of the PBI of Feature 9.
func (f *fake) releaseByTag() {
	f.set("/tags?per_page=100", []m{{"name": "v1.2.0"}})
	f.set("/git/ref/tags/v1.2.0", m{"ref": "refs/tags/v1.2.0"})
}

// releaseByCommit puts the merge commit of the PBI of Feature 9 in a release.
func (f *fake) releaseByCommit() {
	f.graphql = `{"data":{"repository":{"issue":null},"search":{"nodes":[{"title":"feat (#10)","mergeCommit":{"oid":"abc"}}]}}}`
	f.set("/tags?per_page=100", []m{{"name": "v1.1.0"}})
	f.set("/compare/v1.1.0...abc?per_page=1", m{"status": "behind"})
}

func TestAnUnchangedBlockedIssueCostsNoQuota(t *testing.T) {
	for name, c := range map[string]struct {
		setup  func(f *fake, issue m)
		listed bool
	}{
		"without a parent": {func(*fake, m) {}, true},
		"with a parent": {func(f *fake, issue m) {
			issue["parent_issue_url"] = "https://api.github.com/repos/" + repo + "/issues/5"
			f.set("/issues/7", issue)
			f.set("/issues/7/parent", issueJSON(5, "open", ""))
		}, true},
		"requires an issue that does not exist": {func(f *fake, issue m) {
			f.requires(issue, repo+"#99")
		}, false},
		"the Feature requires an issue that does not exist": {func(f *fake, issue m) {
			f.featureRequires(issue, repo+"#99")
		}, false},
		"requires a milestone of a repository that does not exist": {func(f *fake, issue m) {
			f.requires(issue, "acme/gone@M001 released")
		}, false},
		"requires an unreleased Feature": {(*fake).requiresFeature, false},
		"requires a Feature released by its tag": {func(f *fake, issue m) {
			f.requiresFeature(issue)
			f.releaseByTag()
		}, true},
		"requires a Feature released by its commit": {func(f *fake, issue m) {
			f.requiresFeature(issue)
			f.releaseByCommit()
		}, true},
	} {
		t.Run(name, func(t *testing.T) {
			f := newFake(t)
			c.setup(f, f.blockedIssue7(body7))
			s, _ := newSource(t, f)
			want := []string{}
			if c.listed {
				want = []string{wantBlocked}
			}
			reconcile(t, s)
			equal(t, listedRefs(s), want...)
			s.client.TakeCounts()

			f.advance(1)
			reconcile(t, s)

			equal(t, listedRefs(s), want...)
			seen := 0
			for _, n := range s.client.TakeCounts() {
				if !slices.ContainsFunc([]string{"/issues", "/collaborators", "/graphql", "/tags", "/compare"},
					func(part string) bool { return strings.Contains(n.Route, part) }) {
					continue
				}
				seen++
				if n.Calls != n.NotModified {
					t.Errorf("%s: %d calls, %d not modified", n.Route, n.Calls, n.NotModified)
				}
			}
			if seen == 0 {
				t.Error("nothing was read")
			}
		})
	}
}

func TestAReleaseOfARequiredFeatureListsTheBlockedIssue(t *testing.T) {
	for name, release := range map[string]func(*fake){
		"by its tag": (*fake).releaseByTag, "by its commit": (*fake).releaseByCommit,
	} {
		t.Run(name, func(t *testing.T) {
			f := newFake(t)
			f.requiresFeature(f.blockedIssue7(body7))
			s, _ := newSource(t, f)
			reconcile(t, s)
			equal(t, listedRefs(s))

			release(f)
			reconcile(t, s)

			equal(t, listedRefs(s), wantBlocked)
		})
	}
}

func TestAMissingRequirementIsAskedAgain(t *testing.T) {
	found := func(f *fake) {
		f.set("/issues/99", m{"number": 99, "title": "[Feature] y", "state": "closed", "state_reason": "completed"})
		f.set("/issues/99/sub_issues?per_page=100", []m{{
			"number": 10, "title": "[PBI] z", "state": "closed", "milestone": m{"title": "M2 (1.2.0)"},
		}})
		f.releaseByTag()
	}
	for name, c := range map[string]struct {
		setup  func(f *fake, issue m)
		change func(f *fake, issue m)
	}{
		"when the body of the issue changes": {
			func(f *fake, issue m) { f.requires(issue, repo+"#99") },
			func(f *fake, issue m) { f.requires(issue, repo+"#99\n\nmore") },
		},
		"when the body of the Feature changes": {
			func(f *fake, issue m) { f.featureRequires(issue, repo+"#99") },
			func(f *fake, issue m) { f.featureRequires(issue, repo+"#99\n\nmore") },
		},
	} {
		t.Run(name, func(t *testing.T) {
			f := newFake(t)
			issue := f.blockedIssue7(body7)
			c.setup(f, issue)
			s, _ := newSource(t, f)
			reconcile(t, s)

			found(f)
			reconcile(t, s)
			equal(t, listedRefs(s))

			// A restart forgets it.
			restarted, _ := newSource(t, f)
			reconcile(t, restarted)
			equal(t, listedRefs(restarted), wantBlocked)

			c.change(f, issue)
			reconcile(t, s)
			equal(t, listedRefs(s), wantBlocked)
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

// The dispatcher takes an issue that left the list, and is not accepted, for
// one that waits no longer only for blockers.
func TestAnAcceptedIssueLeavesTheListOnlyAfterItsAcceptance(t *testing.T) {
	f := newFake(t)
	f.blockedIssue7(body7)
	s, log := newSource(t, f)
	reconcile(t, s)

	f.set(blockedByURI, []m{})
	log.fail = true
	if err := s.ObserveItem(context.Background(), ViaWebhook, repo, 7); err == nil {
		t.Fatal("the acceptance was appended")
	}
	equal(t, listedRefs(s), wantBlocked)

	log.fail = false
	if err := s.ObserveItem(context.Background(), ViaWebhook, repo, 7); err != nil {
		t.Fatal(err)
	}
	equal(t, listedRefs(s))
	equal(t, log.keys(), accepted(hash7))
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

	s.dropBlocked(context.Background(), repo, map[int]bool{}, mark, true)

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
