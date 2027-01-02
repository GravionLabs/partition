package github

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"reflect"
	"strings"
	"testing"

	"github.com/GravionLabs/partition/internal/flow"
)

// milestoneAnswers answers the queries of a milestone read by their text: the
// list, the issues of milestone 3 and the sub-issues of issue 1.
func (f *fake) milestoneAnswers(issues, below m) {
	f.override = func(w http.ResponseWriter, r *http.Request) bool {
		if r.URL.Path != "/graphql" {
			return false
		}
		body, _ := io.ReadAll(r.Body)
		var asked struct {
			Query string `json:"query"`
		}
		if err := json.Unmarshal(body, &asked); err != nil || strings.HasPrefix(asked.Query, "mutation") {
			f.t.Errorf("asked %s", body)
		}
		repository := m{"milestones": m{"pageInfo": m{}, "nodes": []m{{"number": 3, "title": "M3"}}}}
		switch {
		case strings.Contains(asked.Query, "milestone(number"):
			repository = m{"milestone": m{"title": "M3", "issues": issues}}
		case strings.Contains(asked.Query, "subIssues(first"):
			repository = m{"issue": m{"subIssues": below}}
		}
		_ = json.NewEncoder(w).Encode(m{"data": m{"repository": repository}})
		return true
	}
}

func issueNode(number int, title, state, reason string, below int) m {
	return m{"number": number, "title": title, "state": state, "stateReason": reason,
		"repository": m{"nameWithOwner": repo}, "labels": m{"nodes": []m{}}, "subIssuesSummary": m{"total": below},
		"closedByPullRequestsReferences": m{"pageInfo": m{}, "nodes": []m{}},
		"timelineItems":                  m{"pageInfo": m{}, "nodes": []m{}}}
}

func connection(total int, nodes ...m) m {
	return m{"totalCount": total, "pageInfo": m{}, "nodes": nodes}
}

func TestTheMilestonesAreReadWithTheIssuesBelowThem(t *testing.T) {
	pullOf := func(number int, state, body, sha string) m {
		return m{"number": number, "title": "x", "state": state, "merged": state == "MERGED", "body": body,
			"baseRefName": "release/next",
			"mergeCommit": m{"oid": sha}, "repository": m{"nameWithOwner": repo},
			"headRepository": m{"nameWithOwner": repo}}
	}
	done := issueNode(2, "[PBI] two", "CLOSED", "COMPLETED", 0)
	// Merged into another base: found by the reference, not as closing. One
	// that only mentions the issue is not its own.
	done["timelineItems"] = m{"pageInfo": m{}, "nodes": []m{
		{"source": pullOf(10, "MERGED", "Closes #2", sha1)}, {"source": pullOf(11, "OPEN", "see #2", sha2)}, {"source": m{}},
	}}
	open := issueNode(4, "[PBI] four", "CLOSED", "COMPLETED", 0)
	open["closedByPullRequestsReferences"] = m{"pageInfo": m{}, "nodes": []m{pullOf(12, "OPEN", "Closes #4", "")}}
	f := newFake(t)
	f.milestoneAnswers(
		connection(2, issueNode(1, "[Feature] one", "OPEN", "", 2), issueNode(5, "[PBI] five", "CLOSED", "NOT_PLANNED", 0)),
		connection(2, done, open))
	c := newAppClient(t, f)
	got, err := NewReleases(checksOf(c)).Milestones(context.Background(), repo, "release/next")
	want := []flow.Milestone{{Number: 3, Title: "M3", Issues: []flow.MilestoneIssue{
		{Repo: repo, Number: 1, Feature: true, Below: []flow.MilestoneIssue{
			{Repo: repo, Number: 2, Closed: true, Completed: true, Merges: []string{sha1}},
			{Repo: repo, Number: 4, Closed: true, Completed: true, OpenPull: 12},
		}},
		{Repo: repo, Number: 5, Closed: true},
	}}}
	if err != nil || !reflect.DeepEqual(got, want) {
		t.Errorf("got %+v, %v; want %+v", got, err, want)
	}
}

func TestAnIncompleteMilestoneCarriesWhy(t *testing.T) {
	more := issueNode(1, "[Feature] one", "CLOSED", "COMPLETED", 0)
	more["timelineItems"] = m{"pageInfo": m{"hasNextPage": true}, "nodes": []m{}}
	for name, answers := range map[string][2]m{
		"an issue the app cannot read": {connection(2, issueNode(1, "[Feature] one", "CLOSED", "", 0)), nil},
		"a null issue":                 {connection(1, nil), nil},
		"a sub-issue is missing":       {connection(1, issueNode(1, "[Feature] one", "OPEN", "", 1)), connection(1)},
		"more references":              {connection(1, more), nil},
	} {
		f := newFake(t)
		f.milestoneAnswers(answers[0], answers[1])
		got, err := NewReleases(checksOf(newAppClient(t, f))).Milestones(context.Background(), repo, "release/next")
		if err != nil || len(got) != 1 || got[0].Error == "" || got[0].Done() {
			t.Errorf("%s: %+v, %v", name, got, err)
		}
	}
	f := newFake(t)
	f.graphql = `{"errors":[{"type":"FORBIDDEN","message":"no"}]}`
	if _, err := NewReleases(checksOf(newAppClient(t, f))).Milestones(context.Background(), repo, "release/next"); err == nil {
		t.Error("a failed list is no error")
	}
	f.graphql = `{"data":{"repository":{"milestone":null}}}`
	if _, err := NewReleases(checksOf(newAppClient(t, f))).Milestone(context.Background(), repo, "release/next", 3); !errors.Is(err, ErrNotFound) {
		t.Errorf("a deleted milestone: %v", err)
	}
}

func TestWhatARefLacksIsCompared(t *testing.T) {
	f := newFake(t)
	f.override = func(w http.ResponseWriter, r *http.Request) bool {
		status := ""
		switch {
		case strings.HasSuffix(r.URL.Path, "/repos/"+repo):
			_ = json.NewEncoder(w).Encode(m{"default_branch": "main"})
			return true
		case strings.HasSuffix(r.URL.Path, "/compare/"+sha1+"...main"):
			status = "ahead"
		case strings.HasSuffix(r.URL.Path, "/compare/"+sha2+"...main"):
			status = "diverged"
		case strings.HasSuffix(r.URL.Path, "/compare/"+sha3+"...main"):
			status = "behind"
		default:
			return false
		}
		_ = json.NewEncoder(w).Encode(m{"status": status})
		return true
	}
	got, err := NewReleases(checksOf(newAppClient(t, f))).Lacking(context.Background(), repo, "", []string{sha1, sha2, sha3})
	if err != nil || !reflect.DeepEqual(got, []string{sha2, sha3}) {
		t.Errorf("%v, %v", got, err)
	}
}

// A merge counts when it was made into the base or reached it or the default
// branch, also from a fork; an open pull request of a fork does not.
func TestTheMergesOfAnIssueAreJudgedByTheBase(t *testing.T) {
	merged := func(number int, base, head, sha string) m {
		return m{"number": number, "title": "x", "state": "MERGED", "merged": true, "body": "Closes #2",
			"baseRefName": base, "mergeCommit": m{"oid": sha}, "repository": m{"nameWithOwner": repo},
			"headRepository": m{"nameWithOwner": head}}
	}
	for name, tc := range map[string]struct {
		pulls     []m
		holds     map[string]bool // by ref: whether it holds sha2
		merges    []string
		elsewhere int
	}{
		"a fork into the base": {pulls: []m{merged(10, "release/next", "someone/fork", sha1)}, merges: []string{sha1}},
		"into another branch":  {pulls: []m{merged(10, "some/other-branch", repo, sha2)}, elsewhere: 10},
		"that reached the base": {pulls: []m{merged(10, "some/other-branch", repo, sha2)},
			holds: map[string]bool{"release/next": true}, merges: []string{sha2}},
		"into the default branch": {pulls: []m{merged(10, "main", repo, sha2)},
			holds: map[string]bool{"main": true}, merges: []string{sha2}},
		"another one into the base": {pulls: []m{merged(10, "some/other-branch", repo, sha2), merged(11, "release/next", repo, sha1)},
			merges: []string{sha1}},
	} {
		node := issueNode(2, "[PBI] two", "CLOSED", "COMPLETED", 0)
		var sources []m
		for _, p := range tc.pulls {
			sources = append(sources, m{"source": p})
		}
		node["timelineItems"] = m{"pageInfo": m{}, "nodes": sources}
		f := newFake(t)
		f.milestoneAnswers(connection(1, node), nil)
		queries := f.override
		f.override = func(w http.ResponseWriter, r *http.Request) bool {
			switch {
			case strings.HasSuffix(r.URL.Path, "/repos/"+repo):
				_ = json.NewEncoder(w).Encode(m{"default_branch": "main"})
			case strings.Contains(r.URL.Path, "/compare/"+sha2+"..."):
				status := "diverged"
				if tc.holds[strings.TrimPrefix(r.URL.Path[strings.Index(r.URL.Path, "..."):], "...")] {
					status = "ahead"
				}
				_ = json.NewEncoder(w).Encode(m{"status": status})
			default:
				return queries(w, r)
			}
			return true
		}
		got, err := NewReleases(checksOf(newAppClient(t, f))).Milestone(context.Background(), repo, "release/next", 3)
		if err != nil || len(got.Issues) != 1 || !reflect.DeepEqual(got.Issues[0].Merges, tc.merges) ||
			got.Issues[0].Elsewhere != tc.elsewhere {
			t.Errorf("%s: %+v, %v", name, got, err)
		}
	}
	f := newFake(t)
	open := merged(10, "release/next", "someone/fork", sha1)
	open["state"], open["merged"] = "OPEN", false
	node := issueNode(2, "[PBI] two", "CLOSED", "COMPLETED", 0)
	node["timelineItems"] = m{"pageInfo": m{}, "nodes": []m{{"source": open}}}
	f.milestoneAnswers(connection(1, node), nil)
	got, err := NewReleases(checksOf(newAppClient(t, f))).Milestone(context.Background(), repo, "release/next", 3)
	if err != nil || len(got.Issues) != 1 || got.Issues[0].OpenPull != 0 {
		t.Errorf("an open one of a fork: %+v, %v", got, err)
	}
}

// The rolling release pull request from the base into the default branch closes
// every merged issue with the release: it brings out what is merged already and
// holds nothing. Every other open one holds its issue.
func TestAnOpenPullRequestFromTheBaseHoldsNoIssue(t *testing.T) {
	pullOf := func(number int, state, base, headRef, head, sha string) m {
		return m{"number": number, "title": "x", "state": state, "merged": state == "MERGED", "body": "Closes #2",
			"headRefName": headRef, "baseRefName": base, "mergeCommit": m{"oid": sha},
			"repository": m{"nameWithOwner": repo}, "headRepository": m{"nameWithOwner": head}}
	}
	own := pullOf(10, "MERGED", "release/next", "agent/2-delivery", repo, sha1)
	rolling := pullOf(20, "OPEN", "main", "release/next", repo, "")
	for name, tc := range map[string]struct {
		state string
		pulls []m
		want  flow.MilestoneIssue
		holds string
	}{
		"the rolling release pull request": {state: "CLOSED", pulls: []m{own, rolling},
			want: flow.MilestoneIssue{Merges: []string{sha1}}},
		"an open one of another branch": {state: "CLOSED",
			pulls: []m{own, rolling, pullOf(21, "OPEN", "release/next", "agent/2-more", repo, "")},
			want:  flow.MilestoneIssue{Merges: []string{sha1}, OpenPull: 21}, holds: flow.HoldsPull},
		"a fork with a branch named as the base": {state: "CLOSED",
			pulls: []m{own, pullOf(22, "OPEN", "main", "release/next", "someone/fork", "")},
			want:  flow.MilestoneIssue{Merges: []string{sha1}, OpenPull: 22}, holds: flow.HoldsPull},
		"the pull request of a release candidate": {state: "CLOSED",
			pulls: []m{own, pullOf(23, "OPEN", "main", "partition/release-7-1", repo, "")},
			want:  flow.MilestoneIssue{Merges: []string{sha1}, OpenPull: 23}, holds: flow.HoldsPull},
		"merged from the base into the default branch": {state: "CLOSED",
			pulls: []m{pullOf(24, "MERGED", "main", "release/next", repo, sha2)},
			want:  flow.MilestoneIssue{Merges: []string{sha2}}},
		"an open issue without a merge": {state: "OPEN", pulls: []m{rolling}, holds: flow.HoldsOpen},
	} {
		node := issueNode(2, "[Feature] two", tc.state, "COMPLETED", 0)
		var sources []m
		for _, p := range tc.pulls {
			sources = append(sources, m{"source": p})
		}
		node["closedByPullRequestsReferences"] = m{"pageInfo": m{}, "nodes": tc.pulls}
		node["timelineItems"] = m{"pageInfo": m{}, "nodes": sources}
		f := newFake(t)
		f.milestoneAnswers(connection(1, node), nil)
		queries := f.override
		f.override = func(w http.ResponseWriter, r *http.Request) bool {
			switch {
			case strings.HasSuffix(r.URL.Path, "/repos/"+repo):
				_ = json.NewEncoder(w).Encode(m{"default_branch": "main"})
			case strings.HasSuffix(r.URL.Path, "/compare/"+sha2+"...main"):
				_ = json.NewEncoder(w).Encode(m{"status": "ahead"})
			case strings.Contains(r.URL.Path, "/compare/"):
				_ = json.NewEncoder(w).Encode(m{"status": "diverged"})
			default:
				return queries(w, r)
			}
			return true
		}
		want := tc.want
		want.Repo, want.Number, want.Feature = repo, 2, true
		want.Closed = tc.state == "CLOSED"
		want.Completed = want.Closed
		var holding []flow.Holding
		if tc.holds != "" {
			holding = []flow.Holding{{Repo: repo, Number: 2, Why: tc.holds, Pull: want.OpenPull}}
		}
		got, err := NewReleases(checksOf(newAppClient(t, f))).Milestone(context.Background(), repo, "release/next", 3)
		if err != nil || !reflect.DeepEqual(got.Issues, []flow.MilestoneIssue{want}) {
			t.Errorf("%s: %+v, %v; want %+v", name, got, err, want)
		}
		if h := got.Holding(); len(h) != len(holding) || len(h) > 0 && !reflect.DeepEqual(h, holding) || got.Done() != (tc.holds == "") {
			t.Errorf("%s: held by %+v, done %t; want %+v", name, h, got.Done(), holding)
		}
		all, err := NewReleases(checksOf(newAppClient(t, f))).Milestones(context.Background(), repo, "release/next")
		if err != nil || len(all) != 1 || !reflect.DeepEqual(all[0], got) {
			t.Errorf("%s: the milestones %+v, %v; want %+v", name, all, err, got)
		}
	}
}
