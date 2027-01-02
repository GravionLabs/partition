package dispatcher

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"testing"

	"github.com/GravionLabs/partition/internal/fake"
	"github.com/GravionLabs/partition/internal/flow"
	"github.com/GravionLabs/partition/internal/store"
)

// ends puts the latest release at the step, one that is started if there is
// none.
func (e *releaseEnv) ends(step string) {
	e.t.Helper()
	if _, err := e.store.LatestRelease(e.ctx, repo); err != nil {
		e.start()
	}
	item, err := e.store.LatestRelease(e.ctx, repo)
	if err != nil {
		e.t.Fatal(err)
	}
	item.Step = step
	if err := e.store.InTx(e.ctx, func(ctx context.Context, tx store.Tx) error { return e.store.PutItem(ctx, tx, item) }); err != nil {
		e.t.Fatal(err)
	}
}

// released is an environment whose last release ended as released, with the
// done milestone 3 whose merge the default branch holds.
func released(t *testing.T, starts bool) *releaseEnv {
	t.Helper()
	e := newMilestoneEnv(t, starts)
	e.host.SetLacking(repo, "")
	e.ends(flow.StepReleased)
	e.host.SetMilestones(repo, doneMilestone(3, commitA))
	return e
}

func (e *releaseEnv) closedMilestones(want ...string) {
	e.t.Helper()
	if got := e.host.ClosedMilestones(); !slices.Equal(got, want) {
		e.t.Errorf("closed %q, want %q", got, want)
	}
}

// unclosed returns why the milestone is still open, as written last.
func (e *releaseEnv) unclosed(number int) string {
	e.t.Helper()
	_, payload, err := e.store.LastRepoNote(e.ctx, EventMilestonesJudged, repo)
	if err != nil {
		e.t.Fatal(err)
	}
	var judged MilestonesJudged
	if err := json.Unmarshal(payload, &judged); err != nil {
		e.t.Fatal(err)
	}
	for _, m := range judged.Milestones {
		if m.Number == number {
			return m.Unclosed
		}
	}
	e.t.Fatalf("milestone %d is not noted: %s", number, payload)
	return ""
}

func TestAReleasedMilestoneIsClosedAndRecorded(t *testing.T) {
	t.Parallel()
	e := released(t, true)
	e.pass()
	e.closedMilestones(repo + "#3")
	item, _ := e.release()
	if n := e.count(`SELECT count(*) FROM events WHERE type = $1 AND payload->'milestone'->>'number' = '3'
		AND payload->'milestone'->>'title' = 'M3' AND payload->>'release' = $2::int::text AND payload->>'repo' = $3`,
		EventMilestoneClosed, item.Ref.Number, repo); n != 1 {
		t.Errorf("%d events of the close", n)
	}
}

func TestWhatKeepsAMilestoneOpen(t *testing.T) {
	t.Parallel()
	open := doneMilestone(3, commitA)
	open.Issues[0].Below[0].Closed = false
	noFeature := doneMilestone(3, commitA)
	noFeature.Issues[0].Feature = false
	noMerge := doneMilestone(3, commitA)
	noMerge.Issues[0].Below[0].Merges = nil
	two := doneMilestone(3, commitA)
	two.Issues[0].Below = append(two.Issues[0].Below,
		flow.MilestoneIssue{Repo: repo, Number: 8, Closed: true, Completed: true, Merges: []string{commitB}})
	for name, prepare := range map[string]func(e *releaseEnv){
		"an open issue": func(e *releaseEnv) { e.host.SetMilestones(repo, open) },
		"no Feature":    func(e *releaseEnv) { e.host.SetMilestones(repo, noFeature) },
		"no merge":      func(e *releaseEnv) { e.host.SetMilestones(repo, noMerge) },
		"one of two merges is not on the default branch": func(e *releaseEnv) {
			e.host.SetMilestones(repo, two)
			e.host.SetLacking(repo, "", commitB)
		},
		"a release is open":      func(e *releaseEnv) { e.ends(flow.StepApproval) },
		"the last one failed":    func(e *releaseEnv) { e.ends(flow.StepFailed) },
		"the last one stopped":   func(e *releaseEnv) { e.ends(flow.StepStopped) },
		"the last one was empty": func(e *releaseEnv) { e.ends(flow.StepEmpty) },
		"the instance is paused": func(e *releaseEnv) {
			if _, _, err := e.store.Pause(e.ctx, "", "why", "owner"); err != nil {
				e.t.Fatal(err)
			}
		},
		"the repository is paused": func(e *releaseEnv) {
			if _, _, err := e.store.Pause(e.ctx, repo, "why", "owner"); err != nil {
				e.t.Fatal(err)
			}
		},
		"switched off": func(e *releaseEnv) {
			e.opts.ReleaseRepos, e.opts.MilestoneRepos = nil, nil
			e.restart()
		},
	} {
		t.Run(name, func(t *testing.T) {
			e := released(t, true)
			prepare(e)
			e.pass()
			e.closedMilestones()
			if n := e.count(`SELECT count(*) FROM events WHERE type = $1`, EventMilestoneClosed); n != 0 {
				t.Errorf("%d events", n)
			}
		})
	}
}

func TestWithoutAReleaseNoMilestoneIsClosed(t *testing.T) {
	t.Parallel()
	e := newMilestoneEnv(t, true)
	e.host.SetLacking(repo, "")
	e.host.SetMilestones(repo, doneMilestone(3, commitA))
	e.pass()
	e.closedMilestones()
}

func TestARepositoryWhereAPersonStartsReleasesClosesNoMilestone(t *testing.T) {
	t.Parallel()
	e := released(t, false)
	e.pass()
	e.closedMilestones()
	if why := e.unclosed(3); why != "" {
		t.Errorf("unclosed: %q", why)
	}
}

func TestAPausedMilestoneIsClosedAfterwards(t *testing.T) {
	t.Parallel()
	for name, scope := range map[string]string{"instance": "", "repository": repo} {
		t.Run(name, func(t *testing.T) {
			e := released(t, true)
			if _, _, err := e.store.Pause(e.ctx, scope, "why", "owner"); err != nil {
				t.Fatal(err)
			}
			e.pass()
			e.closedMilestones()
			if why := e.unclosed(3); why != "new work is paused" {
				t.Errorf("unclosed: %q", why)
			}
			if _, _, err := e.store.Unpause(e.ctx, scope, "owner"); err != nil {
				t.Fatal(err)
			}
			e.pass()
			e.closedMilestones(repo + "#3")
		})
	}
}

func TestAMilestoneOfASwitchedOffRepositoryIsClosedAfterwards(t *testing.T) {
	t.Parallel()
	e := released(t, true)
	on := e.opts
	e.opts.ReleaseRepos, e.opts.MilestoneRepos = nil, nil
	e.restart()
	e.pass()
	e.closedMilestones()
	e.opts = on
	e.restart()
	e.pass()
	e.closedMilestones(repo + "#3")
}

// The close asks nothing about who started the release.
func TestAReleaseStartedByAnyoneClosesItsMilestones(t *testing.T) {
	t.Parallel()
	for name, start := range map[string]func(e *releaseEnv){
		"the milestone": func(e *releaseEnv) { e.host.SetMilestones(repo, doneMilestone(3, commitA)); e.pass() },
		"another milestone": func(e *releaseEnv) {
			e.host.SetMilestones(repo, doneMilestone(4, commitA))
			e.pass()
			e.host.SetMilestones(repo, doneMilestone(3, commitA), doneMilestone(4, commitA))
		},
		"a person": func(e *releaseEnv) { e.start(); e.react(); e.host.SetMilestones(repo, doneMilestone(3, commitA)) },
	} {
		t.Run(name, func(t *testing.T) {
			e := newMilestoneEnv(t, true)
			start(e)
			item, st := e.release()
			e.pass()
			e.closedMilestones()
			e.green(st.Pull)
			e.approve(commitA)
			if item, _ = e.release(); item.Step != flow.StepReleased {
				t.Fatalf("%s", item.Step)
			}
			// The merge brought it into the default branch.
			e.host.SetLacking(repo, "")
			e.pass()
			if !slices.Contains(e.host.ClosedMilestones(), repo+"#3") {
				t.Errorf("closed %q", e.host.ClosedMilestones())
			}
			if e.releases() != 1 {
				t.Errorf("%d releases", e.releases())
			}
		})
	}
}

func TestWithAReleaseWorkflowTheMilestoneIsClosedAfterItsRun(t *testing.T) {
	t.Parallel()
	e, _, pull := preparedWith(t, flow.ReleaseSettings{ReleaseWorkflow: "release.yml"})
	e.opts.ReleaseRepos, e.opts.MilestoneRepos = []string{repo}, []string{repo}
	e.restart()
	e.host.SetMilestones(repo, doneMilestone(3, commitA))
	e.green(pull)
	e.approve(commitA)
	if item, _ := e.release(); item.Step != flow.StepReleasing {
		t.Fatalf("%s", item.Step)
	}
	// Merged into the default branch, and its run is not over.
	e.pass()
	e.closedMilestones()
	e.host.SetReleaseRun(repo, fake.MergeCommit(commitA),
		flow.ReleaseRunRead{Run: deployRun(90, 1, e), Status: "completed", Conclusion: "success"})
	e.later(flow.ReleaseRunWait)
	e.pass()
	if item, _ := e.release(); item.Step != flow.StepReleased {
		t.Fatalf("%s", item.Step)
	}
	e.closedMilestones(repo + "#3")
}

func TestALateIssueKeepsTheMilestoneOpenUntilItIsReleasedOrMoved(t *testing.T) {
	t.Parallel()
	late := func(merged bool) flow.Milestone {
		m := doneMilestone(3, commitA)
		issue := flow.MilestoneIssue{Repo: repo, Number: 8}
		if merged {
			issue.Closed, issue.Completed, issue.Merges = true, true, []string{commitB}
		}
		m.Issues = append(m.Issues, issue)
		return m
	}
	for _, moved := range []bool{true, false} {
		e := released(t, true)
		e.host.SetMilestones(repo, late(false))
		e.pass()
		e.closedMilestones()
		e.host.SetMilestones(repo, late(true))
		e.host.SetLacking(repo, "", commitB)
		e.pass()
		e.closedMilestones()
		if why := e.unclosed(3); why != "merges that are not released yet" {
			t.Errorf("unclosed: %q", why)
		}
		// The pass started the release of the milestone, which ends.
		if e.releases() != 2 {
			t.Fatalf("%d releases", e.releases())
		}
		e.ends(flow.StepReleased)
		if moved {
			e.host.SetMilestones(repo, doneMilestone(3, commitA))
		} else {
			// It brought the issue out.
			e.host.SetLacking(repo, "")
		}
		e.pass()
		e.closedMilestones(repo + "#3")
	}
}

func TestADoneMilestoneSaysWhyItIsStillOpenAfterAFailedRelease(t *testing.T) {
	t.Parallel()
	e := released(t, true)
	e.ends(flow.StepFailed)
	e.pass()
	if why := e.unclosed(3); why != "the last release ended as failed" {
		t.Errorf("unclosed: %q", why)
	}
	e.ends(flow.StepApproval)
	e.pass()
	if why := e.unclosed(3); why != "a release is open" {
		t.Errorf("unclosed: %q", why)
	}
}

func TestAFailedCloseIsTriedAgainAndHoldsNothingUp(t *testing.T) {
	t.Parallel()
	e := released(t, true)
	// The base holds something new for milestone 4, which starts a release.
	e.host.SetLacking(repo, "", commitB)
	e.host.SetReleaseCommits(repo, flow.ReleaseCommit{Commit: commitB, Checks: "success", Item: 2})
	e.host.SetMilestones(repo, doneMilestone(3, commitA), doneMilestone(4, commitB))
	e.host.FailCloseMilestone(errors.New("HTTP 403"))
	e.clock.Advance(MilestoneEvery)
	if err := e.reactor.milestonesRoutine().run(e.ctx); err != nil {
		t.Fatal(err)
	}
	if e.releases() != 2 {
		t.Errorf("%d releases", e.releases())
	}
	if why := e.unclosed(3); why != "the close failed: HTTP 403" {
		t.Errorf("unclosed: %q", why)
	}
	e.ends(flow.StepReleased)
	e.host.SetLacking(repo, "")
	e.pass()
	e.closedMilestones()
	e.host.FailCloseMilestone(nil)
	e.pass()
	e.closedMilestones(repo+"#3", repo+"#4")
}

func TestAMilestoneIsClosedOncePerRelease(t *testing.T) {
	t.Parallel()
	e := released(t, true)
	e.pass()
	e.restart()
	e.pass()
	e.closedMilestones(repo + "#3")
	// A person opens it again.
	e.host.SetMilestones(repo, doneMilestone(3, commitA))
	e.restart()
	e.pass()
	e.closedMilestones(repo + "#3")
	if why := e.unclosed(3); why != "it was closed after this release and opened again" {
		t.Errorf("unclosed: %q", why)
	}
	// The next release closes it again.
	e.start()
	e.react()
	e.ends(flow.StepReleased)
	e.pass()
	e.closedMilestones(repo+"#3", repo+"#3")
}
