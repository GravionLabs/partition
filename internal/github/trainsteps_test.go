package github

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/GravionLabs/partition/internal/events"
)

// stepClient is a client whose merge trains made these commits before their last.
func stepClient(t *testing.T, f *fake, commits ...string) *Client {
	t.Helper()
	c := newAppClient(t, f)
	c.UseTrainSteps(func(_ context.Context, of string) (map[string]bool, error) {
		steps := map[string]bool{}
		for _, commit := range commits {
			steps[commit] = of == repo
		}
		return steps, nil
	})
	return c
}

// CI spares a commit inside a merge train its gate, and its other checks are green. The reader, the merge and a
// release judge it alike: not green, and red only by a check that failed.
func TestACommitInsideATrainIsNotGreen(t *testing.T) {
	for _, c := range []struct{ step, state, want string }{
		{sha1, "success", ""},
		{sha1, "failure", events.ConclusionFailure},
		{sha2, "success", events.ConclusionSuccess},
	} {
		f := newFake(t)
		f.base(sha1, checkRun("secrets", c.state))
		client := stepClient(t, f, c.step)
		read, err := client.readBase(context.Background(), repo, branch)
		if err != nil {
			t.Fatal(err)
		}
		if got := baseConclusion(read.states); got != c.want {
			t.Errorf("%+v: the reader says %q", c, got)
		}
		f.graphql = `{"data":{"repository":{"pullRequest":{"state":"OPEN","headRefOid":"` + sha3 + `","mergeable":"MERGEABLE",
			"baseRef":{"target":{"oid":"` + sha1 + `","statusCheckRollup":{"contexts":{"checkRunCountsByState":[{"state":"` +
			strings.ToUpper(c.state) + `","count":1}]}}}},"commits":{"nodes":[{"commit":{"oid":"` + sha3 + `","statusCheckRollup":null}}]}}}}}`
		merge, err := client.PullFacts(context.Background(), repo, 12)
		if err != nil {
			t.Fatal(err)
		}
		if merge.BaseChecks != c.want {
			t.Errorf("%+v: the merge says %q", c, merge.BaseChecks)
		}
		f.ahead(sha1, []m{f.commitNode(sha1, "", strings.ToUpper(c.state), time.Hour, 0)})
		commits, err := client.ReleaseCommits(context.Background(), repo, branch, "")
		if err != nil || len(commits) != 1 || commits[0].Checks != c.want {
			t.Errorf("%+v: a release reads %+v, %v", c, commits, err)
		}
	}
	if !strings.Contains(pullStateQuery, suitesQuery+" oid}}} commits(") {
		t.Error("the query of the merge does not read the commit of the base")
	}
}

func TestACommitInsideATrainIsNoLastGreenCommitAndEndsNoRedBase(t *testing.T) {
	f := newFake(t)
	log := &memory{}
	s := baseSource(t, f, log)
	s.client = stepClient(t, f, sha2, sha4)
	f.base(sha3, checkRun("verify", "failure"))
	f.history(f.commitNode(sha3, sha2, "FAILURE", time.Hour, 12), f.commitNode(sha2, sha1, "SUCCESS", 2*time.Hour, 11),
		f.commitNode(sha1, "", "SUCCESS", 3*time.Hour, 10))
	reconcile(t, s)
	if got := redPayload(t, log, 0); got.LastGreen != sha1 || len(got.Merges) != 2 {
		t.Errorf("the last green commit is %s, with %+v after it", got.LastGreen, got.Merges)
	}
	f.base(sha4, checkRun("secrets", "success"))
	reconcile(t, s)
	equal(t, log.keys(), redKey(sha3))
}

func TestABaseIsNotJudgedWithoutTheRecordOfTheTrains(t *testing.T) {
	f := newFake(t)
	f.base(sha1, checkRun("verify", "success"))
	c := newAppClient(t, f)
	broken := errors.New("no store")
	c.UseTrainSteps(func(context.Context, string) (map[string]bool, error) { return nil, broken })
	if _, err := c.readBase(context.Background(), repo, branch); !errors.Is(err, broken) {
		t.Errorf("read: %v", err)
	}
}
