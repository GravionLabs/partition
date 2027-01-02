package dispatcher

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/GravionLabs/partition/internal/flow"
	"github.com/GravionLabs/partition/internal/store"
)

// newMilestoneEnv is a release environment without a candidate workflow and a
// test, where a done milestone starts a release when starts says so.
func newMilestoneEnv(t *testing.T, starts bool) *releaseEnv {
	t.Helper()
	opts := releaseOptions()
	policy := opts.ReleasePolicy
	opts.ReleasePolicy = func(r string) (flow.Policy, error) {
		p, err := policy(r)
		if err == nil {
			p.Release = &flow.ReleaseSettings{}
		}
		return p, err
	}
	of := RoutineOptions{ReleaseRepos: []string{repo}}
	if starts {
		of.MilestoneRepos = []string{repo}
	}
	e := &releaseEnv{reactEnv: newRoutineEnv(t, opts, of), opts: opts}
	e.restart()
	e.configure(repo)
	e.host.SetReleaseCommits(repo, flow.ReleaseCommit{Commit: commitA, Checks: "success", Item: 2})
	e.host.SetLacking(repo, "", commitA)
	return e
}

// doneMilestone is one with a closed Feature whose issue was merged with the
// commit.
func doneMilestone(number int, commit string) flow.Milestone {
	return flow.Milestone{Number: number, Title: "M" + strconv.Itoa(number), Issues: []flow.MilestoneIssue{{
		Repo: repo, Number: 1, Feature: true, Closed: true, Completed: true,
		Below: []flow.MilestoneIssue{{Repo: repo, Number: 2, Closed: true, Completed: true, Merges: []string{commit}}},
	}}}
}

// pass lets the milestones be read again.
func (e *releaseEnv) pass() {
	e.t.Helper()
	e.clock.Advance(MilestoneEvery)
	e.react()
	e.react()
}

func (e *releaseEnv) releases() int {
	e.t.Helper()
	return e.count(`SELECT count(*) FROM events WHERE type = $1`, flow.EventReleaseRequested)
}

func TestADoneMilestoneStartsARelease(t *testing.T) {
	t.Parallel()
	e := newMilestoneEnv(t, true)
	e.host.SetMilestones(repo, doneMilestone(3, commitA))
	e.pass()
	item, st := e.release()
	if item.Step != flow.StepPreparing || st.Commit != commitA || st.Milestone == nil || st.Milestone.Number != 3 {
		t.Fatalf("%s %+v", item.Step, st)
	}
	if n := e.count(`SELECT count(*) FROM events WHERE type = $1 AND payload->>'cause' = 'milestone' AND payload->'milestone'->>'title' = 'M3'`,
		flow.EventReleaseRequested); n != 1 {
		t.Errorf("%d requests name the milestone", n)
	}
	read := readRelease(store.ReleaseRow{Ref: item.Ref, Step: item.Step, State: item.State})
	if read.Milestone == nil || read.Milestone.Number != 3 || read.Milestone.Title != "M3" {
		t.Errorf("read side: %+v", read.Milestone)
	}
	// It needs the approval of a person like every other.
	item, _ = e.green(st.Pull)
	if item.Step != flow.StepApproval {
		t.Errorf("after the checks: %s", item.Step)
	}
	e.noMerge()
}

func TestWithoutTheSettingNoMilestoneStartsARelease(t *testing.T) {
	t.Parallel()
	e := newMilestoneEnv(t, false)
	open := doneMilestone(4, commitA)
	open.Issues[0].Below[0].Closed = false
	e.host.SetMilestones(repo, doneMilestone(3, commitA), open)
	e.pass()
	if e.releases() != 0 {
		t.Fatal("a release was started")
	}
	_, payload, err := e.store.LastRepoNote(e.ctx, EventMilestonesJudged, repo)
	if err != nil {
		t.Fatal(err)
	}
	var judged MilestonesJudged
	if err := json.Unmarshal(payload, &judged); err != nil {
		t.Fatal(err)
	}
	if len(judged.Milestones) != 2 || len(judged.Milestones[0].Holding) != 0 ||
		!slices.Equal(judged.Milestones[1].Holding, []flow.Holding{{Repo: repo, Number: 2, Why: flow.HoldsOpen}}) {
		t.Errorf("judged %+v", judged)
	}
	// An unchanged judgment is written once, also after a restart.
	e.restart()
	e.pass()
	if n := e.count(`SELECT count(*) FROM events WHERE type = $1`, EventMilestonesJudged); n != 1 {
		t.Errorf("%d judgments", n)
	}
}

func TestAMilestoneStartsAtMostOneRelease(t *testing.T) {
	t.Parallel()
	for _, end := range []string{flow.StepFailed, flow.StepStopped} {
		t.Run(end, func(t *testing.T) {
			e := newMilestoneEnv(t, true)
			e.host.SetMilestones(repo, doneMilestone(3, commitA))
			e.pass()
			// Two reads see it done, and a restart between them.
			e.pass()
			e.restart()
			e.pass()
			item, _ := e.release()
			item.Step = end
			if err := e.store.InTx(e.ctx, func(ctx context.Context, tx store.Tx) error { return e.store.PutItem(ctx, tx, item) }); err != nil {
				t.Fatal(err)
			}
			// An issue added later, merged and not on the default branch.
			m := doneMilestone(3, commitA)
			m.Issues = append(m.Issues, flow.MilestoneIssue{Repo: repo, Number: 8, Closed: true, Completed: true, Merges: []string{commitB}})
			e.host.SetLacking(repo, "", commitA, commitB)
			e.host.SetMilestones(repo, m)
			e.restart()
			e.pass()
			if e.releases() != 1 {
				t.Errorf("%d releases", e.releases())
			}
		})
	}
}

func TestAPauseOfNewItemsLetsAMilestoneStartItsRelease(t *testing.T) {
	t.Parallel()
	e := newMilestoneEnv(t, true)
	e.host.SetMilestones(repo, doneMilestone(3, commitA))
	if _, _, err := e.store.PauseNewItems(e.ctx, "", "drain", "owner"); err != nil {
		t.Fatal(err)
	}
	e.pass()
	if e.releases() != 1 {
		t.Fatalf("%d releases", e.releases())
	}
}

func TestMilestonesThatStartNothing(t *testing.T) {
	t.Parallel()
	noFeature := doneMilestone(3, commitA)
	noFeature.Issues[0].Feature = false
	unread := doneMilestone(3, commitA)
	unread.Error = "incomplete"
	for name, prepare := range map[string]func(e *releaseEnv){
		// A closed milestone is not among the open ones.
		"closed":     func(e *releaseEnv) { e.host.SetMilestones(repo) },
		"no Feature": func(e *releaseEnv) { e.host.SetMilestones(repo, noFeature) },
		"on main":    func(e *releaseEnv) { e.host.SetLacking(repo, "") },
		"base holds nothing new": func(e *releaseEnv) {
			e.host.SetReleaseCommits(repo)
		},
		"the read fails": func(e *releaseEnv) { e.host.FailMilestones(errors.New("HTTP 502")) },
		"incomplete":     func(e *releaseEnv) { e.host.SetMilestones(repo, unread) },
		"the base cannot be read": func(e *releaseEnv) {
			e.host.FailReleaseCommits(errors.New("HTTP 502"))
		},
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
			// A repository that is switched off is not one of those of releases.
			e.routineOpts.ReleaseRepos = nil
			e.restart()
		},
	} {
		t.Run(name, func(t *testing.T) {
			e := newMilestoneEnv(t, true)
			e.host.SetMilestones(repo, doneMilestone(3, commitA))
			prepare(e)
			e.pass()
			if e.releases() != 0 {
				t.Fatalf("%d releases", e.releases())
			}
		})
	}
}

func TestAFailedReadOfTheMilestonesIsTriedAgain(t *testing.T) {
	t.Parallel()
	e := newMilestoneEnv(t, true)
	e.host.SetMilestones(repo, doneMilestone(3, commitA))
	e.host.FailMilestones(errors.New("HTTP 502"))
	e.pass()
	e.host.FailMilestones(nil)
	e.pass()
	if e.releases() != 1 {
		t.Errorf("%d releases", e.releases())
	}
}

func TestAMilestoneWaitsForTheOpenReleaseAndIsJudgedAgain(t *testing.T) {
	t.Parallel()
	for name, onMain := range map[string]bool{"its merges are released": true, "they are not": false} {
		t.Run(name, func(t *testing.T) {
			e := newMilestoneEnv(t, true)
			first, _ := e.start()
			e.host.SetMilestones(repo, doneMilestone(3, commitA))
			e.pass()
			if e.releases() != 1 {
				t.Fatalf("%d releases while one is open", e.releases())
			}
			e.stop()
			if onMain {
				e.host.SetLacking(repo, "")
			}
			e.pass()
			item, st := e.release()
			if started := item.Ref != first; started == onMain || started && st.Milestone == nil {
				t.Errorf("after its end: %s %+v", item.Ref, st)
			}
		})
	}
}

func TestTheReleaseOfAMilestoneWaitsForItsMerges(t *testing.T) {
	t.Parallel()
	e := newMilestoneEnv(t, true)
	e.host.SetMilestones(repo, doneMilestone(3, commitB))
	e.host.SetLacking(repo, "", commitB)
	e.host.SetLacking(repo, commitA, commitB)
	e.pass()
	item, st := e.release()
	if item.Step != flow.StepChoosing || st.Commit != "" || !strings.Contains(st.Waiting, "merges of the milestone M3") {
		t.Fatalf("%s %+v", item.Step, st)
	}
	e.host.SetReleaseCommits(repo,
		flow.ReleaseCommit{Commit: commitB, Item: 2}, flow.ReleaseCommit{Commit: commitA, Checks: "success"})
	e.clock.Advance(flow.ReleaseBaseWait)
	e.react()
	if item, st = e.release(); item.Step != flow.StepChoosing {
		t.Fatalf("with checks that are not done: %s %+v", item.Step, st)
	}
	e.host.SetReleaseCommits(repo,
		flow.ReleaseCommit{Commit: commitB, Checks: "success", Item: 2}, flow.ReleaseCommit{Commit: commitA, Checks: "success"})
	e.clock.Advance(flow.ReleaseBaseWait)
	e.react()
	e.react()
	if item, st = e.release(); item.Step != flow.StepPreparing || st.Commit != commitB {
		t.Fatalf("%s %+v", item.Step, st)
	}
}

func TestTheSummaryNamesTheIssuesThatAreNotInTheCandidate(t *testing.T) {
	t.Parallel()
	e := newMilestoneEnv(t, true)
	e.host.SetMilestones(repo, doneMilestone(3, commitA))
	// The release waits for checks while two issues are added: one open, one
	// merged after the commit of the candidate.
	e.host.SetReleaseCommits(repo, flow.ReleaseCommit{Commit: commitA})
	e.pass()
	m := doneMilestone(3, commitA)
	m.Issues = append(m.Issues,
		flow.MilestoneIssue{Repo: repo, Number: 8},
		flow.MilestoneIssue{Repo: repo, Number: 9, Closed: true, Completed: true, Merges: []string{commitC}},
		flow.MilestoneIssue{Repo: "o/other", Number: 4})
	e.host.SetMilestones(repo, m)
	e.host.SetLacking(repo, "", commitA, commitC)
	e.host.SetLacking(repo, commitA, commitC)
	e.host.SetReleaseCommits(repo, flow.ReleaseCommit{Commit: commitA, Checks: "success", Item: 2})
	e.clock.Advance(flow.ReleaseBaseWait)
	e.react()
	e.react()
	item, st := e.release()
	want := []string{"#8", "o/other#4", "#9"}
	pr := e.host.ReleasePullOf(repo, st.Branch)
	if item.Step != flow.StepPreparing || !slices.Equal(st.Left, want) || pr == nil ||
		!strings.Contains(pr.Body, "not in this candidate: #8, o/other#4, #9.") {
		t.Fatalf("%s %+v, pull %+v", item.Step, st, pr)
	}
	if e.releases() != 1 {
		t.Errorf("%d releases", e.releases())
	}
}

// A merge the default branch has, such as of a hotfix, is not waited for and is
// not named as missing.
func TestTheReleaseOfAMilestoneDoesNotWaitForWhatIsReleased(t *testing.T) {
	t.Parallel()
	e := newMilestoneEnv(t, true)
	m := doneMilestone(3, commitA)
	m.Issues = append(m.Issues, flow.MilestoneIssue{Repo: repo, Number: 8, Closed: true, Completed: true, Merges: []string{commitC}})
	e.host.SetMilestones(repo, m)
	// The candidate does not hold commitC, which the default branch has.
	e.host.SetLacking(repo, commitA, commitC)
	e.pass()
	item, st := e.release()
	if item.Step != flow.StepPreparing || st.Commit != commitA || !slices.Equal(st.Milestone.Merges, []string{commitA}) || len(st.Left) != 0 {
		t.Fatalf("%s %+v", item.Step, st)
	}
}

// The person asked because of the last candidate the limit allows approves it
// without another one, so that question names what it lacks too.
func TestTheQuestionAtTheLimitNamesTheIssuesThatAreNotInTheCandidate(t *testing.T) {
	t.Parallel()
	l := newLoop(t)
	m := doneMilestone(3, commitA)
	m.Issues = append(m.Issues, flow.MilestoneIssue{Repo: repo, Number: 8})
	l.host.SetMilestones(repo, m)
	item, st := l.release()
	st.Milestone = &flow.ReleaseMilestone{Number: 3, Title: "M3"}
	st.Counted = flow.MaxCandidates - 1
	state, err := json.Marshal(st)
	if err != nil {
		t.Fatal(err)
	}
	item.State = state
	if err := l.store.InTx(l.ctx, func(ctx context.Context, tx store.Tx) error { return l.store.PutItem(ctx, tx, item) }); err != nil {
		t.Fatal(err)
	}
	item, st = l.report(fails("one", 1, ""))
	if item.Step != flow.StepAsking || st.Asks != flow.AsksFaults || !slices.Equal(st.Left, []string{"#8"}) {
		t.Fatalf("%s %+v", item.Step, st)
	}
}

func TestTheStateNamesThePullRequestOfAnOpenReleaseUntilItIsMerged(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		name, step, state string
		want              int
	}{
		{"waiting for approval", flow.StepApproval, `{"pull":231}`, 231},
		{"before there is one", flow.StepBuilding, `{}`, 0},
		{"merged", flow.StepAsking, `{"pull":231,"merged_at":"2026-12-22T10:00:00Z"}`, 0},
		{"ended", flow.StepStopped, `{"pull":231}`, 0},
	} {
		read := readRelease(store.ReleaseRow{Step: c.step, State: []byte(c.state)})
		if read.Pull != c.want {
			t.Errorf("%s: pull = %d, want %d", c.name, read.Pull, c.want)
		}
	}
}
