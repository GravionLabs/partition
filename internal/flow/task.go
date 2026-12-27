package flow

import (
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/GravionLabs/partition/internal/protocol"
)

// A task is a session that delivers no issue (ADR 0006). Its flow is named
// after its kind, asks for one session at a time and ends in one of the final
// steps. Its flow writes to no tracker or code host, and only that of KindSync,
// from its v2 on, merges (see Sync).

// Kinds of tasks.
const (
	// KindAnswer asks the session for one line about the repository.
	KindAnswer = "answer"
	// KindRedBase looks for the cause of a base that turned red and writes
	// a bug issue about it.
	KindRedBase = "red-base"
	// KindPlan compares the text of an issue with the code of the base and
	// proposes a better one in a comment (#154).
	KindPlan = "plan"
	// KindAcceptance tries out the merged result at the head of the base and
	// reports the faults as bug issues. Only a person starts it.
	KindAcceptance = "acceptance"
	// KindObserve looks at a period of the work and returns a report of what
	// went wrong or cost too much (ADR 0009). It writes nothing. Only a person
	// starts it.
	KindObserve = "observe"
	// KindCandidate tries the candidate of a release and returns a report
	// (ADR 0008). It writes nothing. Only a release starts it.
	KindCandidate = "candidate"
	// KindReleaseCheck tries what a release published and reports for each
	// point of the instructions of the repository whether it holds. It writes
	// nothing. Only a release starts it.
	KindReleaseCheck = "release-check"
	// KindLearn looks at the findings of the reviews of a period and returns
	// rules that would keep them from coming back. It writes nothing; the
	// dispatcher writes them as proposals. Only a person starts it.
	KindLearn = "learn"
	// KindSync merges the default branch into a new branch from the release
	// branch of a release pull request that conflicts, and opens a pull request
	// into the release branch (#447). Only the dispatcher starts it.
	KindSync = "sync"
	// KindProjectReview reviews a repository as a project and returns a report
	// that a second session checks (see ProjectReview). Its sessions write
	// nothing; the dispatcher may write proposals from the report.
	// Only a person starts it.
	KindProjectReview = "project-review"
	// KindBreakdown breaks a Feature down into proposed issues that a second
	// session checks (see Breakdown). It writes nothing. Only a person starts
	// it.
	KindBreakdown = "breakdown"
	// KindRefine compares one issue with the code of the base and returns a
	// version of its text as a protocol.Refinement. It writes nothing. Only a
	// person starts it.
	KindRefine = "refine"
	// KindRefineAnswers works the answers of a person into the texts of a
	// refine run and returns a protocol.RefinementAnswers. It writes nothing.
	// Only the dispatcher starts it.
	KindRefineAnswers = "refine-answers"
	// KindOnboard opens one pull request with what a repository lacks to be
	// delivered: a gate script and an AGENTS.md. It merges nothing, and no
	// flow reviews the pull request. Only a person starts it.
	KindOnboard = "onboard"
	// KindTriage sorts one issue of a person without write access into the
	// fields of a protocol.Triage (ADR 0021, see Triage). Its session has no
	// tool. It writes nothing. Only a person starts it.
	KindTriage = "triage"
)

// The default limits of the known cost of the sessions of KindObserve, past
// which no further task of it starts in a repository until a person allows one.
const (
	DefaultObserveRunCostUSD  = 5.0
	DefaultObserveWeekCostUSD = 20.0
	// The limits of KindLearn are those of KindObserve.
	DefaultLearnRunCostUSD  = DefaultObserveRunCostUSD
	DefaultLearnWeekCostUSD = DefaultObserveWeekCostUSD
	// As are those of KindOnboard.
	DefaultOnboardRunCostUSD  = DefaultObserveRunCostUSD
	DefaultOnboardWeekCostUSD = DefaultObserveWeekCostUSD
)

// The same of KindProjectReview, whose sessions cost more.
const (
	DefaultProjectReviewRunCostUSD  = 25.0
	DefaultProjectReviewWeekCostUSD = 100.0
)

// MaxReportEntries bounds the entries of the report of an observe task.
const MaxReportEntries = 3

// MaxRuleProposals bounds the issues written for one learn task.
const MaxRuleProposals = 5

// The limits of KindBreakdown are those of KindProjectReview: it too reads the
// code with two sessions.
const (
	DefaultBreakdownRunCostUSD  = DefaultProjectReviewRunCostUSD
	DefaultBreakdownWeekCostUSD = DefaultProjectReviewWeekCostUSD
)

// The limits of the session of KindTriage, and the most a setting may name.
const (
	DefaultTriageCostUSD = 0.25
	DefaultTriageSeconds = 5 * 60
	MaxTriageCostUSD     = 1000
	MaxTriageSeconds     = 24 * 60 * 60
)

// DefaultProjectReviewBudget is the budget of KindProjectReview: its two
// sessions, the one way back with two more, and one for a lost lease.
const DefaultProjectReviewBudget = 5

// Steps of a task flow besides StepNew.
const (
	StepRunning = "running"
	StepDone    = "done"
	StepFailed  = "failed"
	StepDropped = "dropped"
)

// Event types of a task, all written by the dispatcher.
const (
	// EventTaskRequested starts a task; its payload is a TaskRequest.
	EventTaskRequested = "task.requested"
	// EventTaskDropped takes back a task no worker has taken yet.
	EventTaskDropped = "task.dropped"
	// EventTaskDismissed says that a person dismissed a failed task: it asks
	// nothing of anyone anymore. Its payload is a Dismissed. No flow takes it.
	EventTaskDismissed = "task.dismissed"
)

const (
	// DefaultTaskBudget is the number of sessions of a task that count.
	DefaultTaskBudget = 3
	// PriorityTask is that of a session of a task, the last one.
	PriorityTask = PriorityLast
)

// TaskSteps returns the final steps of a task.
func TaskSteps() []string { return []string{StepDone, StepFailed, StepDropped} }

// ErrRepoNotConfigured says that no configuration names the repository of a
// task. Its flow gets a policy without a user and ends it as failed.
var ErrRepoNotConfigured = errors.New("flow: the repository is not configured")

// TaskRequest is the payload of EventTaskRequested.
type TaskRequest struct {
	Kind  string `json:"kind"`
	Cause string `json:"cause"`
	// Input is what the prompt says at {input}.
	Input string `json:"input,omitempty"`
	// Needs are the tags a worker must have.
	Needs []string `json:"needs,omitempty"`
	// Ref is the commit the session starts at; empty is the head of the base.
	// Of KindSync it is the new branch of the session.
	Ref string `json:"ref,omitempty"`
	// Base replaces the base of the repository: of KindSync the release branch.
	Base string `json:"base,omitempty"`
	// Limit is, of KindSync, the number of sessions left of the conflict
	// budget; zero sets none.
	Limit int `json:"limit,omitempty"`
	// Given is, of KindCandidate, the items and criteria the session was given.
	Given []GivenItem `json:"given,omitempty"`
	// Answers is, of KindRefineAnswers, what the result is held to.
	Answers *protocol.AnswerScope `json:"answers,omitempty"`
	// Lines is, of KindOnboard, the lines of the repository check that the
	// pull request has to name.
	Lines []string `json:"lines,omitempty"`
	// Offered is, of KindTriage, the numbers of the issues the input names,
	// the only ones its result may give as duplicates.
	Offered []int `json:"offered,omitempty"`
}

// Dismissed is the payload of EventTaskDismissed.
type Dismissed struct {
	By  string `json:"by"`
	Via string `json:"via,omitempty"`
}

// TaskFlow marks a flow of a task. No route gives it to an issue.
type TaskFlow interface {
	Flow
	// TaskKind is the kind of the tasks it decides.
	TaskKind() string
}

// IsTask reports whether a flow is one of a task.
func IsTask(f Flow) bool {
	_, ok := f.(TaskFlow)
	return ok
}

// Task is the flow of a kind of task, v1: one session with the role named
// after the kind, whose verdict, for KindObserve its report, ends the task. A session that failed ends it
// as failed, since it may have written already. A lost lease runs it again
// within the budget, a cancelled session without counting, at most
// MaxCancelled times in a row.
type Task struct{ Kind string }

type taskState struct {
	Job       *Job `json:"job,omitempty"`
	Cancelled int  `json:"cancelled,omitempty"`
	// Dropping says that the task was taken back; a session that runs may
	// still finish, but none is started again.
	Dropping bool `json:"dropping,omitempty"`
	// Limit is TaskRequest.Limit.
	Limit int `json:"limit,omitempty"`
	// Answers is TaskRequest.Answers.
	Answers *protocol.AnswerScope `json:"answers,omitempty"`

	// Only Sync sets the fields below. Sync is what its merge merges, Pull and
	// Head the pull request of the session and its commit.
	Sync *SyncMerge `json:"sync,omitempty"`
	Pull int        `json:"pull,omitempty"`
	Head string     `json:"head,omitempty"`
	// Lost counts the lost leases of the review, Failures the failed merge
	// calls in a row.
	Lost     int `json:"lost,omitempty"`
	Failures int `json:"failures,omitempty"`
	// Request is the position of the event that asked for the merge in flight,
	// RetryAt when it is asked for again, Deadline the end of the wait for the
	// checks and Expired that it has passed.
	Request       int64     `json:"request,omitempty"`
	RetryAt       time.Time `json:"retry_at,omitzero"`
	Deadline      time.Time `json:"deadline,omitzero"`
	Expired       bool      `json:"expired,omitempty"`
	PausedSeconds int64     `json:"paused_seconds,omitempty"`
}

// budget is that of the policy, or the lower limit of the request.
func (s taskState) budget(policy Policy) int {
	if s.Limit > 0 {
		return min(s.Limit, policy.Budget)
	}
	return policy.Budget
}

// Name implements Flow.
func (t Task) Name() string { return t.Kind }

// Version implements Flow.
func (Task) Version() int { return 1 }

// TaskKind implements TaskFlow.
func (t Task) TaskKind() string { return t.Kind }

// resultSchema is the shape of the result of the session.
func (t Task) resultSchema() string {
	switch t.Kind {
	case KindObserve:
		return resultReport
	case KindCandidate:
		return protocol.ResultCandidateReport
	case KindReleaseCheck:
		return protocol.ResultReleasePoints
	case KindLearn:
		return protocol.ResultProposals
	case KindSync, KindOnboard:
		return resultPullRequest
	case KindRefine:
		return protocol.ResultRefinement
	case KindRefineAnswers:
		return protocol.ResultRefineAnswers
	}
	return resultVerdict
}

// Roles implements Flow.
func (t Task) Roles() []string { return []string{t.Kind} }

// Subscribes implements Flow.
func (Task) Subscribes() []string {
	return []string{EventTaskRequested, EventJobResult, EventJobLeaseLost, EventTaskDropped, EventJobDropped}
}

// Decide implements Flow.
func (t Task) Decide(item Item, ev Event, policy Policy) Decision {
	stay := Decision{Step: item.Step}
	// Only the dispatcher says anything about a task.
	if ev.Source != SourceDispatcher || (item.Step != StepNew && item.Step != StepRunning) {
		return stay
	}
	var st taskState
	if len(item.State) > 0 {
		if err := json.Unmarshal(item.State, &st); err != nil {
			return t.end(item, ev, st, StepFailed, "the state of the task cannot be read: "+err.Error())
		}
	}
	if item.Step == StepNew {
		if ev.Type != EventTaskRequested {
			return stay
		}
		return t.begin(item, ev, policy)
	}
	if st.Job == nil {
		return stay
	}
	switch ev.Type {
	case EventTaskDropped:
		st.Dropping = true
		d := t.to(item, ev, st, StepRunning)
		d.Actions = []Action{{Kind: ActionDropJob}}
		return d
	case EventJobDropped:
		if !st.Dropping {
			return stay
		}
		return t.end(item, ev, st, StepDropped, "")
	case EventJobLeaseLost:
		switch {
		case st.Dropping:
			return t.end(item, ev, st, StepDropped, "")
		case item.SessionsUsed >= st.budget(policy):
			return t.end(item, ev, st, StepFailed,
				fmt.Sprintf("the budget of %d sessions is used; last: the lease of the session was lost", st.budget(policy)))
		}
		job := *st.Job
		job.Counted = true
		return t.to(item, ev, st, StepRunning, job)
	case EventJobResult:
		return t.result(item, ev, st)
	}
	return stay
}

// begin asks for the session of a new task.
func (t Task) begin(item Item, ev Event, policy Policy) Decision {
	var request TaskRequest
	if err := json.Unmarshal(ev.Payload, &request); err != nil {
		return t.end(item, ev, taskState{}, StepFailed, "the request of the task cannot be read")
	}
	if policy.User == "" {
		return t.end(item, ev, taskState{}, StepFailed, "the repository "+item.Repo+" is not configured")
	}
	prompt := policy.Prompt(t.Kind)
	if prompt == "" {
		return t.end(item, ev, taskState{}, StepFailed, "the policy has no prompt for "+t.Kind)
	}
	name := "task-" + strconv.Itoa(item.Number)
	base, branch := policy.Base, "agent/"+name
	if t.Kind == KindRefineAnswers && request.Answers == nil {
		return t.end(item, ev, taskState{}, StepFailed, "only an answer in a collecting issue starts this task")
	}
	if t.Kind == KindOnboard && len(request.Lines) == 0 {
		return t.end(item, ev, taskState{}, StepFailed, "the request names no line of the repository check")
	}
	if t.Kind == KindSync {
		if request.Base == "" || request.Ref == "" {
			return t.end(item, ev, taskState{}, StepFailed, "only a conflict of a release pull request starts this task")
		}
		base, branch = request.Base, request.Ref
	}
	job := Job{
		Role: t.Kind, PromptVersion: policy.PromptVersions[t.Kind],
		Prompt: strings.NewReplacer("{repo}", item.Repo, "{item}", name, "{base}", base, "{ref}", branch, "{input}", request.Input).
			Replace(prompt),
		// Origin has no such branch, so the worktree starts at the head of the
		// base without touching the local base branch.
		Ref: branch, Base: base,
		Tier: policy.Tier, Harness: policy.Harness, ResultSchema: t.resultSchema(),
		RequiredTags: request.Needs, User: policy.User, Counted: true, Priority: PriorityTask,
	}
	if request.Ref != "" {
		job.Ref = request.Ref
	}
	if o, ok := policy.Roles[t.Kind]; ok {
		if o.Tier != "" {
			job.Tier = o.Tier
		}
		if o.Harness != "" {
			job.Harness = o.Harness
		}
		job.Model = o.Model
	}
	return t.to(item, ev, taskState{Job: &job, Limit: request.Limit, Answers: request.Answers}, StepRunning, job)
}

// result follows the end of the session.
func (t Task) result(item Item, ev Event, st taskState) Decision {
	var p resultPayload
	if err := json.Unmarshal(ev.Payload, &p); err != nil {
		return t.end(item, ev, st, StepFailed, "the result of the session cannot be read")
	}
	reason := "the session ended " + p.Outcome
	if p.Summary != "" {
		reason += ": " + p.Summary
	}
	switch p.Outcome {
	case "succeeded":
		if t.Kind == KindObserve {
			var r protocol.ReportResult
			if err := json.Unmarshal(p.Result, &r); err != nil || r.Entries == nil || len(r.Entries) > MaxReportEntries {
				return t.end(item, ev, st, StepFailed, "the session gave no report")
			}
			return t.end(item, ev, st, StepDone, "")
		}
		if t.Kind == KindCandidate {
			var r protocol.CandidateReportResult
			if err := json.Unmarshal(p.Result, &r); err != nil || r.Commit == "" {
				return t.end(item, ev, st, StepFailed, "the session gave no report")
			}
			return t.end(item, ev, st, StepDone, "")
		}
		if t.Kind == KindReleaseCheck {
			if err := protocol.ValidateResult(protocol.ResultReleasePoints, p.Result); err != nil {
				return t.end(item, ev, st, StepFailed, "the session gave no report")
			}
			return t.end(item, ev, st, StepDone, "")
		}
		if t.Kind == KindSync || t.Kind == KindOnboard {
			var r struct {
				Number     int    `json:"number"`
				HeadCommit string `json:"head_commit"`
			}
			if err := json.Unmarshal(p.Result, &r); err != nil || r.Number <= 0 || r.HeadCommit == "" {
				return t.end(item, ev, st, StepFailed, "the session gave no pull request")
			}
			return t.end(item, ev, st, StepDone, "")
		}
		if t.Kind == KindLearn {
			var r protocol.ProposalsResult
			if err := json.Unmarshal(p.Result, &r); err != nil || r.Proposals == nil {
				return t.end(item, ev, st, StepFailed, "the session gave no proposals")
			}
			return t.end(item, ev, st, StepDone, "")
		}
		if t.Kind == KindRefine {
			if err := protocol.ValidateResult(protocol.ResultRefinement, p.Result); err != nil {
				return t.end(item, ev, st, StepFailed, "the session gave no refinement")
			}
			return t.end(item, ev, st, StepDone, "")
		}
		if t.Kind == KindRefineAnswers {
			var r protocol.RefinementAnswers
			err := protocol.ValidateResult(protocol.ResultRefineAnswers, p.Result)
			if err == nil {
				err = json.Unmarshal(p.Result, &r)
			}
			if err == nil && st.Answers == nil {
				err = errors.New("the task does not say what it was given")
			}
			if err == nil {
				err = r.CheckScope(*st.Answers)
			}
			if err != nil {
				return t.end(item, ev, st, StepFailed, "the result of the session is refused: "+err.Error())
			}
			return t.end(item, ev, st, StepDone, "")
		}
		var r sessionResult
		if err := json.Unmarshal(p.Result, &r); err != nil || (r.Verdict != "approve" && r.Verdict != "changes") {
			return t.end(item, ev, st, StepFailed, "the session gave no verdict")
		}
		return t.end(item, ev, st, StepDone, "")
	case "cancelled":
		if st.Dropping {
			return t.end(item, ev, st, StepDropped, "")
		}
		st.Cancelled++
		if st.Cancelled >= MaxCancelled {
			return t.end(item, ev, st, StepFailed, fmt.Sprintf("%d sessions in a row were cancelled; last: %s", st.Cancelled, reason))
		}
		job := *st.Job
		job.Counted = false
		return t.to(item, ev, st, StepRunning, job)
	}
	return t.end(item, ev, st, StepFailed, reason)
}

// to is a decision that leaves the task in a step with the jobs.
func (t Task) to(item Item, ev Event, st taskState, step string, jobs ...Job) Decision {
	return t.decision(item, ev, st, step, "", jobs)
}

// end is a decision that ends the task; the reason is in the log.
func (t Task) end(item Item, ev Event, st taskState, step, reason string) Decision {
	return t.decision(item, ev, st, step, reason, nil)
}

func (Task) decision(item Item, ev Event, st taskState, step, reason string, jobs []Job) Decision {
	state, err := json.Marshal(st)
	if err != nil {
		panic(err) // strings and numbers only
	}
	d := Decision{Step: step, State: state, Jobs: jobs}
	if step != item.Step {
		change := map[string]any{"from": item.Step, "to": step, "at": ev.Time.UTC().Format(time.RFC3339Nano)}
		if reason != "" {
			change["reason"] = reason
		}
		payload, err := json.Marshal(change)
		if err != nil {
			panic(err)
		}
		d.Events = []NewEvent{{Type: EventStepChanged, Key: "step_changed", Payload: payload}}
	}
	return d
}

// DefaultTaskPolicy returns the built-in policy of a kind of task for a user
// and a base.
func DefaultTaskPolicy(user, base, kind string) Policy {
	p := DefaultPolicy(user, base)
	p.Budget = DefaultTaskBudget
	if kind == KindProjectReview || kind == KindBreakdown {
		p.Budget = DefaultProjectReviewBudget
	}
	// A triage has one session, ever, and keeps the tier of a session: the
	// cheapest of the two a policy names.
	if kind == KindTriage {
		p.Budget = 1
		p.NoTools = &protocol.NoTools{MaxCostUSD: DefaultTriageCostUSD, TimeLimitSeconds: DefaultTriageSeconds}
	}
	// Judging a cause takes the strong tier, as a repair does, a plan replaces
	// planning by hand, an observation judges the system it is part of,
	// learning generalizes from findings, solving a conflict takes it too, the
	// review of a project and the breakdown of a Feature decide what is
	// proposed, a refined text is what
	// later sessions work from, and a gate is what every later change is held
	// to.
	if slices.Contains([]string{KindRedBase, KindPlan, KindObserve, KindLearn, KindSync, KindProjectReview, KindBreakdown, KindRefine, KindRefineAnswers, KindOnboard}, kind) {
		p.Tier = p.StrongTier
	}
	return p
}
