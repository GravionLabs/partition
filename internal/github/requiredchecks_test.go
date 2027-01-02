package github

import (
	"context"
	"fmt"
	"net/http"
	"strings"
	"testing"

	"github.com/GravionLabs/partition/internal/events"
	"github.com/GravionLabs/partition/internal/store"
)

const rulesPath = "/rules/branches/release/next?per_page=100"

// headChecks answers the read of a pull request with checks of its head, each
// as name=conclusion, or name alone while it runs.
func headChecks(f *fake, head string, checks ...string) {
	nodes := make([]string, len(checks))
	for i, c := range checks {
		name, conclusion, done := strings.Cut(c, "=")
		nodes[i] = fmt.Sprintf(`{"__typename":"CheckRun","name":%q,"status":"IN_PROGRESS","conclusion":null}`, name)
		if done {
			nodes[i] = fmt.Sprintf(`{"__typename":"CheckRun","name":%q,"status":"COMPLETED","conclusion":%q}`, name, conclusion)
		}
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	f.graphql = `{"data":{"repository":{"pullRequest":{"state":"OPEN","headRefOid":"` + head + `","mergeable":"MERGEABLE","baseRefName":"release/next","baseRef":null,
		"commits":{"nodes":[{"commit":{"oid":"` + head + `","statusCheckRollup":{"state":"PENDING","contexts":{"pageInfo":{"hasNextPage":false},
		"nodes":[` + strings.Join(nodes, ",") + `]}}}}]}}}}}`
}

// requires sets rulesets of the base that require the checks.
func requires(f *fake, names ...string) {
	rules := []m{{"type": "deletion"}}
	for _, name := range names {
		rules = append(rules, m{"type": "required_status_checks", "parameters": m{"required_status_checks": []m{{"context": name}}}})
	}
	f.set(rulesPath, rules)
}

func TestRequiredChecks(t *testing.T) {
	const success, failure = events.ConclusionSuccess, events.ConclusionFailure
	cases := map[string]struct {
		required []string
		checks   []string
		want     string
	}{
		"the others still run":              {[]string{"ci", "pr / title"}, []string{"ci=SUCCESS", "pr / title=SKIPPED", "ios"}, success},
		"one of the required runs":          {[]string{"ci", "pr / title"}, []string{"ci=SUCCESS", "pr / title", "ios=SUCCESS"}, ""},
		"a required one has not reported":   {[]string{"ci", "pr / title"}, []string{"ci=SUCCESS", "ios=SUCCESS"}, ""},
		"no check has reported":             {[]string{"ci"}, nil, ""},
		"one that is not required failed":   {[]string{"ci"}, []string{"ci=SUCCESS", "ios=FAILURE", "android"}, failure},
		"a required one failed":             {[]string{"ci"}, []string{"ci=TIMED_OUT", "ios"}, failure},
		"a required one runs a second time": {[]string{"ci"}, []string{"ci=SUCCESS", "ci"}, ""},
		"nothing is required, one runs":     {nil, []string{"ci=SUCCESS", "ios"}, ""},
		"nothing is required, all passed":   {nil, []string{"ci=SUCCESS", "ios=SUCCESS"}, success},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			f := newFake(t)
			requires(f, c.required...)
			headChecks(f, sha1, c.checks...)
			got, err := checksOf(newAppClient(t, f)).RequiredChecks(context.Background(), repo, 9, sha1)
			if err != nil || got != c.want {
				t.Errorf("RequiredChecks = %q, %v; want %q", got, err, c.want)
			}
		})
	}
}

func TestEveryCheckCountsWhenTheRulesCannotBeRead(t *testing.T) {
	for name, status := range map[string]int{"no access": http.StatusForbidden, "an error": http.StatusInternalServerError, "gone": http.StatusNotFound} {
		t.Run(name, func(t *testing.T) {
			f := newFake(t)
			f.override = func(w http.ResponseWriter, r *http.Request) bool {
				if !strings.Contains(r.URL.Path, "/rules/") {
					return false
				}
				w.WriteHeader(status)
				return true
			}
			c := newAppClient(t, f)
			for checks, want := range map[string]string{"ios": "", "ios=SUCCESS": events.ConclusionSuccess} {
				headChecks(f, sha1, "ci=SUCCESS", checks)
				if got, err := checksOf(c).RequiredChecks(context.Background(), repo, 9, sha1); err != nil || got != want {
					t.Errorf("%s: %q, %v; want %q", checks, got, err, want)
				}
			}
		})
	}
}

func TestRequiredChecksOfAnotherHeadSayNothing(t *testing.T) {
	f := newFake(t)
	requires(f, "ci")
	headChecks(f, sha2, "ci=SUCCESS")
	if got, err := checksOf(newAppClient(t, f)).RequiredChecks(context.Background(), repo, 9, sha1); err != nil || got != "" {
		t.Errorf("RequiredChecks = %q, %v", got, err)
	}
}

// requiredOnly are repositories whose merges wait only for the required checks.
type requiredOnly struct{ repoSet }

func (requiredOnly) RequiredChecksOnly(string) bool { return true }

// requiredSource is a source whose log has the head of pull request 9.
func requiredSource(t *testing.T, f *fake, item *store.ItemRef) (*Source, *memory) {
	t.Helper()
	s, log := newSource(t, f)
	s.UseRepositories(func() Repositories { return requiredOnly{fixed{s}} })
	if err := s.emit(context.Background(), ViaReader, events.PullOpened, events.HeadKey(repo, 9, sha1), item,
		events.Pull{Pull: 9, Head: sha1}); err != nil {
		t.Fatal(err)
	}
	return s, log
}

func TestTheRequiredChecksCompleteTheHeadOfAnItem(t *testing.T) {
	item := &store.ItemRef{Repo: repo, Number: 7}
	opened := "pull_request.opened " + events.HeadKey(repo, 9, sha1)
	success := "checks.completed " + repo + "#9/checks/" + sha1 + "/success"
	failure := "checks.completed " + repo + "#9/checks/" + sha1 + "/failure"
	suitesOf := func(f *fake, conclusions ...string) {
		var all []m
		for _, c := range conclusions {
			status := "completed"
			if c == "" {
				status = "in_progress"
			}
			all = append(all, m{"status": status, "conclusion": c, "latest_check_runs_count": 1})
		}
		f.set("/commits/"+sha1+"/check-suites?per_page=100", m{"check_suites": all})
	}
	t.Run("before the others end, and once", func(t *testing.T) {
		f := newFake(t)
		requires(f, "ci")
		suitesOf(f, "success", "")
		headChecks(f, sha1, "ci=SUCCESS", "ios")
		s, log := requiredSource(t, f, item)
		checksDone(t, s)
		equal(t, log.keys(), opened, success)
		if got := log.events[1].Item; got == nil || *got != *item {
			t.Errorf("item %v", got)
		}
		checksDone(t, s)
		if n := f.count("POST /graphql"); n != 1 {
			t.Errorf("%d queries, want none once the log has the success", n)
		}
		// A check that ends red later is still told.
		suitesOf(f, "success", "failure")
		checksDone(t, s)
		equal(t, log.keys(), opened, success, failure)
	})
	t.Run("not while a required one runs or is missing", func(t *testing.T) {
		f := newFake(t)
		requires(f, "ci", "title")
		suitesOf(f, "success", "")
		headChecks(f, sha1, "ci", "ios=SUCCESS")
		s, log := requiredSource(t, f, item)
		checksDone(t, s)
		// Every suite has ended, but title is still to come: a success told now
		// would not be told again.
		suitesOf(f, "success", "success")
		headChecks(f, sha1, "ci=SUCCESS", "ios=SUCCESS")
		checksDone(t, s)
		equal(t, log.keys(), opened)
		headChecks(f, sha1, "ci=SUCCESS", "ios=SUCCESS", "title=SUCCESS")
		checksDone(t, s)
		equal(t, log.keys(), opened, success)
	})
	t.Run("nothing is read while no suite has ended or one failed", func(t *testing.T) {
		f := newFake(t)
		s, log := requiredSource(t, f, item)
		suitesOf(f, "", "")
		checksDone(t, s)
		suitesOf(f, "failure", "")
		checksDone(t, s)
		equal(t, log.keys(), opened)
		if n := f.count("POST /graphql"); n != 0 {
			t.Errorf("%d queries", n)
		}
	})
	t.Run("a pull request of no item waits for every check", func(t *testing.T) {
		f := newFake(t)
		requires(f, "ci")
		suitesOf(f, "success", "")
		headChecks(f, sha1, "ci=SUCCESS", "ios")
		s, log := requiredSource(t, f, nil)
		checksDone(t, s)
		equal(t, log.keys(), opened)
		suitesOf(f, "success", "success")
		checksDone(t, s)
		equal(t, log.keys(), opened, success)
	})
	t.Run("a check that failed and runs again is not flaky yet", func(t *testing.T) {
		f := newFake(t)
		requires(f, "ci")
		s, log := requiredSource(t, f, item)
		suitesOf(f, "success", "failure")
		f.set(runsPath, m{"check_runs": []m{checkRun("ios", "failure")}})
		checksDone(t, s)
		suitesOf(f, "success", "")
		headChecks(f, sha1, "ci=SUCCESS", "ios")
		checksDone(t, s)
		equal(t, log.keys(), opened, failure, success)
		suitesOf(f, "success", "success")
		checksDone(t, s)
		equal(t, log.keys(), opened, failure, success, "check.flaky "+repo+"#0/check.flaky/"+sha1+"/ios")
	})
}
