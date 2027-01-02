package github

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/GravionLabs/partition/internal/events"
)

// merges answers the merge calls of the fake with status and body and
// records each call with its token and body.
func merges(f *fake, status int, body string) *[]string {
	var got []string
	f.override = func(w http.ResponseWriter, r *http.Request) bool {
		if !strings.HasSuffix(r.URL.Path, "/merge") {
			return false
		}
		data, _ := io.ReadAll(r.Body)
		got = append(got, r.Method+" "+r.Header.Get("Authorization")+" "+r.URL.Path+" "+string(data))
		w.WriteHeader(status)
		fmt.Fprint(w, body)
		return true
	}
	return &got
}

func TestMergePassesTheHeadWithATokenThatMayOnlyMerge(t *testing.T) {
	f := newFake(t)
	got := merges(f, http.StatusOK, `{"sha":"`+sha2+`","merged":true,"message":"Pull Request successfully merged"}`)
	c := newAppClient(t, f)
	commit, err := pullsOf(c).Merge(context.Background(), repo, 12, sha1, "squash")
	if err != nil {
		t.Fatal(err)
	}
	if commit != sha2 {
		t.Errorf("merge commit %q", commit)
	}
	want := "PUT Bearer ghs_1 /repos/" + repo + `/pulls/12/merge {"sha":"` + sha1 + `","merge_method":"squash"}`
	if len(*got) != 1 || (*got)[0] != want {
		t.Errorf("calls %q, want %q", *got, want)
	}
	var token struct {
		Permissions map[string]string `json:"permissions"`
	}
	if err := json.Unmarshal([]byte(f.asked[0]), &token); err != nil {
		t.Fatal(err)
	}
	if len(token.Permissions) != 2 || token.Permissions["contents"] != "write" || token.Permissions["pull_requests"] != "write" {
		t.Errorf("the merge token asks for %v", token.Permissions)
	}
	// A read afterwards gets a read token of its own.
	f.set("/issues/7", issueJSON(7, "open", "x"))
	if _, err := c.issue(context.Background(), repo, 7); err != nil {
		t.Fatal(err)
	}
	if f.tokens != 2 || strings.Contains(f.asked[1], "write") {
		t.Errorf("tokens %d, the read token asks for %s", f.tokens, f.asked[1])
	}
}

func TestMergeSaysWhyGitHubRefusedIt(t *testing.T) {
	f := newFake(t)
	got := merges(f, http.StatusConflict, `{"message":"Head branch was modified. Review and try the merge again."}`)
	_, err := pullsOf(newAppClient(t, f)).Merge(context.Background(), repo, 12, sha1, "squash")
	if err == nil || !strings.Contains(err.Error(), "HTTP 409: Head branch was modified. Review and try the merge again.") {
		t.Errorf("Merge = %v", err)
	}
	if len(*got) != 1 {
		t.Errorf("calls %q", *got)
	}

	f = newFake(t)
	merges(f, http.StatusOK, `{"merged":false,"message":"not merged"}`)
	if _, err := pullsOf(newAppClient(t, f)).Merge(context.Background(), repo, 12, sha1, "squash"); err == nil {
		t.Error("an answer that did not merge is a merge")
	}
}

func TestMergeRefusesWhatGitHubMustNotBeAsked(t *testing.T) {
	f := newFake(t)
	got := merges(f, http.StatusOK, `{"merged":true}`)
	c := newAppClient(t, f)
	if _, err := pullsOf(c).Merge(context.Background(), repo, 12, "main", "squash"); err == nil {
		t.Error("a branch name was merged; only a commit pins the head")
	}
	if _, err := pullsOf(c).Merge(context.Background(), repo, 12, sha1, "octopus"); err == nil {
		t.Error("an unknown method was sent")
	}
	if len(*got) != 0 || len(f.calls) != 0 {
		t.Errorf("calls %q", f.calls)
	}
}

func TestMergeNeedsAnAppThatMayWriteContentsAndPullRequests(t *testing.T) {
	f := newFake(t)
	got := merges(f, http.StatusOK, `{"merged":true}`)
	inner := f.override
	f.override = func(w http.ResponseWriter, r *http.Request) bool {
		if strings.HasSuffix(r.URL.Path, "/installation") {
			w.Write([]byte(`{"id":5,"permissions":{"issues":"write","contents":"write","pull_requests":"read"}}`))
			return true
		}
		return inner(w, r)
	}
	_, err := pullsOf(newAppClient(t, f)).Merge(context.Background(), repo, 12, sha1, "squash")
	if err == nil || !strings.Contains(err.Error(), "may not write the pull requests") {
		t.Errorf("Merge = %v", err)
	}
	if len(*got) != 0 {
		t.Errorf("a merge was sent: %q", *got)
	}
}

func TestPullFactsJudgeEveryCheckOfTheHeadAndTheBase(t *testing.T) {
	answer := func(base, contexts string) string {
		baseRef := `null`
		if base != "" {
			// GitHub lists every state, those no check has with 0.
			baseRef = `{"target":{"statusCheckRollup":{"contexts":{"checkRunCountsByState":[{"state":"TIMED_OUT","count":0},{"state":"QUEUED","count":0}` +
				counts(base) + `],"statusContextCountsByState":null}}}}`
		}
		return `{"data":{"repository":{"pullRequest":{"state":"OPEN","headRefOid":"` + sha1 + `","mergeable":"CONFLICTING","baseRefName":"main","baseRef":` + baseRef + `,
			"commits":{"nodes":[{"commit":{"oid":"` + sha1 + `","statusCheckRollup":{"state":"PENDING","contexts":{"pageInfo":{"hasNextPage":false},
			"nodes":[` + contexts + `]}}}}]}}}}}`
	}
	const (
		green     = `{"__typename":"CheckRun","name":"test","status":"COMPLETED","conclusion":"SUCCESS"}`
		skipped   = `{"__typename":"CheckRun","name":"docs","status":"COMPLETED","conclusion":"SKIPPED"}`
		running   = `{"__typename":"CheckRun","name":"e2e","status":"IN_PROGRESS","conclusion":null}`
		red       = `{"__typename":"CheckRun","name":"lint","status":"COMPLETED","conclusion":"FAILURE"}`
		cancelled = `{"__typename":"CheckRun","name":"test","status":"COMPLETED","conclusion":"CANCELLED"}`
		pending   = `{"__typename":"StatusContext","context":"ci","state":"PENDING"}`
		errored   = `{"__typename":"StatusContext","context":"ci","state":"ERROR"}`
	)
	cases := []struct {
		name, base, contexts, checks, baseChecks string
		failed                                   []string
	}{
		{"every check passed", "SUCCESS", green + "," + skipped, events.ConclusionSuccess, events.ConclusionSuccess, nil},
		{"one still runs", "SUCCESS", green + "," + running, "", events.ConclusionSuccess, nil},
		{"a status still pending", "", green + "," + pending, "", "", nil},
		{"a cancelled check is not green", "SUCCESS", green + "," + cancelled, events.ConclusionFailure, events.ConclusionSuccess, nil},
		{"one failed while one runs", "FAILURE", running + "," + red, events.ConclusionFailure, events.ConclusionFailure, []string{"lint"}},
		{"a status errored", "ERROR", green + "," + errored, events.ConclusionFailure, events.ConclusionFailure, []string{"ci"}},
		{"no check at all", "PENDING", "", "", "", nil},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			f := newFake(t)
			f.graphql = answer(c.base, c.contexts)
			got, err := pullsOf(newAppClient(t, f)).PullFacts(context.Background(), repo, 12)
			if err != nil {
				t.Fatal(err)
			}
			want := events.PullState{State: "OPEN", Head: sha1, Mergeable: "CONFLICTING", Checks: c.checks, BaseChecks: c.baseChecks, BaseRef: "main", FailedChecks: c.failed}
			if !reflect.DeepEqual(got, want) {
				t.Errorf("PullFacts = %+v, want %+v", got, want)
			}
			if n := f.count("POST /graphql"); n != 1 {
				t.Errorf("%d queries, want one read", n)
			}
		})
	}
}

// The names of the failed checks of the head and of the base come from the one
// read. A cancelled or running check did not fail, a name counts once, and of a
// base with more checks than one query returns no name is taken.
func TestPullFactsNameTheFailedChecksOfTheHeadAndTheBase(t *testing.T) {
	run := func(name, conclusion string) string {
		return `{"__typename":"CheckRun","name":"` + name + `","status":"COMPLETED","conclusion":"` + conclusion + `"}`
	}
	status := func(name, state string) string {
		return `{"__typename":"StatusContext","context":"` + name + `","state":"` + state + `"}`
	}
	head := strings.Join([]string{run("title", "FAILURE"), run("title", "TIMED_OUT"), run("old", "CANCELLED"), status("ci", "FAILURE")}, ",")
	base := strings.Join([]string{run("pages / Build the site", "FAILURE"), run("test", "SUCCESS"), run("old", "CANCELLED"),
		status("deploy", "ERROR"), status("later", "PENDING")}, ",")
	for _, more := range []bool{false, true} {
		f := newFake(t)
		var query string
		f.override = func(_ http.ResponseWriter, r *http.Request) bool {
			if r.URL.Path == "/graphql" {
				body, _ := io.ReadAll(r.Body)
				query = string(body)
			}
			return false
		}
		f.graphql = `{"data":{"repository":{"pullRequest":{"state":"OPEN","headRefOid":"` + sha1 + `","mergeable":"MERGEABLE","baseRefName":"main",
			"baseRef":{"target":{"statusCheckRollup":{"contexts":{"checkRunCountsByState":[{"state":"FAILURE","count":1}],
			"pageInfo":{"hasNextPage":` + strconv.FormatBool(more) + `},"nodes":[` + base + `]}}}},
			"commits":{"nodes":[{"commit":{"oid":"` + sha1 + `","statusCheckRollup":{"state":"FAILURE","contexts":{"pageInfo":{"hasNextPage":false},
			"nodes":[` + head + `]}}}}]}}}}}`
		got, err := pullsOf(newAppClient(t, f)).PullFacts(context.Background(), repo, 12)
		if err != nil {
			t.Fatal(err)
		}
		if want := []string{"title", "ci"}; !slices.Equal(got.FailedChecks, want) {
			t.Errorf("head %q, want %q", got.FailedChecks, want)
		}
		want := []string{"pages / Build the site", "deploy"}
		if more {
			want = nil
		}
		if !slices.Equal(got.BaseFailedChecks, want) || got.BaseChecks != events.ConclusionFailure {
			t.Errorf("more %v: base %q %q, want %q", more, got.BaseChecks, got.BaseFailedChecks, want)
		}
		if n := f.count("POST /graphql"); n != 1 {
			t.Errorf("%d queries, want one read", n)
		}
		if !strings.Contains(query, "baseRef{target{... on Commit{statusCheckRollup{contexts(first:100)") {
			t.Errorf("the query does not ask for the checks of the base: %s", query)
		}
	}
}

// The read before a merge says in its one query whether the pull request is a
// draft.
func TestTheReadSaysWhetherThePullRequestIsADraft(t *testing.T) {
	for _, draft := range []bool{true, false} {
		f := newFake(t)
		var query string
		f.override = func(_ http.ResponseWriter, r *http.Request) bool {
			if r.URL.Path == "/graphql" {
				body, err := io.ReadAll(r.Body)
				if err != nil {
					t.Error(err)
				}
				query = string(body)
			}
			return false
		}
		f.graphql = `{"data":{"repository":{"pullRequest":{"state":"OPEN","headRefOid":"` + sha1 + `","isDraft":` + strconv.FormatBool(draft) + `,
			"mergeable":"MERGEABLE","baseRefName":"main","commits":{"nodes":[{"commit":{"oid":"` + sha1 + `","statusCheckRollup":null}}]}}}}}`
		got, err := pullsOf(newAppClient(t, f)).PullFacts(context.Background(), repo, 12)
		if err != nil {
			t.Fatal(err)
		}
		if got.Draft != draft || !strings.Contains(query, "isDraft") || f.count("POST /graphql") != 1 {
			t.Errorf("draft %v, want %v; %d queries: %s", got.Draft, draft, f.count("POST /graphql"), query)
		}
	}
}

// counts gives each of the states, separated by spaces, to one check run more.
func counts(states string) string {
	out := ""
	for state := range strings.FieldsSeq(states) {
		out += `,{"state":"` + state + `","count":1}`
	}
	return out
}

func TestOnlyAFailedCheckMakesTheBaseRed(t *testing.T) {
	for states, want := range map[string]string{
		"":                          "",
		"CANCELLED":                 "",
		"CANCELLED CANCELLED":       "",
		"SKIPPED":                   "",
		"CANCELLED SKIPPED":         "",
		"SUCCESS CANCELLED":         "",
		"SUCCESS STALE":             "",
		"SUCCESS IN_PROGRESS":       "",
		"SUCCESS QUEUED":            "",
		"SUCCESS WAITING":           "",
		"SUCCESS SOMETHING_NEW":     "",
		"SUCCESS SKIPPED":           events.ConclusionSuccess,
		"NEUTRAL":                   events.ConclusionSuccess,
		"FAILURE":                   events.ConclusionFailure,
		"FAILURE CANCELLED":         events.ConclusionFailure,
		"SUCCESS FAILURE":           events.ConclusionFailure,
		"IN_PROGRESS FAILURE":       events.ConclusionFailure,
		"SUCCESS TIMED_OUT":         events.ConclusionFailure,
		"CANCELLED STARTUP_FAILURE": events.ConclusionFailure,
		"SUCCESS ACTION_REQUIRED":   events.ConclusionFailure,
	} {
		for _, kind := range []string{"checkRunCountsByState", "statusContextCountsByState"} {
			f := newFake(t)
			f.graphql = `{"data":{"repository":{"pullRequest":{"state":"OPEN","headRefOid":"` + sha1 + `","mergeable":"MERGEABLE",
				"baseRef":{"target":{"statusCheckRollup":{"contexts":{"` + kind + `":[{"state":"FAILURE","count":0}` + counts(states) + `]}}}},
				"commits":{"nodes":[{"commit":{"oid":"` + sha1 + `","statusCheckRollup":null}}]}}}}}`
			got, err := pullsOf(newAppClient(t, f)).PullFacts(context.Background(), repo, 12)
			if err != nil {
				t.Fatal(err)
			}
			if got.BaseChecks != want {
				t.Errorf("%s of %q: base %q, want %q", kind, states, got.BaseChecks, want)
			}
			if n := f.count("POST /graphql"); n != 1 {
				t.Errorf("%d queries, want one", n)
			}
		}
	}
}
