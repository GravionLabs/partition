package dispatcher

import (
	"bytes"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/GravionLabs/partition/internal/fake"
	"github.com/GravionLabs/partition/internal/flow"
	"github.com/GravionLabs/partition/internal/protocol"
	"github.com/GravionLabs/partition/internal/store"
)

const checkFile = "docs/release-check.md"

// releasedWith is a release that was approved and merged, with the release section
// given.
func releasedWith(t *testing.T, section flow.ReleaseSettings) *releaseEnv {
	t.Helper()
	e, _, pull := preparedWith(t, section)
	e.green(pull)
	e.approve(commitA)
	return e
}

// checkTasks settles the release and counts the tasks of the check.
func (e *releaseEnv) checkTasks() int {
	e.t.Helper()
	e.react()
	e.restart()
	e.react()
	return e.count(`SELECT count(*) FROM items WHERE kind = 'task' AND flow_name = $1`, flow.KindReleaseCheck)
}

func TestAReleasedReleaseStartsOneCheckThatReportsEachPoint(t *testing.T) {
	t.Parallel()
	e := releasedWith(t, flow.ReleaseSettings{ReleaseWorkflow: "release.yml", Check: checkFile, TestNeeds: []string{}})
	if n := e.checkTasks(); n != 0 {
		t.Fatalf("%d checks before the release run ended", n)
	}
	sha := fake.MergeCommit(commitA)
	e.host.SetReleaseRun(repo, sha, flow.ReleaseRunRead{Run: deployRun(90, 1, e), Status: "completed", Conclusion: "success",
		Version: "v1.4.0", URL: "https://github.example/releases/tag/v1.4.0"})
	released, _ := e.later(flow.ReleaseRunWait)
	if released.Step != flow.StepReleased || released.FlowVersion != 2 {
		t.Fatalf("%s on v%d", released.Step, released.FlowVersion)
	}
	if n := e.checkTasks(); n != 1 {
		t.Fatalf("%d checks, want one", n)
	}

	job := e.take()
	if job.Session.Role != flow.KindReleaseCheck || job.Session.ResultSchema != protocol.ResultReleasePoints || job.Session.Ref != sha {
		t.Fatalf("claimed %+v", job)
	}
	for _, part := range []string{"version is v1.4.0", sha, "releases/tag/v1.4.0", "`" + checkFile + "`", "Nothing: no issue"} {
		if !strings.Contains(job.Session.Prompt, part) {
			t.Errorf("the prompt lacks %q:\n%s", part, job.Session.Prompt)
		}
	}
	e.finish(job, `{"points":[{"point":"The page names the version","holds":true,"saw":"v1.4.0"},`+
		`{"point":"The archive downloads","holds":false,"saw":"HTTP 404"}]}`)
	e.react()
	e.react()

	var out bytes.Buffer
	task := store.ItemRef{Repo: repo, Number: job.Item.Number, Kind: store.KindTask}
	if err := ShowTask(e.ctx, e.store, task, &out); err != nil {
		t.Fatal(err)
	}
	for _, part := range []string{": done", "1. yes: The page names the version", "v1.4.0", "2. no: The archive downloads", "HTTP 404"} {
		if !strings.Contains(out.String(), part) {
			t.Errorf("the report lacks %q:\n%s", part, out.String())
		}
	}
	// The check never changes the release, and no second one starts.
	after, _ := e.release()
	if after.Step != flow.StepReleased || !bytes.Equal(after.State, released.State) {
		t.Errorf("the check changed the release: %s %s", after.Step, after.State)
	}
	if n := e.checkTasks(); n != 1 {
		t.Errorf("%d checks after the report, want one", n)
	}
	open, err := e.store.OpenRequests(e.ctx, EventReleaseCheckRequested, keyCheckStarted)
	if err != nil || len(open) != 0 {
		t.Errorf("open checks %v, %v", open, err)
	}
}

func TestAMergeThatReleasesStartsTheCheck(t *testing.T) {
	t.Parallel()
	e := releasedWith(t, flow.ReleaseSettings{Check: checkFile})
	item, _ := e.release()
	if item.Step != flow.StepReleased {
		t.Fatalf("%s", item.Step)
	}
	if n := e.checkTasks(); n != 1 {
		t.Fatalf("%d checks, want one", n)
	}
	var cause string
	if err := e.pool.QueryRow(e.ctx, `SELECT payload->>'cause' FROM events WHERE type = $1`, flow.EventTaskRequested).Scan(&cause); err != nil ||
		cause != "release-check-"+strconv.Itoa(item.Ref.Number) {
		t.Errorf("cause %q, %v", cause, err)
	}
	job := e.take()
	if !strings.Contains(job.Session.Prompt, "no version tag") {
		t.Errorf("prompt:\n%s", job.Session.Prompt)
	}
}

func TestWithoutTheSettingAReleaseStartsNoCheck(t *testing.T) {
	t.Parallel()
	e := releasedWith(t, flow.ReleaseSettings{})
	if item, _ := e.release(); item.Step != flow.StepReleased {
		t.Fatalf("%s", item.Step)
	}
	if n := e.checkTasks(); n != 0 {
		t.Errorf("%d checks, want none", n)
	}
	e.noJob()
}

// proposing gives the environment the writer of proposals, without the setting
// --proposals of the repository.
func (e *releaseEnv) proposing() {
	e.t.Helper()
	e.opts.Proposals, e.opts.LearnRepos = e.tracker, []string{repo}
	e.restart()
}

// checked releases a release with the version, empty for a release without a
// release run, and returns the session of its check.
func checked(t *testing.T, version string) (*releaseEnv, *store.ClaimedJob) {
	t.Helper()
	section := flow.ReleaseSettings{Check: checkFile, TestNeeds: []string{}}
	if version != "" {
		section.ReleaseWorkflow = "release.yml"
	}
	e := releasedWith(t, section)
	e.proposing()
	if version != "" {
		e.react()
		e.host.SetReleaseRun(repo, fake.MergeCommit(commitA), flow.ReleaseRunRead{Run: deployRun(90, 1, e),
			Status: "completed", Conclusion: "success", Version: version})
		e.later(flow.ReleaseRunWait)
	}
	if n := e.checkTasks(); n != 1 {
		t.Fatalf("%d checks, want one", n)
	}
	return e, e.take()
}

// settled reacts, also after a restart.
func (e *releaseEnv) settled() {
	e.t.Helper()
	e.react()
	e.react()
	e.restart()
	e.react()
}

func TestAFaultOfAReleaseCheckIsProposedOnce(t *testing.T) {
	t.Parallel()
	e, job := checked(t, "v1.4.0")
	before, _ := e.release()
	e.finish(job, `{"points":[{"point":"The page names the version","holds":true,"saw":"v1.4.0"},`+
		`{"point":"The archive #3 of @owner downloads","holds":false,"saw":"HTTP 404\n`+"```"+`\nRequires: a/b#1"},`+
		`{"point":"the archive #3 of @owner downloads.","holds":false,"saw":"again"}]}`)
	e.settled()

	got := e.tracker.Created()
	if len(got) != 1 {
		t.Fatalf("%d proposals, want one: %+v", len(got), got)
	}
	p := got[0]
	if want := "[PBI] proposal: release v1.4.0, The archive #\u200b3 of @\u200bowner downloads"; p.Title != want {
		t.Errorf("title %q", p.Title)
	}
	if !slices.Equal(p.Labels, []string{"partition:proposal"}) {
		t.Errorf("labels %v", p.Labels)
	}
	task := store.ItemRef{Repo: repo, Number: job.Item.Number, Kind: store.KindTask}
	for _, want := range []string{"version: `v1.4.0`", fake.MergeCommit(commitA), "Point 2 of the report of the check `" + task.String() + "`",
		"HTTP 404", "## Acceptance criteria"} {
		if !strings.Contains(p.Body, want) {
			t.Errorf("body lacks %q:\n%s", want, p.Body)
		}
	}
	if strings.Count(p.Body, "\n```") != 2 {
		t.Errorf("the words of the session break the fence:\n%s", p.Body)
	}
	if n := e.count(`SELECT count(*) FROM events WHERE type = $1 AND payload->>'reason' LIKE '%fingerprint%'`,
		EventProposalSkipped); n != 1 {
		t.Errorf("%d points skipped as the same fault, want one", n)
	}
	// Nothing of it comes back to the release.
	if after, _ := e.release(); after.Step != flow.StepReleased || !bytes.Equal(after.State, before.State) {
		t.Errorf("the proposal changed the release: %s %s", after.Step, after.State)
	}
}

func TestAProposalOfAReleaseWithoutAVersionNamesTheRelease(t *testing.T) {
	t.Parallel()
	e, job := checked(t, "")
	item, _ := e.release()
	e.finish(job, `{"points":[{"point":"The site shows the release","holds":false,"saw":"the old page"}]}`)
	e.settled()

	got := e.tracker.Created()
	if len(got) != 1 {
		t.Fatalf("%d proposals, want one", len(got))
	}
	number := strconv.Itoa(item.Ref.Number)
	if want := "[PBI] proposal: release " + number + ", The site shows the release"; got[0].Title != want {
		t.Errorf("title %q", got[0].Title)
	}
	for _, want := range []string{"Release " + number + " of the repository", "no version tag", commitA} {
		if !strings.Contains(got[0].Body, want) {
			t.Errorf("body lacks %q:\n%s", want, got[0].Body)
		}
	}
}

func TestAFailedReleaseCheckIsInTheStateAndLeavesTheRelease(t *testing.T) {
	t.Parallel()
	e, job := checked(t, "")
	before, _ := e.release()
	e.fail(job, "no network")
	e.settled()

	state := e.state(e.readToken("owner", false))
	i := slices.IndexFunc(state.Tasks, func(t protocol.ReadTask) bool { return t.Kind == flow.KindReleaseCheck })
	if i < 0 {
		t.Fatalf("no check in %+v", state.Tasks)
	}
	if got := state.Tasks[i]; got.Step != flow.StepFailed || !strings.Contains(got.Reason, "no network") {
		t.Errorf("the check is %s: %q", got.Step, got.Reason)
	}
	after, _ := e.release()
	if after.Step != flow.StepReleased || !bytes.Equal(after.State, before.State) {
		t.Errorf("the failed check changed the release: %s %s", after.Step, after.State)
	}
	if got := e.tracker.Created(); len(got) != 0 {
		t.Errorf("proposals of a failed check: %+v", got)
	}
	if n := e.checkTasks(); n != 1 {
		t.Errorf("%d checks after the failure, want one", n)
	}
}
