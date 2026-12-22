package github

import (
	"context"
	"encoding/json"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/GravionLabs/partition/internal/events"
)

const (
	sha3   = "3333333333333333333333333333333333333333"
	sha4   = "4444444444444444444444444444444444444444"
	side   = "5555555555555555555555555555555555555555"
	branch = "release/next"
)

// baseSource is a source that watches the base of repo, with no item and no
// pull request.
func baseSource(t *testing.T, f *fake, log *memory) *Source {
	t.Helper()
	f.set("/issues?state=open&labels=ready&per_page=100", []m{})
	f.pulls()
	s, err := NewSource(newAppClient(t, f), log, []string{repo}, nil)
	if err != nil {
		t.Fatal(err)
	}
	s.UseBases(func(string) string { return branch })
	return s
}

// checkRun is a run of REST; a conclusion of a run that still runs is its
// status.
func checkRun(name, state string) m {
	run := m{"name": name, "status": "completed", "conclusion": state, "html_url": "https://github.com/run/" + name}
	if state == "queued" || state == "in_progress" {
		run["status"], run["conclusion"] = state, nil
	}
	return run
}

// base sets the head of the base with its check runs.
func (f *fake) base(head string, runs ...m) {
	if runs == nil {
		runs = []m{}
	}
	f.set("/git/ref/heads/"+branch, m{"object": m{"sha": head}})
	f.set("/commits/"+head+"/check-runs?filter=latest&per_page=100", m{"check_runs": runs})
	f.set("/commits/"+head+"/status?per_page=100", m{"statuses": []m{}})
}

// commitNode is a commit of the history: state is that of its one check, pr the
// pull request merged with it, 0 for none.
func (f *fake) commitNode(oid, parent, state string, age time.Duration, pr int) m {
	pulls := []m{}
	if pr != 0 {
		pulls = []m{
			// The release pull request that holds the commit too.
			{"number": 99, "merged": true, "body": "", "headRefName": branch, "baseRefName": "main",
				"headRepository": m{"nameWithOwner": repo}},
			{"number": pr, "merged": true, "body": "Closes #" + string(rune('0'+pr%10)), "headRefName": "feat/x",
				"baseRefName": branch, "headRepository": m{"nameWithOwner": repo}},
		}
	}
	parents := []m{}
	if parent != "" {
		parents = append(parents, m{"oid": parent})
	}
	return m{"oid": oid, "committedDate": f.Now().Add(-age).Format(time.RFC3339), "parents": m{"nodes": parents},
		"statusCheckRollup":      m{"contexts": m{"checkRunCountsByState": []m{{"state": state, "count": 1}}}},
		"associatedPullRequests": m{"nodes": pulls}}
}

func (f *fake) history(nodes ...m) {
	data, err := json.Marshal(m{"data": m{"repository": m{"object": m{"history": m{"nodes": nodes}}}}})
	if err != nil {
		f.t.Fatal(err)
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	f.graphql = string(data)
}

func redKey(head string) string   { return "base.red " + repo + "#0/base.red/" + head }
func greenKey(head string) string { return "base.green " + repo + "#0/base.green/" + head }

func redPayload(t *testing.T, log *memory, i int) events.RedBase {
	t.Helper()
	var p events.RedBase
	if err := json.Unmarshal(log.events[i].Payload, &p); err != nil {
		t.Fatal(err)
	}
	if log.events[i].Item != nil {
		t.Errorf("an event of the base belongs to %v", log.events[i].Item)
	}
	return p
}

func TestARedBaseNamesTheRangeSinceTheLastGreenCommit(t *testing.T) {
	f := newFake(t)
	f.base(sha4, checkRun("test", "failure"), checkRun("lint", "success"))
	f.set("/commits/"+sha4+"/status?per_page=100", m{"statuses": []m{
		{"context": "ci", "state": "error", "target_url": "https://ci/1"}}})
	// sha4 is a merge commit of side, sha3 was cancelled and pushed directly.
	f.history(
		f.commitNode(sha4, sha3, "FAILURE", time.Hour, 12),
		f.commitNode(side, sha1, "SUCCESS", time.Hour, 12),
		f.commitNode(sha3, sha2, "CANCELLED", 2*time.Hour, 0),
		f.commitNode(sha2, sha1, "SUCCESS", 48*time.Hour, 11),
		f.commitNode(sha1, "", "SUCCESS", 72*time.Hour, 10),
	)
	log := &memory{}
	reconcile(t, baseSource(t, f, log))
	equal(t, log.keys(), redKey(sha4))
	want := events.RedBase{
		Repo: repo, Branch: branch, Commit: sha4, LastGreen: sha2,
		Failed: []events.FailedCheck{{Name: "test", URL: "https://github.com/run/test"}, {Name: "ci", URL: "https://ci/1"}},
		Merges: []events.BaseMerge{{Commit: sha3}, {Commit: sha4, Pull: 12, Item: 2}},
	}
	if got := redPayload(t, log, 0); !reflect.DeepEqual(got, want) {
		t.Errorf("payload:\n got %+v\nwant %+v", got, want)
	}
}

func TestWithoutAGreenCommitTheEventNamesTheMergesOfTheLastDay(t *testing.T) {
	f := newFake(t)
	f.base(sha4, checkRun("test", "timed_out"))
	f.history(
		f.commitNode(sha4, sha3, "FAILURE", time.Hour, 12),
		f.commitNode(sha3, sha2, "CANCELLED", 23*time.Hour, 11),
		f.commitNode(sha2, "", "CANCELLED", 25*time.Hour, 10),
	)
	log := &memory{}
	reconcile(t, baseSource(t, f, log))
	got := redPayload(t, log, 0)
	want := []events.BaseMerge{{Commit: sha3, Pull: 11, Item: 1}, {Commit: sha4, Pull: 12, Item: 2}}
	if !got.GreenUnknown || got.LastGreen != "" || !reflect.DeepEqual(got.Merges, want) {
		t.Errorf("payload %+v", got)
	}

	// At most 20 are named, the newest.
	var nodes []m
	oid := func(i int) string { return strings.Repeat("a", 38) + string(rune('a'+i/10)) + string(rune('0'+i%10)) }
	for i := range 25 {
		parent := oid(i + 1)
		if i == 0 {
			nodes = append(nodes, f.commitNode(sha4, parent, "FAILURE", time.Minute, 0))
			continue
		}
		nodes = append(nodes, f.commitNode(oid(i), parent, "CANCELLED", time.Minute, 0))
	}
	f.history(nodes...)
	log = &memory{}
	reconcile(t, baseSource(t, f, log))
	if got := redPayload(t, log, 0); len(got.Merges) != 20 || got.Merges[19].Commit != sha4 || got.Merges[0].Commit != oid(19) {
		t.Errorf("%d merges: %+v", len(got.Merges), got.Merges)
	}
}

func TestEachChangeOfTheBaseIsWrittenOnce(t *testing.T) {
	f := newFake(t)
	log := &memory{}
	s := baseSource(t, f, log)

	// A green base that was never red is no change.
	f.base(sha1, checkRun("test", "success"))
	reconcile(t, s)
	equal(t, log.keys())

	f.base(sha2, checkRun("test", "failure"))
	f.history(f.commitNode(sha2, sha1, "FAILURE", time.Hour, 11), f.commitNode(sha1, "", "SUCCESS", 2*time.Hour, 10))
	reconcile(t, s)
	reconcile(t, s)
	// A restart reads the state from the log.
	s = baseSource(t, f, log)
	reconcile(t, s)
	equal(t, log.keys(), redKey(sha2))

	// A later red commit is the same red state.
	f.base(sha3, checkRun("test", "failure"))
	reconcile(t, s)
	// Unknown writes nothing and does not end the red.
	for _, runs := range [][]m{nil, {checkRun("test", "cancelled")}, {checkRun("test", "in_progress")},
		{checkRun("test", "success"), checkRun("e2e", "queued")}, {checkRun("test", "skipped")}} {
		f.base(sha4, runs...)
		reconcile(t, s)
	}
	equal(t, log.keys(), redKey(sha2))

	f.base(sha4, checkRun("test", "success"))
	reconcile(t, s)
	reconcile(t, baseSource(t, f, log))
	equal(t, log.keys(), redKey(sha2), greenKey(sha4)+"/1")

	// The checks of the same commit run again: red and green once more.
	f.base(sha4, checkRun("test", "failure"))
	f.history(f.commitNode(sha4, "", "FAILURE", time.Hour, 0))
	reconcile(t, s)
	f.base(sha4, checkRun("test", "success"))
	reconcile(t, s)
	equal(t, log.keys(), redKey(sha2), greenKey(sha4)+"/1", redKey(sha4)+"/2", greenKey(sha4)+"/3")
}

// A failed run whose re-run passed is in the answer of filter=all only. The
// merge does not count it, so it must not hold the base red.
func TestAPassedReRunTurnsTheBaseGreen(t *testing.T) {
	f := newFake(t)
	log := &memory{}
	s := baseSource(t, f, log)
	f.base(sha2, checkRun("test", "failure"))
	f.history(f.commitNode(sha2, "", "FAILURE", time.Hour, 0))
	reconcile(t, s)

	f.base(sha2, checkRun("test", "success"))
	f.set("/commits/"+sha2+"/check-runs?filter=all&per_page=100",
		m{"check_runs": []m{checkRun("test", "failure"), checkRun("test", "success")}})
	reconcile(t, s)
	equal(t, log.keys(), redKey(sha2), greenKey(sha2)+"/1")
}

// The reader judges a base by the states of REST, the merge by the counts of
// GraphQL; both with baseConclusion.
func TestTheReaderAndTheMergeJudgeABaseAlike(t *testing.T) {
	for _, states := range []string{
		"", "cancelled", "skipped", "success", "neutral", "success skipped", "success cancelled", "success stale",
		"success in_progress", "success queued", "failure", "failure cancelled", "success failure", "success timed_out",
		"cancelled startup_failure", "success action_required",
	} {
		f := newFake(t)
		var runs []m
		for i, state := range strings.Fields(states) {
			runs = append(runs, checkRun(string(rune('a'+i)), state))
		}
		f.base(sha1, runs...)
		read, err := newAppClient(t, f).readBase(context.Background(), repo, branch)
		if err != nil {
			t.Fatal(err)
		}
		f.graphql = `{"data":{"repository":{"pullRequest":{"state":"OPEN","headRefOid":"` + sha1 + `","mergeable":"MERGEABLE",
			"baseRef":{"target":{"statusCheckRollup":{"contexts":{"checkRunCountsByState":[{"state":"FAILURE","count":0}` +
			counts(strings.ToUpper(states)) + `]}}}},"commits":{"nodes":[{"commit":{"oid":"` + sha1 + `","statusCheckRollup":null}}]}}}}}`
		merge, err := newAppClient(t, f).PullFacts(context.Background(), repo, 12)
		if err != nil {
			t.Fatal(err)
		}
		if got := baseConclusion(read.states); got != merge.BaseChecks {
			t.Errorf("%q: the reader says %q, the merge %q", states, got, merge.BaseChecks)
		}
	}
}

func TestAnUnchangedBaseCostsNoQuota(t *testing.T) {
	f := newFake(t)
	f.base(sha2, checkRun("test", "failure"))
	f.history(f.commitNode(sha2, "", "FAILURE", time.Hour, 0))
	s := baseSource(t, f, &memory{})
	reconcile(t, s)
	s.client.TakeCounts()
	reconcile(t, s)
	got := map[string]CallCount{}
	for _, n := range s.client.TakeCounts() {
		got[n.Route] = n
	}
	for _, route := range []string{"/git/ref/{ref}", "/commits/{sha}/check-runs", "/commits/{sha}/status"} {
		n := got["GET /repos/{repo}"+route]
		if n.Calls != 1 || n.NotModified != 1 {
			t.Errorf("%s: %d calls, %d not modified", route, n.Calls, n.NotModified)
		}
	}
	if n := f.count("POST /graphql"); n != 1 {
		t.Errorf("%d queries, want only that of the change", n)
	}
}
