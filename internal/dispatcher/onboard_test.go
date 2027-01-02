package dispatcher

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/GravionLabs/partition/internal/config"
	"github.com/GravionLabs/partition/internal/events"
	"github.com/GravionLabs/partition/internal/fake"
	"github.com/GravionLabs/partition/internal/flow"
	"github.com/GravionLabs/partition/internal/github"
	"github.com/GravionLabs/partition/internal/store"
)

var onboardLines = []string{lineFile, lineGate, lineLabel}

const (
	onboarded   = `{"number":31,"head_commit":"` + headA + `"}`
	onboardBody = "## Lines of the repository check\n- " + lineFile + ": added\n- " + lineGate + ": added\n- " +
		"The accept label  ready exists: a person creates it\n## Labels to create\n- ready\n" + gatePassedSection
	gatePassedSection = "## Result of the gate\n`scripts/verify.sh`: passed\n"
)

func (e *reactEnv) startOnboard(cause string, allow bool) (store.ItemRef, error) {
	ref, _, err := StartTask(e.ctx, e.store, flow.Builtin(), TaskRequest{
		Kind: flow.KindOnboard, Repo: repo, Cause: cause, Lines: onboardLines, Input: "- " + lineFile,
		AllowCost: allow, Now: e.clock.Now,
	})
	return ref, err
}

// onboard runs an onboard task whose session opens the pull request the fake
// code host holds as text, and returns what task show prints.
func (e *reactEnv) onboard(text events.PullText) (store.ItemRef, string) {
	e.t.Helper()
	ref, err := e.startOnboard("", false)
	if err != nil {
		e.t.Fatal(err)
	}
	e.react()
	job := e.take()
	if s := job.Session; s.Role != flow.KindOnboard || s.Ref != "agent/"+ref.Name() || s.Base != "main" ||
		s.ResultSchema != "pull_request" || s.Tier != "strong" || !strings.Contains(s.Prompt, lineFile) || strings.Contains(s.Prompt, "{input}") {
		e.t.Errorf("claimed %+v", s)
	}
	if text.Branch == "" {
		text.Branch = job.Session.Ref
	}
	e.host.OpenPull(repo, 31, text)
	e.finish(job, onboarded)
	e.react()
	e.react()
	var out bytes.Buffer
	if err := ShowTask(e.ctx, e.store, ref, &out); err != nil {
		e.t.Fatal(err)
	}
	return ref, out.String()
}

func TestAnOnboardTaskOpensOnePullRequestThatNoFlowReviewsOrMerges(t *testing.T) {
	t.Parallel()
	e := newReactEnv(t, ReactorOptions{TaskPolicy: configured})
	ref, out := e.onboard(events.PullText{Base: "main", Title: "chore: onboard", Body: onboardBody,
		Commits: []string{"chore: add the gate"}})
	if got := e.task(ref); got.Step != flow.StepDone {
		t.Fatalf("step %s: %s", got.Step, e.reason(ref))
	}
	for _, want := range []string{"Pull request: #31", "the gate passed in the session", "names each line, reports the gate and has no closing keyword"} {
		if !strings.Contains(out, want) {
			t.Errorf("no %q in: %s", want, out)
		}
	}
	// No review, no merge and no write follows, whatever the pull request does.
	if err := e.host.Push(e.ctx, ref, 31, headA, "agent/"+ref.Name()); err != nil {
		t.Fatal(err)
	}
	if err := e.host.Checks(e.ctx, repo, 31, events.ConclusionSuccess); err != nil {
		t.Fatal(err)
	}
	e.react()
	e.react()
	e.none()
	if n := e.count(`SELECT count(*) FROM events WHERE type IN ('tracker.write', 'item.merge_requested', 'item.pull_read_requested')`); n != 0 || len(e.host.Merges()) != 0 {
		t.Errorf("%d writes, merges %+v", n, e.host.Merges())
	}
	if n := e.events(EventOnboardChecked); n != 1 {
		t.Errorf("checked %d times", n)
	}
}

func TestAnOnboardTaskRunsOncePerRepositoryAtATime(t *testing.T) {
	t.Parallel()
	e := newReactEnv(t, ReactorOptions{TaskPolicy: configured})
	first, err := e.startOnboard("", false)
	if err != nil {
		t.Fatal(err)
	}
	if again, err := e.startOnboard("", false); err != nil || again != first {
		t.Errorf("a second start: %s, %v", again, err)
	}
}

func TestAPullRequestOfAnOnboardTaskThatIsNotAsAsked(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]struct {
		text events.PullText
		want string
	}{
		"a line is left out": {events.PullText{Base: "main", Body: strings.ReplaceAll(onboardBody, lineGate, "the gate")},
			"does not name the line: " + lineGate},
		"no result of the gate": {events.PullText{Base: "main", Body: strings.ReplaceAll(onboardBody, gatePassedSection, "")},
			`no heading "Result of the gate"`},
		"keyword in the body":  {events.PullText{Base: "main", Body: onboardBody + "Closes #4"}, "closing keyword"},
		"keyword in the title": {events.PullText{Base: "main", Body: onboardBody, Title: "fix: o/r#4"}, "closing keyword"},
		"keyword in a commit":  {events.PullText{Base: "main", Body: onboardBody, Commits: []string{"resolves https://github.com/o/r/issues/4"}}, "closing keyword"},
		"another base":         {events.PullText{Base: "release", Body: onboardBody}, "it is not from agent/"},
		"another branch":       {events.PullText{Base: "main", Branch: "agent/other", Body: onboardBody}, "it is not from agent/"},
	} {
		t.Run(name, func(t *testing.T) {
			e := newReactEnv(t, ReactorOptions{TaskPolicy: configured})
			if _, out := e.onboard(c.text); !strings.Contains(out, "Look at this before you merge") || !strings.Contains(out, c.want) {
				t.Errorf("no %q in: %s", c.want, out)
			}
		})
	}
}

// A gate that fails does not keep the task from its pull request: the body
// names it as failed and shows the end of its output.
func TestAnOnboardPullRequestWithAGateThatFails(t *testing.T) {
	t.Parallel()
	body := strings.ReplaceAll(onboardBody, gatePassedSection,
		"## Result of the gate\n`scripts/verify.sh`: failed (exit status 1)\n```\n--- FAIL: TestX\n```\n")
	e := newReactEnv(t, ReactorOptions{TaskPolicy: configured})
	ref, out := e.onboard(events.PullText{Base: "main", Body: body})
	if got := e.task(ref); got.Step != flow.StepDone {
		t.Fatalf("step %s: %s", got.Step, e.reason(ref))
	}
	for _, want := range []string{"Pull request: #31", "the gate failed in the session", "has no closing keyword"} {
		if !strings.Contains(out, want) {
			t.Errorf("no %q in: %s", want, out)
		}
	}
	if strings.Contains(out, "Look at this") {
		t.Errorf("a gate that fails is not a fault of the pull request: %s", out)
	}
}

// failingPulls fails the first reads of a pull request.
type failingPulls struct {
	*fake.CodeHost
	fails *int
}

func (f failingPulls) PullText(ctx context.Context, repo string, number int) (events.PullText, error) {
	if *f.fails > 0 {
		*f.fails--
		return events.PullText{}, errors.New("no answer")
	}
	return f.CodeHost.PullText(ctx, repo, number)
}

func TestAFailedReadOfTheOnboardPullRequestIsTriedAgain(t *testing.T) {
	t.Parallel()
	fails := 1
	host := &failingPulls{fails: &fails}
	e := newRoutineEnv(t, ReactorOptions{TaskPolicy: configured}, RoutineOptions{Onboard: host})
	host.CodeHost = e.host
	ref, err := e.startOnboard("", false)
	if err != nil {
		t.Fatal(err)
	}
	e.react()
	job := e.take()
	e.host.OpenPull(repo, 31, events.PullText{Base: "main", Branch: job.Session.Ref, Body: onboardBody})
	e.finish(job, onboarded)
	if err := e.reactor.ProcessAll(e.ctx); err != nil {
		t.Fatal(err)
	}
	if err := e.reactor.ProcessAll(e.ctx); err == nil || !strings.Contains(err.Error(), ref.String()) {
		t.Fatalf("the read did not fail: %v", err)
	}
	e.react()
	if n := e.events(EventOnboardChecked); n != 0 {
		t.Fatalf("checked at once: %d", n)
	}
	e.clock.Advance(time.Hour)
	e.react()
	if n := e.events(EventOnboardChecked); n != 1 {
		t.Errorf("checked %d times", n)
	}
}

func TestTheCostLimitsOfAnOnboardTask(t *testing.T) {
	t.Parallel()
	e := newReactEnv(t, ReactorOptions{TaskPolicy: configured})
	run := func(cause string, allow bool, usd float64) error {
		t.Helper()
		if _, err := e.startOnboard(cause, allow); err != nil {
			return err
		}
		e.react()
		job := e.take()
		e.host.OpenPull(repo, 31, events.PullText{Base: "main", Branch: job.Session.Ref, Body: onboardBody})
		e.finishCosting(job, onboarded, usd)
		e.react()
		return nil
	}
	refused := func(err error, want string) {
		t.Helper()
		if err == nil || !strings.Contains(err.Error(), want) || !strings.Contains(err.Error(), "--allow-cost") {
			t.Errorf("%v, want %q", err, want)
		}
	}
	if err := run("a", false, 6); err != nil {
		t.Fatal(err)
	}
	refused(run("b", false, 1), "more than $5.00 a run")
	if err := run("c", true, 16); err != nil {
		t.Fatal(err)
	}
	refused(run("d", false, 1), "of the last 7 days cost $22.00, more than $20.00")
}

func TestPlanOnboardAnswersTheLinesAFileCanAnswer(t *testing.T) {
	t.Parallel()
	plan := func(f *repoFake) (OnboardPlan, error) {
		return PlanOnboard(context.Background(), RepositoryCheck{
			Settings: &config.File{Repos: []config.Repo{checkedRepo}}, Repo: checkedRepo, GitHub: f,
		})
	}
	f := newRepoFake()
	f.files = map[string]string{}
	f.labels = []string{"agent:handover"}
	got, err := plan(f)
	if err != nil {
		t.Fatal(err)
	}
	want := []string{lineFile, lineGate, lineLabel, lineAccepted, lineWritten}
	if !slices.Equal(got.Lines, want) {
		t.Errorf("lines %q", got.Lines)
	}
	for _, text := range append(want, "create the label ready", "missing: partition:proposal") {
		if !strings.Contains(got.Input, text) {
			t.Errorf("no %q in: %s", text, got.Input)
		}
	}
	// Only the gate is missing.
	f = newRepoFake()
	f.files["AGENTS.md"] = "Nothing to run.\n"
	f.labels = append(f.labels, config.DefaultAcceptedLabel)
	if got, err = plan(f); err != nil || !slices.Equal(got.Lines, []string{lineGate}) {
		t.Errorf("lines %q, %v", got.Lines, err)
	}
	// Labels alone make no pull request.
	f = newRepoFake()
	f.labels = nil
	if got, err = plan(f); err != nil || len(got.Lines) != 0 || len(got.Labels) != 3 {
		t.Errorf("plan %+v, %v", got, err)
	}
	for name, broken := range map[string]func(*repoFake){
		lineBase:  func(f *repoFake) { f.fail["base"] = github.ErrNotFound },
		lineLabel: func(f *repoFake) { f.fail["labels"] = errors.New("boom") },
		lineFile:  func(f *repoFake) { f.fail["AGENTS.md"] = errors.New("boom") },
	} {
		f = newRepoFake()
		broken(f)
		if _, err := plan(f); err == nil || !strings.Contains(err.Error(), name) {
			t.Errorf("%s: %v", name, err)
		}
	}
}

// missingPulls knows no pull request.
type missingPulls struct{}

func (missingPulls) PullText(context.Context, string, int) (events.PullText, error) {
	return events.PullText{}, fmt.Errorf("read: %w", github.ErrNotFound)
}

func TestAnOnboardPullRequestThatIsNotThereIsSaidOnce(t *testing.T) {
	t.Parallel()
	e := newRoutineEnv(t, ReactorOptions{TaskPolicy: configured}, RoutineOptions{Onboard: missingPulls{}})
	if _, out := e.onboard(events.PullText{}); !strings.Contains(out, "there is no such pull request") {
		t.Errorf("%s", out)
	}
}
