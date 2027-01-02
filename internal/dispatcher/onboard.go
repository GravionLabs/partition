// The task of the kind flow.KindOnboard: what its session is told of the
// repository check, the limits of its cost, and the look at the pull request it
// opened (docs/flow.md, "Onboarding a repository").

package dispatcher

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/GravionLabs/partition/internal/events"
	"github.com/GravionLabs/partition/internal/flow"
	"github.com/GravionLabs/partition/internal/github"
	"github.com/GravionLabs/partition/internal/store"
)

const (
	// EventOnboardChecked records what the pull request of a done onboard task
	// lacks or may not hold.
	EventOnboardChecked = "onboard.checked"
)

const keyOnboardChecked = "onboard-checked/"

// OnboardPlan is what an onboard task of a repository is started with.
type OnboardPlan struct {
	// Lines are the names of the lines of the check the pull request has to
	// name; none when no file of the repository is missing.
	Lines []string
	// Input is what the prompt says at {input}.
	Input string
	// Labels are the lines about missing labels, for a person when no task is
	// started for them.
	Labels []RepositoryLine
}

// PlanOnboard reads what of the repository check a pull request can answer:
// AGENTS.md and its gate, and, in its body, the labels to create. A task is
// due only when a file is missing, since labels alone make no pull request. A
// line that could not be read is an error, as the check cannot say then what
// is missing.
func PlanOnboard(ctx context.Context, check RepositoryCheck) (OnboardPlan, error) {
	l := &repositoryList{RepositoryCheck: check, ctx: ctx}
	head, why := l.base()
	if why != "" {
		return OnboardPlan{}, fmt.Errorf("the line %q is %s: %s", l.lines[0].Name, l.lines[0].State, l.lines[0].Reason)
	}
	// How many lines the labels have depends on the switches of the repository.
	before := len(l.lines)
	l.labels()
	after := len(l.lines)
	l.agents(head, "")
	labels, file, gate := l.lines[before:after], l.lines[after], l.lines[after+1]
	for _, line := range slices.Concat(labels, []RepositoryLine{file}) {
		if line.State == CheckUnknown {
			return OnboardPlan{}, fmt.Errorf("the line %q is unknown: %s", line.Name, line.Reason)
		}
	}
	var plan OnboardPlan
	for _, line := range labels {
		if line.State != CheckYes {
			plan.Labels = append(plan.Labels, line)
		}
	}
	if file.State == CheckYes && gate.State == CheckYes {
		return plan, nil
	}
	var b strings.Builder
	b.WriteString("The lines of partition repo check that the pull request answers:\n")
	for _, line := range append([]RepositoryLine{file, gate}, labels...) {
		if line.State == CheckYes {
			continue
		}
		plan.Lines = append(plan.Lines, line.Name)
		fmt.Fprintf(&b, "- %s: %s (%s). To do: %s\n", line.Name, line.State, clean(line.Reason), clean(line.Do))
	}
	plan.Input = b.String()
	return plan, nil
}

// onboardLimits refuses the start of an onboard task after a cost limit was
// passed, unless a person allows it.
func onboardLimits(s *store.Store, allowCost bool, now time.Time) func(context.Context, store.Tx, string) error {
	return func(ctx context.Context, tx store.Tx, repo string) error {
		if allowCost {
			return nil
		}
		runs, week, err := taskRuns(ctx, s, tx, repo, flow.KindOnboard, now)
		if err != nil {
			return err
		}
		return costPassed(ctx, s, flow.KindOnboard, runs, week)
	}
}

// OnboardHost reads the pull request of an onboard task. It writes nothing.
type OnboardHost interface {
	PullText(ctx context.Context, repo string, number int) (events.PullText, error)
}

// closingWord matches a keyword by which GitHub closes an issue on a merge.
var closingWord = regexp.MustCompile(`(?i)\b(close[sd]?|fix(es|ed)?|resolve[sd]?)\b\s*:?\s+(([\w.-]+/[\w.-]+)?#\d+|GH-\d+|https://github\.com/[\w.-]+/[\w.-]+/issues/\d+)`)

// onboardProblems says what the pull request lacks of what the task asked
// for, or holds that it may not.
func onboardProblems(p events.PullText, branch, base string, lines []string) []string {
	var problems []string
	if p.Branch != branch || p.Base != base {
		problems = append(problems, "it is not from "+branch+" into "+base)
	}
	body := strings.ToLower(strings.Join(strings.Fields(p.Body), " "))
	for _, line := range lines {
		if !strings.Contains(body, strings.ToLower(strings.Join(strings.Fields(line), " "))) {
			problems = append(problems, "its body does not name the line: "+line)
		}
	}
	if slices.ContainsFunc(append([]string{p.Title, p.Body}, p.Commits...), closingWord.MatchString) {
		problems = append(problems, "it has a closing keyword: a merge would close an issue")
	}
	return problems
}

type onboardChecked struct {
	Pull int `json:"pull"`
	// Gate is what the body says of the gate: gatePassed, gateFailed or
	// nothing.
	Gate     string   `json:"gate,omitempty"`
	Problems []string `json:"problems,omitempty"`
}

// onboardStore is what the look at these pull requests needs of the store.
type onboardStore interface {
	appendStore
	// UncheckedTasks returns the tasks of a flow in the step without an event
	// whose key has the prefix.
	UncheckedTasks(ctx context.Context, flowName, requested, step, keyPrefix string) ([]store.UncheckedTask, error)
	GetItem(ctx context.Context, ref store.ItemRef) (store.Item, error)
	EventsAfter(ctx context.Context, item store.ItemRef, position int64) ([]store.Event, error)
}

// onboardChecks looks at the pull requests of the done onboard tasks.
type onboardChecks struct {
	store onboardStore
	// host is nil while the dispatcher does not read GitHub.
	host  OnboardHost
	log   *slog.Logger
	calls callRetries
}

func (r onboardChecks) routine(every time.Duration) routine {
	return routine{name: "onboard", every: every, onEvent: true, run: r.run}
}

// run looks once at the pull request of each onboard task that is
// done. It changes nothing on GitHub: what is wrong is in the log and in
// partition task show, for the person who merges. A read that fails is tried
// again, ever more rarely.
func (r onboardChecks) run(ctx context.Context) error {
	if r.host == nil {
		return nil
	}
	tasks, err := r.store.UncheckedTasks(ctx, flow.KindOnboard, flow.EventTaskRequested, flow.StepDone, keyOnboardChecked)
	if err != nil {
		return err
	}
	var failed error
	for _, t := range tasks {
		key := keyOnboardChecked + t.Ref.String()
		if r.calls.waits(key) {
			continue
		}
		err := r.check(ctx, t, key)
		r.calls.tried(key, err)
		if err != nil {
			failed = errors.Join(failed, fmt.Errorf("the pull request of %s: %w", t.Ref, err))
		}
	}
	return failed
}

func (r onboardChecks) check(ctx context.Context, task store.UncheckedTask, key string) error {
	ref := task.Ref
	var request flow.TaskRequest
	if err := json.Unmarshal(task.Request, &request); err != nil {
		return fmt.Errorf("the request: %w", err)
	}
	item, err := r.store.GetItem(ctx, ref)
	if err != nil {
		return err
	}
	var policy flow.Policy
	if err := json.Unmarshal(item.Policy, &policy); err != nil {
		return err
	}
	all, err := r.store.EventsAfter(ctx, ref, 0)
	if err != nil {
		return err
	}
	var number int
	for _, ev := range all {
		var p struct {
			Outcome string `json:"outcome"`
			Result  struct {
				Number int `json:"number"`
			} `json:"result"`
		}
		if ev.Type == store.EventJobResult && ev.Source == store.SourceDispatcher &&
			json.Unmarshal(ev.Payload, &p) == nil && p.Outcome == "succeeded" {
			number = p.Result.Number
		}
	}
	checked := onboardChecked{Pull: number}
	switch text, err := r.host.PullText(ctx, ref.Repo, number); {
	case errors.Is(err, github.ErrNotFound):
		// Asking again would not find it either.
		checked.Problems = []string{"there is no such pull request"}
	case err != nil:
		return err
	default:
		var gate []string
		checked.Gate, gate = gateReport(text.Body)
		checked.Problems = append(onboardProblems(text, "agent/"+ref.Name(), policy.Base, request.Lines), gate...)
	}
	if len(checked.Problems) > 0 {
		r.log.Warn("the pull request of an onboard task is not as asked", "item", ref.String(), "pull", number,
			"problems", strings.Join(checked.Problems, "; "))
	}
	payload, err := json.Marshal(checked)
	if err != nil {
		return err
	}
	_, _, err = r.store.AppendEvent(ctx, store.NewEvent{
		Source: store.SourceDispatcher, Key: key, Type: EventOnboardChecked, Item: &ref, Payload: payload,
	})
	return err
}

// showOnboard writes the pull request of a done onboard task and what the
// check of it found.
func showOnboard(b io.Writer, step string, result json.RawMessage, checked *onboardChecked) {
	var r struct {
		Number int `json:"number"`
	}
	if step != flow.StepDone || json.Unmarshal(result, &r) != nil {
		return
	}
	fmt.Fprintf(b, "Pull request: #%s\n", strconv.Itoa(r.Number))
	if checked != nil {
		switch checked.Gate {
		case gatePassed:
			fmt.Fprintln(b, "Its body says that the gate passed in the session.")
		case gateFailed:
			fmt.Fprintln(b, "Its body says that the gate failed in the session.")
		}
	}
	switch {
	case checked == nil:
		fmt.Fprintln(b, "The dispatcher has not checked it yet.")
	case len(checked.Problems) == 0:
		fmt.Fprintln(b, "It names each line, reports the gate and has no closing keyword.")
	default:
		fmt.Fprintln(b, "Look at this before you merge:")
		for _, p := range checked.Problems {
			fmt.Fprintf(b, "- %s\n", oneLine(p))
		}
	}
}
