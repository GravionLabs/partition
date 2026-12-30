package dispatcher

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"strings"
	"testing"

	"github.com/GravionLabs/partition/internal/events"
	"github.com/GravionLabs/partition/internal/flow"
	"github.com/GravionLabs/partition/internal/store"
)

const changesCI = "pull request #12 changes `.github/workflows/ci.yml`; a person has to merge it"

// leftToAPerson brings item 7 to the refusal of its merge for a workflow file.
func (e *reactEnv) leftToAPerson() {
	e.t.Helper()
	review := e.toReview()
	if err := e.host.NeedPerson(repo, 12, changesCI); err != nil {
		e.t.Fatal(err)
	}
	e.checks(events.ConclusionSuccess)
	e.approve(review, headA)
	if e.step() != flow.StepHandover || len(e.host.Merges()) != 0 {
		e.t.Fatalf("step %s, merges %+v, want a handover without a merge", e.step(), e.host.Merges())
	}
}

// mergeByHand merges pull request 12 as a person does.
func (e *reactEnv) mergeByHand() {
	e.t.Helper()
	if _, err := e.host.Merge(e.ctx, repo, 12, headA, "merge"); err != nil {
		e.t.Fatal(err)
	}
	e.react()
}

// Items run on every version, and none of them knows the reason: each hands
// over at once, without a session, a timer or another try.
func TestEveryVersionHandsOverAPullRequestThatChangesWorkflowFiles(t *testing.T) {
	t.Parallel()
	for _, f := range flow.Builtin().All() {
		if f.Name() != "default" {
			continue
		}
		t.Run(fmt.Sprintf("v%d", f.Version()), func(t *testing.T) {
			only, err := flow.NewRegistry(f)
			if err != nil {
				t.Fatal(err)
			}
			e := newReactEnv(t, ReactorOptions{Flows: only, CloseIssues: func(string) bool { return true }})
			e.leftToAPerson()
			if v := e.itemState(7).FlowVersion; v != f.Version() {
				t.Fatalf("the item runs on v%d", v)
			}
			if got := e.handovers(); !slices.Equal(got, []string{"the merge was refused: workflow_files: " + changesCI}) {
				t.Errorf("handovers %q", got)
			}
			if n := e.count(`SELECT count(*) FROM events WHERE type IN ($1, $2)`, flow.EventRepairSession, flow.EventMergeFailed); n != 0 {
				t.Errorf("%d repair sessions or failed merges, want none", n)
			}
			if n := e.count(`SELECT count(*) FROM events WHERE type = $1`, EventMergeRequested); n != 1 {
				t.Errorf("%d merges asked for, want one", n)
			}
			e.none()

			e.mergeByHand()
			step, closes := flow.StepMerged, []string{ref(7).String() + " #12"}
			if f.Version() < 3 {
				// Their handover is final; the issue is closed all the same.
				step = flow.StepHandover
			}
			if e.step() != step || !slices.Equal(e.closes(), closes) {
				t.Errorf("after the merge: step %s, closes %q; want %s, %q", e.step(), e.closes(), step, closes)
			}
			e.react()
			if got := e.closes(); !slices.Equal(got, closes) {
				t.Errorf("closes %q", got)
			}
			e.none()
		})
	}
}

func TestFilesThatCannotBeReadMergeNothingAndAreReadAgain(t *testing.T) {
	t.Parallel()
	e := newReactEnv(t, ReactorOptions{})
	review := e.toReview()
	e.host.FailFiles(errors.New("HTTP 502"))
	e.checks(events.ConclusionSuccess)
	e.approve(review, headA)
	if n := e.count(`SELECT count(*) FROM events WHERE type = $1 AND payload->>'error' = 'HTTP 502'`, flow.EventMergeFailed); n != 1 ||
		e.step() != flow.StepMerge || len(e.host.Merges()) != 0 {
		t.Fatalf("step %s, %d failures, merges %+v", e.step(), n, e.host.Merges())
	}
	e.host.FailFiles(nil)
	e.clock.Advance(flow.MergeRetryDelay)
	e.react()
	if e.step() != flow.StepMerged || len(e.host.Merges()) != 1 {
		t.Errorf("step %s, merges %+v", e.step(), e.host.Merges())
	}
}

func TestTheMergeAsksWhetherAPersonHasToDoIt(t *testing.T) {
	t.Parallel()
	host := &stubHost{reads: []events.PullState{open(headA, "success")}, person: changesCI}
	typ, o := merger{host: host}.merge(context.Background(), ref(7), approvedA)
	if typ != flow.EventMergeRefused || o.Reason != flow.RefusedWorkflowFiles || o.Error != changesCI || len(host.merged) != 0 {
		t.Errorf("merge = %s %+v, merged %q", typ, o, host.merged)
	}
	host = &stubHost{reads: []events.PullState{open(headA, "success")}, personErr: errors.New("HTTP 502")}
	typ, o = merger{host: host}.merge(context.Background(), ref(7), approvedA)
	if typ != flow.EventMergeFailed || o.Error != "HTTP 502" || len(host.merged) != 0 {
		t.Errorf("merge = %s %+v, merged %q", typ, o, host.merged)
	}
}

// What the merge of a person closes after a pull request was left to them.
func TestTheCloseAfterAPersonInAHandover(t *testing.T) {
	t.Parallel()
	t.Run("the setting is off", func(t *testing.T) {
		e := newReactEnv(t, ReactorOptions{})
		e.leftToAPerson()
		e.mergeByHand()
		if e.step() != flow.StepMerged || len(e.closes()) != 0 {
			t.Errorf("step %s, closes %q", e.step(), e.closes())
		}
	})
	t.Run("the issue was taken back", func(t *testing.T) {
		e, _ := closing(t)
		e.leftToAPerson()
		e.withdraw()
		e.react()
		e.mergeByHand()
		if e.step() != flow.StepMerged || len(e.closes()) != 0 {
			t.Errorf("step %s, closes %q", e.step(), e.closes())
		}
	})
	t.Run("the issue was taken back and accepted again", func(t *testing.T) {
		e, _ := closing(t)
		e.leftToAPerson()
		e.withdraw()
		e.react()
		if err := e.tracker.Accept(e.ctx, ref(7)); err != nil {
			t.Fatal(err)
		}
		e.react()
		e.mergeByHand()
		if got := e.closes(); !slices.Equal(got, []string{ref(7).String() + " #12"}) {
			t.Errorf("step %s, closes %q", e.step(), got)
		}
	})
	t.Run("another pull request of the item was merged", func(t *testing.T) {
		e, _ := closing(t)
		e.leftToAPerson()
		if err := e.host.Push(e.ctx, ref(7), 13, headB, "by-hand"); err != nil {
			t.Fatal(err)
		}
		if _, err := e.host.Merge(e.ctx, repo, 13, headB, "merge"); err != nil {
			t.Fatal(err)
		}
		e.react()
		if e.step() != flow.StepMerged || !slices.Equal(e.closes(), []string{ref(7).String() + " #13"}) {
			t.Errorf("step %s, closes %q", e.step(), e.closes())
		}
	})
	t.Run("the item was given back and its files are clean now", func(t *testing.T) {
		e, woken := closing(t)
		e.leftToAPerson()
		if err := e.host.NeedPerson(repo, 12, ""); err != nil {
			t.Fatal(err)
		}
		if err := e.resume("owner"); err != nil {
			t.Fatal(err)
		}
		e.react()
		e.approve(e.take(), headA)
		if e.step() != flow.StepMerged || len(e.closes()) != 1 || len(*woken) != 1 {
			t.Errorf("step %s, closes %q, woken %q; want one close", e.step(), e.closes(), *woken)
		}
		if n := e.count(`SELECT count(*) FROM events WHERE type = $1 AND key LIKE '%/close'`, events.TrackerWrite); n != 1 {
			t.Errorf("%d closes asked for, want one", n)
		}
	})
	t.Run("a close that failed is tried again", func(t *testing.T) {
		e, _ := closing(t)
		e.leftToAPerson()
		e.tracker.Fail(errors.New("GitHub is down"))
		e.mergeByHand()
		e.tracker.Fail(nil)
		e.clock.Advance(closeRetry)
		e.react()
		if got := e.closes(); len(got) != 1 || !strings.HasSuffix(got[0], "#12") {
			t.Errorf("closes %q", got)
		}
	})
}

const (
	ciFile    = ".github/workflows/ci.yml"
	otherFile = ".github/workflows/other.yml"
	elsewhere = "GravionLabs/sandbox"
)

func byAPerson(touches ...string) *flow.ProtectedMerge {
	return &flow.ProtectedMerge{Touches: touches, Released: true}
}

func TestWhatTheAcceptedTextReleasesOfWorkflowFiles(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		name     string
		repo     string
		files    []string
		accepted *flow.ProtectedMerge
		left     []string
	}{
		{"the file", elsewhere, []string{ciFile}, byAPerson(ciFile), nil},
		{"each file", elsewhere, []string{ciFile, otherFile}, byAPerson("main.go", otherFile, ciFile), nil},
		{"the folder", elsewhere, []string{ciFile, otherFile}, byAPerson(".github/workflows/"), nil},
		{"the folder without slash", elsewhere, []string{ciFile}, byAPerson(".github/workflows"), nil},
		{"one of two", elsewhere, []string{ciFile, otherFile}, byAPerson(ciFile), []string{otherFile}},
		{"a wider folder", elsewhere, []string{ciFile}, byAPerson(".github/"), []string{ciFile}},
		{"the repository as a whole", elsewhere, []string{ciFile}, byAPerson(".", "/", "./"), []string{ciFile}},
		{"a pattern", elsewhere, []string{ciFile}, byAPerson(".github/workflows/*", ".github/workflows/*.yml"), []string{ciFile}},
		{"a name that only starts like it", elsewhere, []string{ciFile}, byAPerson(".github/workflows/ci"), []string{ciFile}},
		// A renamed file is there with both names.
		{"renamed, both names", elsewhere, []string{otherFile, ciFile}, byAPerson(ciFile, otherFile), nil},
		{"renamed, the old name", elsewhere, []string{otherFile, ciFile}, byAPerson(ciFile), []string{otherFile}},
		{"renamed, the new name", elsewhere, []string{otherFile, ciFile}, byAPerson(otherFile), []string{ciFile}},
		{"renamed away, the old name", elsewhere, []string{"docs/ci.yml", ciFile}, byAPerson(ciFile), []string{"docs/ci.yml"}},
		{"renamed away, both", elsewhere, []string{"docs/ci.yml", ciFile}, byAPerson(ciFile, "docs/"), nil},
		{"no line", elsewhere, []string{ciFile}, byAPerson(), []string{ciFile}},
		{"no person released it", elsewhere, []string{ciFile}, &flow.ProtectedMerge{Touches: []string{ciFile}}, []string{ciFile}},
		{"nothing of the text", elsewhere, []string{ciFile}, nil, []string{ciFile}},
		{"the repository of partition", repo, []string{ciFile}, byAPerson(ciFile, ".github/workflows/"), []string{ciFile}},
		{"that repository in other case", strings.ToLower(repo), []string{ciFile}, byAPerson(ciFile), []string{ciFile}},
	} {
		if got := unreleasedWorkflows(c.repo, c.files, c.accepted); !slices.Equal(got, c.left) {
			t.Errorf("%s: left to a person %q, want %q", c.name, got, c.left)
		}
	}
}

func TestTheMergeOfWorkflowFiles(t *testing.T) {
	t.Parallel()
	const missing = "the app needs the permission Workflows: write"
	for _, c := range []struct {
		name     string
		repo     string
		host     stubHost
		accepted *flow.ProtectedMerge
		listed   []string
		typ      string
		reason   string
		says     []string
		merged   []string
	}{
		{name: "released", repo: elsewhere, host: stubHost{workflows: []string{ciFile}}, accepted: byAPerson(ciFile),
			typ: flow.EventMergeDone, merged: []string{headA + " squash with workflows"}},
		{name: "no workflow file", repo: elsewhere, accepted: byAPerson(ciFile), host: stubHost{noWorkflows: missing},
			typ: flow.EventMergeDone, merged: []string{headA + " squash"}},
		{name: "one is not named", repo: elsewhere, host: stubHost{workflows: []string{ciFile, otherFile}}, accepted: byAPerson(ciFile),
			typ: flow.EventMergeRefused, reason: flow.RefusedWorkflowFiles, says: []string{"changes `" + otherFile + "`;", "`Touches:` line", "can release them"}},
		{name: "the repository of partition", repo: repo, host: stubHost{workflows: []string{ciFile}}, accepted: byAPerson(ciFile),
			typ: flow.EventMergeRefused, reason: flow.RefusedWorkflowFiles, says: []string{"`" + ciFile + "`", "never merges them"}},
		{name: "the app lacks the right", repo: elsewhere, host: stubHost{workflows: []string{ciFile}, noWorkflows: missing}, accepted: byAPerson(ciFile),
			typ: flow.EventMergeRefused, reason: flow.RefusedWorkflowFiles, says: []string{missing}},
		{name: "the right cannot be read", repo: elsewhere, host: stubHost{workflows: []string{ciFile}, noWorkflowsErr: errors.New("HTTP 502")}, accepted: byAPerson(ciFile),
			typ: flow.EventMergeFailed, says: []string{"HTTP 502"}},
		{name: "a protected path of the configuration", repo: elsewhere, accepted: byAPerson(ciFile), listed: []string{"secret/"},
			host: stubHost{workflows: []string{ciFile}, files: []string{ciFile, "secret/key"}},
			typ:  flow.EventMergeRefused, reason: flow.RefusedProtectedPath, says: []string{"`secret/key`"}},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			host, m := c.host, approvedA
			host.reads = []events.PullState{open(headA, "success")}
			m.Protected, m.listed = c.accepted, c.listed
			typ, o := merger{host: &host}.merge(t.Context(), store.ItemRef{Repo: c.repo, Number: 7}, m)
			if typ != c.typ || o.Reason != c.reason || !slices.Equal(host.merged, c.merged) {
				t.Errorf("merge = %s %+v, merged %q", typ, o, host.merged)
			}
			for _, s := range c.says {
				if !strings.Contains(o.Error, s) {
					t.Errorf("%q lacks %q", o.Error, s)
				}
			}
		})
	}
}

// The review and the checks are needed for released workflow files too.
func TestReleasedWorkflowFilesNeedTheChecksAndTheApprovedHead(t *testing.T) {
	t.Parallel()
	for reason, state := range map[string]events.PullState{
		flow.RefusedChecksFailed: open(headA, events.ConclusionFailure), flow.RefusedHeadChanged: open(headB, "success"),
	} {
		host, m := &stubHost{reads: []events.PullState{state}, workflows: []string{ciFile}}, approvedA
		m.Protected = byAPerson(ciFile)
		typ, o := merger{host: host, log: slog.New(slog.DiscardHandler)}.merge(t.Context(), store.ItemRef{Repo: elsewhere, Number: 7}, m)
		if typ != flow.EventMergeRefused || o.Reason != reason || len(host.merged) != 0 {
			t.Errorf("merge = %s %+v, want %s", typ, o, reason)
		}
	}
}

// workflowBench is a bench of another repository than that of partition, whose
// accepted texts release ciFile.
func workflowBench(t *testing.T, size int) *trainBench {
	b := newTrainBench(t, size)
	b.repo, b.accepted = elsewhere, *byAPerson(ciFile)
	return b
}

func TestATrainHasTheRightForWorkflowFilesOnlyWithSuchAPullRequest(t *testing.T) {
	t.Parallel()
	b := workflowBench(t, 1)
	b.approved(7, 12, headA, ciFile)
	b.ask(7, 12, headA)
	b.settle()
	b.boarded(8, 13, headB)
	b.settle()
	b.wantMerged(12, 13)
	if got := b.host.WorkflowBuilds(); !slices.Equal(got, []bool{true, false}) {
		t.Errorf("builds with the right: %v", got)
	}
	if m := b.host.Merges(); !m[0].Workflows || m[1].Workflows {
		t.Errorf("merges %+v", m)
	}
}

func TestWithoutTheRightOnlyThePullRequestWithWorkflowFilesLeavesTheTrain(t *testing.T) {
	t.Parallel()
	const missing = "the app needs the permission Workflows: write"
	t.Run("before it gets on", func(t *testing.T) {
		t.Parallel()
		b := workflowBench(t, 1)
		b.host.LackWorkflows(missing)
		b.approved(7, 12, headA, ciFile)
		b.ask(7, 12, headA)
		b.boarded(8, 13, headB)
		b.settle()
		b.wantMerged(13)
		b.wantOutcomes(7, "refused workflow_files")
	})
	t.Run("while it is on", func(t *testing.T) {
		t.Parallel()
		b := workflowBench(t, 2)
		b.approved(7, 12, headA, ciFile)
		b.ask(7, 12, headA)
		b.check(b.pass())
		// The train is not full, so it is not built yet. It leaves with the
		// next one, without the pull request that may not be merged any more.
		b.wantBuilds(0)
		b.host.LackWorkflows(missing)
		b.boarded(8, 13, headB)
		b.settle()
		b.wantMerged(13)
		b.wantOutcomes(7, "refused workflow_files")
		if o := b.outcomes(7)[0]; !strings.Contains(o.Error, missing) {
			t.Errorf("outcome %+v", o)
		}
		b.wantNoBranches()
	})
}

func TestTheRepositoryCheckNamesTheRightForWorkflowFiles(t *testing.T) {
	t.Parallel()
	const name = "permission Workflows: write (merge of released workflow files)"
	f := newRepoFake()
	if got := state(t, f.list(checkedRepo), name); got.State != CheckNo || got.Required {
		t.Errorf("without the right: %+v", got)
	}
	f.installation.Permissions["workflows"] = "write"
	if got := state(t, f.list(checkedRepo), name); got.State != CheckYes {
		t.Errorf("with the right: %+v", got)
	}
	f.fail["installation"] = errors.New("HTTP 502")
	if got := state(t, f.list(checkedRepo), name); got.State != CheckUnknown {
		t.Errorf("not read: %+v", got)
	}
	own := checkedRepo
	own.Repo = repo
	if slices.ContainsFunc(newRepoFake().list(own), func(l RepositoryLine) bool { return l.Name == name }) {
		t.Error("the repository of partition is asked for the right")
	}
}
