package dispatcher

import (
	"bytes"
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
	section.Faults = "propose"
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
	e := releasedWith(t, flow.ReleaseSettings{})
	if item, _ := e.release(); item.Step != flow.StepReleased {
		t.Fatalf("%s", item.Step)
	}
	if n := e.checkTasks(); n != 0 {
		t.Errorf("%d checks, want none", n)
	}
	e.noJob()
}
