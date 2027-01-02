package github

import (
	"fmt"
	"io"
	"net/http"
	"slices"
	"strings"
	"testing"

	"github.com/GravionLabs/partition/internal/events"
)

// Which step of CI tested a head of partition's own repository, and what its
// checks then say to the merge.
func TestTheStepOfAHeadIsReadFromItsChecks(t *testing.T) {
	const success, failure = events.ConclusionSuccess, events.ConclusionFailure
	const status = `{"__typename":"StatusContext","context":"verify","state":"SUCCESS"}`
	for name, c := range map[string]struct {
		checks   []string
		status   bool // a commit status verify is there as well
		gate     string
		all      string // the conclusion of every check
		required string
	}{
		"the light check passed":               {[]string{"title=SUCCESS", "light=SUCCESS"}, false, events.GateLight, success, success},
		"the light check failed":               {[]string{"light=FAILURE"}, false, "", failure, failure},
		"the light check runs":                 {[]string{"title=SUCCESS", "light"}, false, "", "", ""},
		"the whole gate passed":                {[]string{"verify=SUCCESS"}, false, events.GateFull, success, success},
		"the whole gate failed after light":    {[]string{"light=SUCCESS", "verify=FAILURE"}, false, events.GateFull, failure, failure},
		"the whole gate runs after light":      {[]string{"light=SUCCESS", "verify"}, false, events.GateLight, "", ""},
		"the parts of the gate run":            {[]string{"light=SUCCESS", "gate (cmd)"}, false, events.GateLight, "", success},
		"both passed":                          {[]string{"light=SUCCESS", "verify=SUCCESS"}, false, events.GateFull, success, success},
		"neither has reported":                 {[]string{"title=SUCCESS"}, false, "", "", ""},
		"a status of a train is no gate of CI": {[]string{"light=SUCCESS"}, true, events.GateLight, success, success},
		"a status alone is no step":            {[]string{"title=SUCCESS"}, true, "", "", ""},
	} {
		t.Run(name, func(t *testing.T) {
			f := newFake(t)
			requires(f, "verify")
			headChecks(f, sha1, c.checks...)
			if c.status {
				f.graphql = strings.Replace(f.graphql, `"nodes":[{"__typename"`, `"nodes":[`+status+`,{"__typename"`, 1)
			}
			// The rules are those of the own repository.
			f.bodies["/repos/"+events.OwnRepo+rulesPath] = f.bodies["/repos/"+repo+rulesPath]
			client := newAppClient(t, f)
			facts, err := pullsOf(client).PullFacts(t.Context(), events.OwnRepo, 9)
			if err != nil || facts.Gate != c.gate || facts.Checks != c.all {
				t.Errorf("the step %q with %q, %v; want %q with %q", facts.Gate, facts.Checks, err, c.gate, c.all)
			}
			if got, err := checksOf(client).RequiredChecks(t.Context(), events.OwnRepo, 9, sha1); err != nil || got != c.required {
				t.Errorf("the required checks say %q, %v; want %q", got, err, c.required)
			}
		})
	}
}

// Another repository may name a check light: it has no steps.
func TestAnotherRepositoryHasNoSteps(t *testing.T) {
	f := newFake(t)
	requires(f, "verify")
	headChecks(f, sha1, "light=SUCCESS")
	c := newAppClient(t, f)
	if facts, err := pullsOf(c).PullFacts(t.Context(), repo, 9); err != nil || facts.Gate != "" || facts.Checks != events.ConclusionSuccess {
		t.Errorf("%+v, %v", facts, err)
	}
	if got, err := checksOf(c).RequiredChecks(t.Context(), repo, 9, sha1); err != nil || got != "" {
		t.Errorf("light stands for verify: %q, %v", got, err)
	}
}

// A run that was skipped as a whole, as that of the whole gate for another
// label, does not take the place of the one that ran.
func TestASkippedRunReplacesNone(t *testing.T) {
	f := newFake(t)
	commitOf{runs: []runOf{{2, 7, "pull_request", "failure", "verify"}, {2, 8, "pull_request", "skipped", "another label"}}}.serve(f)
	facts, err := pullsOf(newAppClient(t, f)).PullFacts(t.Context(), repo, 9)
	if err != nil || facts.Checks != events.ConclusionFailure || !slices.Equal(facts.FailedChecks, []string{"verify"}) {
		t.Errorf("%+v, %v", facts, err)
	}
}

// installed answers the read of the installation with the permissions.
func installed(f *fake, permissions string) func(http.ResponseWriter, *http.Request) bool {
	return func(w http.ResponseWriter, r *http.Request) bool {
		if !strings.HasSuffix(r.URL.Path, "/installation") {
			return false
		}
		fmt.Fprintf(w, `{"id":5,"permissions":{%s}}`, permissions)
		return true
	}
}

func TestTheWritesOfTheTwoSteps(t *testing.T) {
	const run = "https://github.com/GravionLabs/partition/actions/runs/5"
	f := newFake(t)
	granted := installed(f, `"statuses":"write","pull_requests":"write"`)
	var calls []string
	status := http.StatusCreated
	f.override = func(w http.ResponseWriter, r *http.Request) bool {
		if granted(w, r) {
			return true
		}
		if r.Method != http.MethodPost || !strings.HasPrefix(r.URL.Path, "/repos/") {
			return false
		}
		body, _ := io.ReadAll(r.Body)
		calls = append(calls, r.URL.Path+" "+string(body))
		w.WriteHeader(status)
		fmt.Fprint(w, `{}`)
		return true
	}
	c := newAppClient(t, f)
	if err := checksOf(c).SetVerified(t.Context(), repo, sha1, run); err != nil {
		t.Fatal(err)
	}
	if err := checksOf(c).RequestFullGate(t.Context(), repo, 12); err != nil {
		t.Fatal(err)
	}
	want := []string{
		"/repos/" + repo + "/statuses/" + sha1 + ` {"context":"verify","description":"The merge train ran the whole gate","state":"success","target_url":"` + run + `"}`,
		"/repos/" + repo + `/issues/12/labels {"labels":["partition:full-gate"]}`,
	}
	if !slices.Equal(calls, want) {
		t.Errorf("calls\n%q, want\n%q", calls, want)
	}
	for i, right := range []string{`{"statuses":"write"}`, `{"pull_requests":"write"}`} {
		if !strings.Contains(f.asked[i], `"permissions":`+right) {
			t.Errorf("token %d asks for %s, want only %s", i, f.asked[i], right)
		}
	}
	// Nothing is sent without a commit or the run that tested it.
	if checksOf(c).SetVerified(t.Context(), repo, "main", run) == nil || checksOf(c).SetVerified(t.Context(), repo, sha1, "") == nil || len(calls) != 2 {
		t.Errorf("calls %q", calls)
	}
	status = http.StatusInternalServerError
	if checksOf(c).SetVerified(t.Context(), repo, sha1, run) == nil || checksOf(c).RequestFullGate(t.Context(), repo, 12) == nil {
		t.Error("a refused write is no error")
	}
}

func TestMaySetStatusSaysWhetherTheAppHasTheRight(t *testing.T) {
	for name, c := range map[string]struct {
		permissions string
		status      int // of the answer to the request for a token
		may, fails  bool
	}{
		"the right is there":       {`"statuses":"write"`, 0, true, false},
		"the app may only read":    {`"statuses":"read"`, 0, false, false},
		"the right is not granted": {`"issues":"write"`, 0, false, false},
		"GitHub does not work":     {`"statuses":"write"`, http.StatusInternalServerError, false, true},
	} {
		t.Run(name, func(t *testing.T) {
			f := newFake(t)
			granted := installed(f, c.permissions)
			f.override = func(w http.ResponseWriter, r *http.Request) bool {
				if granted(w, r) {
					return true
				}
				if c.status == 0 || !strings.HasSuffix(r.URL.Path, "/access_tokens") {
					return false
				}
				w.WriteHeader(c.status)
				return true
			}
			may, err := checksOf(newAppClient(t, f)).MaySetStatus(t.Context(), repo)
			if may != c.may || (err != nil) != c.fails {
				t.Errorf("MaySetStatus = %t, %v", may, err)
			}
		})
	}
}
