package github

import (
	"context"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/GravionLabs/partition/internal/store"
)

// heldRefs writes each held issue as "<ref> <code>".
func heldRefs(s *Source) []string {
	issues, _ := s.HeldOf([]string{repo})
	out := []string{}
	for _, i := range issues {
		out = append(out, i.Ref.String()+" "+i.Code)
	}
	return out
}

// intake7 sets up issue 7 as ready with the accept label, open and unblocked.
func (f *fake) intake7(labels ...string) {
	f.ready(body7, labels...)
	f.pulls()
	f.set(bugsPath, []m{})
}

func (f *fake) calledSince(n int, part string) bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	return slices.ContainsFunc(f.calls[n:], func(c string) bool { return strings.Contains(c, part) })
}

func (f *fake) callCount() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.calls)
}

var heldCases = map[string]struct {
	setup func(f *fake)
	code  string
	// unread are reads the check must not need: it ends at the first reason.
	unread []string
}{
	"a skip label": {func(f *fake) { f.intake7("interactive") }, store.IntakeSkipped,
		[]string{"/comments", "blocked_by"}},
	"no mark": {func(f *fake) {
		f.intake7()
		f.set("/issues/7/comments?per_page=100", []m{})
	}, store.IntakeNoMark, []string{"blocked_by"}},
	"a mark for another text": {func(f *fake) {
		f.intake7()
		f.set("/issues/7/comments?per_page=100", []m{markJSON("an older text", "OWNER", "owner")})
	}, store.IntakeMarkOutdated, []string{"blocked_by"}},
	"an open blocker": {func(f *fake) { f.blockedIssue7(body7) }, store.IntakeBlocked, nil},
	"an open blocker before a requirement": {func(f *fake) {
		f.requires(f.blockedIssue7(body7), repo+"#99")
	}, store.IntakeBlocked, nil},
	"an unmet requirement": {func(f *fake) {
		issue := issueJSON(7, "open", "", "ready")
		f.intake7()
		f.requires(issue, repo+"#99")
	}, store.IntakeRequires, nil},
}

func TestAnIssueThatIsNotAcceptedIsHeldWithTheFirstReason(t *testing.T) {
	for name, c := range heldCases {
		t.Run(name, func(t *testing.T) {
			f := newFake(t)
			c.setup(f)
			s, log := newSource(t, f)

			issues, unread := s.HeldOf([]string{repo})
			if len(issues) != 0 || !slices.Equal(unread, []string{repo}) {
				t.Fatalf("before the first read: %v, unread %v", issues, unread)
			}
			reconcile(t, s)

			equal(t, heldRefs(s), repo+"#7 "+c.code)
			issues, unread = s.HeldOf([]string{repo})
			if len(unread) != 0 {
				t.Errorf("unread %v", unread)
			}
			if len(issues) == 1 && (issues[0].Title != "[PBI] feat: x" || !issues[0].CreatedAt.Equal(time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)) ||
				!issues[0].ReadAt.Equal(f.Now())) {
				t.Errorf("entry %+v", issues[0])
			}
			for _, part := range c.unread {
				if f.calledSince(0, part) {
					t.Errorf("%s was read", part)
				}
			}
			equal(t, log.keys())
			// Asking for the list reads nothing.
			before := f.callCount()
			s.HeldOf([]string{repo})
			if f.callCount() != before {
				t.Error("the list sent a request")
			}
		})
	}
}

func TestAnIssueLeavesTheHeldList(t *testing.T) {
	// set replaces the issue in every answer.
	set := func(f *fake, state string, labels ...string) {
		issue := issueJSON(7, state, body7, labels...)
		f.set("/issues/7", issue)
		listed := []m{}
		if state == "open" && slices.Contains(labels, "ready") {
			listed = append(listed, issue)
		}
		f.set("/issues?state=open&labels=ready&per_page=100", listed)
	}
	for name, change := range map[string]func(f *fake){
		"accepted": func(f *fake) {
			f.set("/issues/7/comments?per_page=100", []m{markJSON(body7, "OWNER", "owner")})
		},
		"closed":                    func(f *fake) { set(f, "closed", "ready") },
		"without the accept label":  func(f *fake) { set(f, "open") },
		"collected by a refine run": func(f *fake) { set(f, "open", "ready", "partition:refinement") },
	} {
		for via, read := range map[string]func(s *Source) error{
			"by the reader": func(s *Source) error { return s.Reconcile(context.Background()) },
			"by a webhook":  func(s *Source) error { return s.ObserveItem(context.Background(), ViaWebhook, repo, 7) },
		} {
			t.Run(name+" "+via, func(t *testing.T) {
				f := newFake(t)
				f.intake7()
				f.set("/issues/7/comments?per_page=100", []m{})
				s, _ := newSource(t, f)
				reconcile(t, s)
				equal(t, heldRefs(s), repo+"#7 "+store.IntakeNoMark)

				change(f)
				if err := read(s); err != nil {
					t.Fatal(err)
				}

				equal(t, heldRefs(s))
			})
		}
	}
}

func TestAHeldIssueTheCandidatesNoLongerHoldIsDropped(t *testing.T) {
	f := newFake(t)
	f.intake7("interactive")
	s, _ := newSource(t, f)
	mark := s.blockedMark()
	reconcile(t, s)

	// Written after the mark: a webhook during a read of the candidates.
	s.dropBlocked(context.Background(), repo, map[int]bool{}, mark, true)
	equal(t, heldRefs(s), repo+"#7 "+store.IntakeSkipped)

	s.dropBlocked(context.Background(), repo, map[int]bool{}, s.blockedMark(), true)
	equal(t, heldRefs(s))
}

func TestARepositoryThatIsSwitchedOffHoldsNothing(t *testing.T) {
	f := newFake(t)
	f.intake7("interactive")
	s, _ := newSource(t, f)
	reconcile(t, s)
	equal(t, heldRefs(s), repo+"#7 "+store.IntakeSkipped)

	s.UseRepositories(func() Repositories { return switchedOff{fixed{s}} })
	reconcile(t, s)

	equal(t, heldRefs(s))
}

type switchedOff struct{ fixed }

func (switchedOff) Accepting(string) bool { return false }

func TestAFailedReadKeepsTheHeldEntry(t *testing.T) {
	for name, part := range map[string]string{
		"of the issue": "/issues/7", "of the comments": "/issues/7/comments",
		"of the blockers": "blocked_by", "of the parent": "/issues/7/parent",
	} {
		t.Run(name, func(t *testing.T) {
			f := newFake(t)
			f.intake7()
			f.requires(issueJSON(7, "open", "", "ready"), repo+"#99")
			s, _ := newSource(t, f)
			fail := func(w http.ResponseWriter, r *http.Request) bool {
				if !strings.Contains(r.URL.Path, part) {
					return false
				}
				w.WriteHeader(http.StatusInternalServerError)
				return true
			}
			f.override = fail
			if err := s.Reconcile(context.Background()); err == nil {
				t.Fatal("no error")
			}
			if _, unread := s.HeldOf([]string{repo}); !slices.Equal(unread, []string{repo}) {
				t.Errorf("unread %v", unread)
			}

			f.override = nil
			reconcile(t, s)
			f.override = fail
			if err := s.Reconcile(context.Background()); err == nil {
				t.Fatal("no error")
			}

			equal(t, heldRefs(s), repo+"#7 "+store.IntakeRequires)
		})
	}
}

func TestBothReadersHoldTheSameIssues(t *testing.T) {
	f := newFake(t)
	f.intake7("interactive")
	rest, _ := newSource(t, f)
	p := newFakePinax(t)
	p.list(listed(7, []string{"Ready", "interactive"}))
	copied, _, _ := pinaxSource(t, f, Pinax{})

	reconcile(t, rest)
	reconcile(t, copied)

	want := []string{repo + "#" + strconv.Itoa(7) + " " + store.IntakeSkipped}
	equal(t, heldRefs(rest), want...)
	equal(t, heldRefs(copied), want...)
}

// The reasons come from the reads the reader made before it kept them.
func TestKeepingTheReasonReadsNothingMore(t *testing.T) {
	const issue, comments, blockers = "GET /issues/7", "GET /issues/7/comments?per_page=100", "GET " + blockedByURI
	want := map[string][]string{
		"a skip label":            {issue},
		"no mark":                 {issue, comments},
		"a mark for another text": {issue, comments},
		"an open blocker":         {issue, comments, blockers},
		"an unmet requirement":    {issue, comments, blockers, "GET /issues/7/parent"},
	}
	for name, calls := range want {
		t.Run(name, func(t *testing.T) {
			f := newFake(t)
			heldCases[name].setup(f)
			s, _ := newSource(t, f)
			reconcile(t, s)

			var got []string
			for _, c := range f.calls {
				if _, path, ok := strings.Cut(c, "/issues/7"); ok {
					got = append(got, "GET /issues/7"+path)
				}
			}
			slices.Sort(got)
			slices.Sort(calls)
			// The parent is asked for only where GitHub names one.
			if name == "an open blocker" {
				got = slices.DeleteFunc(got, func(c string) bool { return strings.HasSuffix(c, "/parent") })
			}
			equal(t, got, calls...)
		})
	}
}
