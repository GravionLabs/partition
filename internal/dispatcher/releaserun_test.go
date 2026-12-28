package dispatcher

import (
	"strings"
	"testing"

	"github.com/GravionLabs/partition/internal/fake"
	"github.com/GravionLabs/partition/internal/flow"
)

// merged is a release that was approved and merged and follows release.yml.
func merged(t *testing.T) (*releaseEnv, string) {
	t.Helper()
	e, _, pull := prepared(t, "release.yml")
	e.green(pull)
	e.approve(commitA)
	item, st := e.release()
	sha := fake.MergeCommit(commitA)
	if item.Step != flow.StepReleasing || st.Merge != sha {
		t.Fatalf("%s %+v", item.Step, st)
	}
	return e, sha
}

func deployRun(id int64, attempt int, started *releaseEnv) *flow.ReleaseRun {
	return &flow.ReleaseRun{ID: id, URL: "https://github.example/runs/1", Attempt: attempt, Started: started.clock.Now().UTC()}
}

func (e *releaseEnv) noOtherStart() {
	e.t.Helper()
	open, _ := e.release()
	if ref, started := e.start(); started || ref != open.Ref {
		e.t.Errorf("another release started beside the open one: %v", ref)
	}
}

func TestAFailedReleaseRunAsksAPersonUntilANewAttemptSucceeds(t *testing.T) {
	t.Parallel()
	e, sha := merged(t)
	run := deployRun(90, 1, e)
	e.host.SetReleaseRun(repo, sha, flow.ReleaseRunRead{Run: run, Status: "completed", Conclusion: "failure",
		Job: &flow.ReleaseJob{Name: "publish", URL: "https://github.example/job/1"}})
	e.noOtherStart()
	e.restart()
	item, st := e.later(flow.ReleaseRunWait)
	if item.Step != flow.StepAsking || st.Asks != flow.AsksRun || !strings.Contains(st.Waiting, "publish") ||
		!strings.Contains(st.Waiting, "https://github.example/job/1") {
		t.Fatalf("%s %+v", item.Step, st)
	}
	e.noOtherStart()
	if _, err := ContinueRelease(e.ctx, e.store, repo); err == nil {
		t.Error("continued a failed release run")
	}
	// partition starts nothing: the person runs it again, and no command follows.
	again := *run
	again.Attempt = 2
	e.host.SetReleaseRun(repo, sha, flow.ReleaseRunRead{Run: &again, Status: "in_progress"})
	if item, _ = e.later(flow.ReleasePullWait); item.Step != flow.StepReleasing {
		t.Fatalf("a new attempt: %s", item.Step)
	}
	e.noOtherStart()
	e.host.SetReleaseRun(repo, sha, flow.ReleaseRunRead{Run: &again, Status: "completed", Conclusion: "success",
		Version: "v1.4.0", URL: "https://github.example/releases/tag/v1.4.0"})
	item, st = e.later(flow.ReleaseRunWait)
	if item.Step != flow.StepReleased || st.Version != "v1.4.0" || st.ReleaseURL != "https://github.example/releases/tag/v1.4.0" {
		t.Fatalf("%s %+v", item.Step, st)
	}
	if ref, started := e.start(); !started || ref == item.Ref {
		t.Errorf("no next release: %v %v", ref, started)
	}
}

func TestAStopAfterAReleaseRunThatNeverAppearedEndsItAsFailedForGood(t *testing.T) {
	t.Parallel()
	e, sha := merged(t)
	if item, _ := e.later(flow.ReleaseRunWait); item.Step != flow.StepReleasing {
		t.Fatalf("asked too early: %s", item.Step)
	}
	item, st := e.later(flow.ReleaseAppearTimeout)
	if item.Step != flow.StepAsking || !strings.Contains(st.Waiting, "did not appear") {
		t.Fatalf("%s %+v", item.Step, st)
	}
	e.stop()
	if item, _ = e.release(); item.Step != flow.StepFailed {
		t.Fatalf("%s", item.Step)
	}
	e.host.SetReleaseRun(repo, sha, flow.ReleaseRunRead{Run: deployRun(91, 1, e), Status: "completed", Conclusion: "success"})
	if item, _ = e.later(flow.ReleasePullWait); item.Step != flow.StepFailed {
		t.Errorf("a later run was followed: %s", item.Step)
	}
	open, err := e.store.OpenRequests(e.ctx, EventReleaseFollowRequested, keyFollowRead)
	if err != nil || len(open) != 0 {
		t.Errorf("open reads %v, %v", open, err)
	}
}
