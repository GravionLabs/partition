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
	"time"

	"github.com/GravionLabs/partition/internal/flow"
)

// ahead answers the query of the commits of a release page by page.
func (f *fake) ahead(head string, pages ...[]m) {
	f.override = func(w http.ResponseWriter, r *http.Request) bool {
		if r.URL.Path != "/graphql" {
			return false
		}
		body, _ := io.ReadAll(r.Body)
		var asked struct {
			Variables struct {
				Ref   string `json:"ref"`
				After string `json:"after"`
			} `json:"variables"`
		}
		if err := json.Unmarshal(body, &asked); err != nil || asked.Variables.Ref != "refs/heads/"+branch {
			f.t.Errorf("asked %s", body)
		}
		page := len(asked.Variables.After)
		_ = json.NewEncoder(w).Encode(m{"data": m{"repository": m{
			"head": m{"target": m{"oid": head}},
			"defaultBranchRef": m{"compare": m{"commits": m{
				"pageInfo": m{"hasNextPage": page+1 < len(pages), "endCursor": strings.Repeat("x", page+1)},
				"nodes":    pages[page],
			}}},
		}}})
		return true
	}
}

func TestTheCommitsOfAReleaseFollowTheFirstParentsOverPages(t *testing.T) {
	f := newFake(t)
	// sha4 merges side into the base; sha1 is in the default branch.
	f.ahead(sha4,
		[]m{f.commitNode(sha2, sha1, "SUCCESS", time.Hour, 11), f.commitNode(side, sha1, "SUCCESS", time.Hour, 0)},
		[]m{f.commitNode(sha3, sha2, "PENDING", time.Hour, 0), f.commitNode(sha4, sha3, "FAILURE", time.Hour, 12)},
	)
	c := newAppClient(t, f)
	got, err := NewReleases(checksOf(c)).ReleaseCommits(context.Background(), repo, branch, "")
	want := []flow.ReleaseCommit{
		{Commit: sha4, Checks: "failure", Item: 2}, {Commit: sha3}, {Commit: sha2, Checks: "success", Item: 1},
	}
	if err != nil || !reflect.DeepEqual(got, want) {
		t.Errorf("got %+v, %v; want %+v", got, err, want)
	}
	got, err = NewReleases(checksOf(c)).ReleaseCommits(context.Background(), repo, branch, sha2)
	if err != nil || !reflect.DeepEqual(got, want[:2]) {
		t.Errorf("since %s: %+v, %v", sha2, got, err)
	}
}

func TestABaseWithNothingNewHasNoCommitsAndAMissingOneIsAnError(t *testing.T) {
	f := newFake(t)
	f.ahead(sha4, []m{})
	c := newAppClient(t, f)
	if got, err := NewReleases(checksOf(c)).ReleaseCommits(context.Background(), repo, branch, ""); err != nil || len(got) != 0 {
		t.Errorf("%+v, %v", got, err)
	}
	f.override = nil
	f.graphql = `{"data":{"repository":{"head":null,"defaultBranchRef":{"compare":null}}}}`
	if _, err := NewReleases(checksOf(c)).ReleaseCommits(context.Background(), repo, branch, ""); !errors.Is(err, ErrNotFound) {
		t.Errorf("error %v", err)
	}
}
