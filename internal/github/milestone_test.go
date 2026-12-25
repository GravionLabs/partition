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
	got, err := c.Milestones(context.Background(), repo)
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
		got, err := newAppClient(t, f).Milestones(context.Background(), repo)
		if err != nil || len(got) != 1 || got[0].Error == "" || got[0].Done() {
			t.Errorf("%s: %+v, %v", name, got, err)
		}
	}
	f := newFake(t)
	f.graphql = `{"errors":[{"type":"FORBIDDEN","message":"no"}]}`
	if _, err := newAppClient(t, f).Milestones(context.Background(), repo); err == nil {
		t.Error("a failed list is no error")
	}
	f.graphql = `{"data":{"repository":{"milestone":null}}}`
	if _, err := newAppClient(t, f).Milestone(context.Background(), repo, 3); !errors.Is(err, ErrNotFound) {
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
	got, err := newAppClient(t, f).Lacking(context.Background(), repo, "", []string{sha1, sha2, sha3})
	if err != nil || !reflect.DeepEqual(got, []string{sha2, sha3}) {
		t.Errorf("%v, %v", got, err)
	}
}
