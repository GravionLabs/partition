package flow

import (
	"embed"
	"encoding/json"
	"fmt"
	"io/fs"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/GravionLabs/partition/internal/protocol"
)

// Event types the default flow reacts to or writes. They are the types of
// internal/events and internal/store; the flow does not import those.
const (
	EventItemAccepted    = "item.accepted"
	EventItemWithdrawn   = "item.withdrawn"
	EventJobResult       = "job.result"
	EventJobLeaseLost    = "job.lease_lost"
	EventJobDropped      = "job.dropped"
	EventPullHeadChanged = "pull_request.head_changed"
	EventChecksCompleted = "checks.completed"
	EventPullClosed      = "pull_request.closed"
	EventPullMerged      = "pull_request.merged"
	EventPullOpened      = "pull_request.opened"
	// EventStepChanged is appended with every change of the step.
	EventStepChanged = "item.step_changed"
)

// Event types the dispatcher writes for the actions of a flow.
const (
	// EventTimerFired is appended once the time of a timer action has
	// passed; its payload is a Timer.
	EventTimerFired = "timer.fired"
	// EventMergeDone, EventMergeRefused and EventMergeFailed are the outcomes
	// of a merge action; their payload is a MergeOutcome. Done: GitHub
	// reports the pull request merged. Refused: the read right before the
	// merge found a gate that does not hold. Failed: a call failed, and the
	// pull request is not merged.
	EventMergeDone    = "item.merge_done"
	EventMergeRefused = "item.merge_refused"
	EventMergeFailed  = "item.merge_failed"
	// EventConflictSession is appended with every session that solves a
	// conflict; its payload holds their number so far.
	EventConflictSession = "item.conflict_session"
	// EventPullRead is the answer to a read action; its payload is a
	// PullRead.
	EventPullRead = "item.pull_read"
	// EventItemResumed is appended when a person gives a handed-over item
	// back; its payload is a Resumed. It counts only from the dispatcher.
	EventItemResumed = "item.resumed"
	// EventItemTakenOver is appended when a person takes over an item in work;
	// its payload is a TakenOver. It counts only from the dispatcher.
	EventItemTakenOver = "item.taken_over"
)

// ViaWeb is the Via of a TakenOver from the web app.
const ViaWeb = "web"

// TakenOver is the payload of EventItemTakenOver.
type TakenOver struct {
	// By is the user who took the item over.
	By string `json:"by"`
	// Owner is the user of the item, when it is not the one who took it over.
	Owner string `json:"owner,omitempty"`
	// Via says where the take-over came from, ViaWeb for the web app; empty
	// for the command line.
	Via string `json:"via,omitempty"`
}

// TakenOverReason starts the reason of the handover of a taken-over item; the
// user follows.
const TakenOverReason = "taken over by "

// Resumed is the payload of EventItemResumed.
type Resumed struct {
	// By is the user who gave the item back.
	By string `json:"by"`
	// Owner and Via are as those of a TakenOver.
	Owner string `json:"owner,omitempty"`
	Via   string `json:"via,omitempty"`
}

// SourceDispatcher is the source of the events the dispatcher writes itself,
// among them every job.result. A verdict counts only from there.
const SourceDispatcher = "dispatcher"

// Reasons of EventMergeRefused.
const (
	RefusedHeadChanged   = "head_changed"
	RefusedChecksPending = "checks_pending"
	RefusedChecksFailed  = "checks_failed"
	RefusedConflict      = "conflict"
	RefusedClosed        = "closed"
	// RefusedWithdrawn: the issue was taken back after the merge was asked for.
	RefusedWithdrawn = "withdrawn"
	// RefusedWorkflowFiles: only a person merges a pull request that changes
	// workflow files. No version treats it on its own: like every reason a
	// version does not know, it hands the item over at once with the Error.
	RefusedWorkflowFiles = "workflow_files"
	// RefusedProtectedPath: only a person merges a pull request that changes a
	// protected path the accepted text does not cover. Only a merge of default
	// from v12 on gets it.
	RefusedProtectedPath = "protected_path"
)

// MergeOutcome is the payload of the outcomes of a merge action.
type MergeOutcome struct {
	// Request is the position of the event whose decision asked for the
	// merge.
	Request int64 `json:"request"`
	Pull    int   `json:"pull"`
	// Head is the head of the pull request the read found.
	Head string `json:"head,omitempty"`
	// Commit is the commit the merge made, when it was this dispatcher's.
	Commit string `json:"commit,omitempty"`
	// Reason is one of the Refused reasons.
	Reason string `json:"reason,omitempty"`
	// BaseChecks is the conclusion of the checks of the base: success,
	// failure or empty while unknown.
	BaseChecks string `json:"base_checks,omitempty"`
	// BaseRef is the branch the pull request goes into, as the read found it.
	BaseRef string `json:"base_ref,omitempty"`
	// Error says why a call failed or why a gate does not hold.
	Error string `json:"error,omitempty"`
	// Allowed are the protected paths a merge changed that only the permission
	// of an admin covered, see PathsAllowed, and AllowedBy is who gave it.
	Allowed   []string `json:"allowed_paths,omitempty"`
	AllowedBy string   `json:"allowed_by,omitempty"`
}

// PullRead is the payload of EventPullRead.
type PullRead struct {
	// Request is the position of the event whose decision asked for the read.
	Request int64 `json:"request"`
	Pull    int   `json:"pull"`
	// Head is the head of the pull request the read found.
	Head string `json:"head,omitempty"`
	// Conflict says that the pull request conflicts with its base. It is
	// false when that is not known.
	Conflict bool `json:"conflict"`
	// Error says why nothing is known.
	Error string `json:"error,omitempty"`
}

// Timer is the payload of EventTimerFired: the name and time of the timer
// action.
type Timer struct {
	Name string    `json:"name"`
	At   time.Time `json:"at"`
}

// Names of the timers of the default flow.
const (
	TimerChecks     = "checks"
	TimerMergeRetry = "merge_retry"
	// TimerBase asks again for a merge that waits for a red base.
	TimerBase = "base"
)

// Steps of the default flow besides StepNew.
const (
	StepImplement = "implement"
	StepReview    = "review"
	StepFix       = "fix"
	StepMerge     = "merge"
	// StepRepair is a repair session of DefaultV5.
	StepRepair = "repair"
	// StepChecks is the wait for the checks before the handover of an item
	// whose review is switched off.
	StepChecks   = "checks"
	StepMerged   = "merged"
	StepHandover = "handover"
	// StepClosed is the end of a handed-over item whose issue was closed. No
	// flow moves an item there: the dispatcher does, for every version.
	StepClosed = "closed"
)

// Roles of the sessions of the default flow; the prompts are keyed by them.
const (
	RoleImplement = "implement"
	RoleReview    = "review"
	RoleFix       = "fix"
	RoleRepair    = "repair"
)

// Result shapes of the protocol the sessions are asked for.
const (
	resultPullRequest = "pull_request"
	resultVerdict     = "verdict"
	resultReport      = "report"
	resultCommits     = "commits"
)

// Defaults of DefaultPolicy, the rules of ADR 0029 of GravionLabs/skills: at
// most five worker sessions per item, from the fourth on the strong tier.
const (
	DefaultBudget     = 5
	DefaultStrongFrom = 4
	// DefaultConflictBudget holds when the policy leaves it out.
	DefaultConflictBudget = 5
	DefaultHarness        = "claude"
	DefaultTier           = "standard"
	DefaultStrongTier     = "strong"
	// DefaultMergeMethod, DefaultChecksTimeoutMinutes and DefaultMergeAttempts
	// hold when the policy leaves them out.
	DefaultMergeMethod          = "squash"
	DefaultChecksTimeoutMinutes = 60
	DefaultMergeAttempts        = 3
	// DefaultBaseTimeoutMinutes holds when the policy leaves it out.
	DefaultBaseTimeoutMinutes = 120
	// MaxCancelled is the number of cancelled sessions in a row that hand an
	// item of DefaultV2 over.
	MaxCancelled = 3
	// MergeRetryDelay is the wait after a failed merge call.
	MergeRetryDelay = time.Minute
	// BaseRetryDelay is the wait before a merge that waits for a red base is
	// asked for again.
	BaseRetryDelay = 5 * time.Minute
)

//go:embed prompts/*.md
var prompts embed.FS

// promptFiles is where a default prompt is read; a test replaces it.
var promptFiles fs.FS = prompts

// Prompt returns the prompt of a role: the one the policy holds, else, with
// PromptsAtJob, the default of the running version. So an item keeps no copy
// of a default and gets a changed one with its next session. It is "" for a
// role without either.
func (p Policy) Prompt(role string) string {
	if text := p.Prompts[role]; text != "" || !p.PromptsAtJob {
		return text
	}
	data, err := fs.ReadFile(promptFiles, "prompts/"+role+".md")
	if err != nil {
		return ""
	}
	return string(data)
}

// DefaultPrompts returns the prompts of internal/flow/prompts by role.
func DefaultPrompts() map[string]string {
	out := map[string]string{}
	for _, role := range append((DefaultV12{}).Roles(), (Report{}).Roles()...) {
		data, err := prompts.ReadFile("prompts/" + role + ".md")
		if err != nil {
			panic(err)
		}
		out[role] = string(data)
	}
	return out
}

// DefaultPolicy returns the policy of the default flow for a user and a base
// branch. It holds no prompt: Prompt reads a default when a job is made.
func DefaultPolicy(user, base string) Policy {
	return Policy{
		User: user, Base: base, Harness: DefaultHarness, Tier: DefaultTier, StrongTier: DefaultStrongTier,
		Budget: DefaultBudget, ConflictBudget: DefaultConflictBudget, StrongFrom: DefaultStrongFrom, Prompts: map[string]string{}, PromptsAtJob: true,
		MergeMethod: DefaultMergeMethod, ChecksTimeoutMinutes: DefaultChecksTimeoutMinutes, MergeAttempts: DefaultMergeAttempts,
		BaseTimeoutMinutes: DefaultBaseTimeoutMinutes,
	}
}

// Default is the flow "default" v1: implement, review, fix and review again
// until a review approves the head, then the merge of exactly that commit
// once its checks are green. A worker session
// counts against the budget, a review does not; a session the budget does not
// allow is never started, the item is handed over instead.
//
// The step review is optional. With it off, the pull request of the implement
// session waits for its checks and is handed over to a person: no review, no
// fix and no merge.
type Default struct{}

// Name implements Flow.
func (Default) Name() string { return "default" }

// Version implements Flow.
func (Default) Version() int { return 1 }

// Roles implements Flow.
func (Default) Roles() []string { return []string{RoleImplement, RoleReview, RoleFix} }

// OptionalSteps implements OptionalSteps.
func (Default) OptionalSteps() []string { return []string{StepReview} }

// Subscribes implements Flow.
func (Default) Subscribes() []string {
	return []string{
		EventItemAccepted, EventJobResult, EventJobLeaseLost,
		EventPullHeadChanged, EventChecksCompleted, EventPullClosed, EventPullMerged,
		EventTimerFired, EventMergeDone, EventMergeRefused, EventMergeFailed,
	}
}

// DefaultV2 is the flow "default" v2. It decides like v1, except that
//   - a session its worker stopped runs again instead of ending the item:
//     cancelled says something about the worker, not about the work;
//   - what has begun is finished first: a fix before a review, a review before
//     the start of another item;
//   - before a review it asks whether the pull request conflicts with its
//     base. A conflict, found then or at the merge, is solved by a session
//     that counts against the conflict budget and not against the budget, and
//     a review of what was approved before looks at the solution only.
type DefaultV2 struct{ Default }

// Subscribes implements Flow.
func (f DefaultV2) Subscribes() []string { return append(f.Default.Subscribes(), EventPullRead) }

// Version implements Flow.
func (DefaultV2) Version() int { return 2 }

// Decide implements Flow.
func (f DefaultV2) Decide(item Item, ev Event, policy Policy) Decision {
	return decideDefault(f.Version(), item, ev, policy)
}

// DefaultV3 is the flow "default" v3. It decides like v2, except that a
// handover is no longer the end:
//   - a person gives the item back, and it goes on with a review of the head
//     of its open pull request, or with an implement session when it has none.
//     Budgets and approvals start anew;
//   - a pull request a person merges ends the item as merged.
//
// For that it follows the pull request of a handed-over item, and one that was
// opened before the implement session named it.
type DefaultV3 struct{ DefaultV2 }

// Version implements Flow.
func (DefaultV3) Version() int { return 3 }

// Subscribes implements Flow.
func (f DefaultV3) Subscribes() []string {
	return append(f.DefaultV2.Subscribes(), EventPullOpened, EventItemResumed)
}

// Decide implements Flow.
func (f DefaultV3) Decide(item Item, ev Event, policy Policy) Decision {
	return decideDefault(f.Version(), item, ev, policy)
}

// DefaultV4 is the flow "default" v4. It decides like v3, except that two
// disturbances no longer end an item at once, and an issue that is taken back
// stops its delivery:
//   - red checks while those of the base are red too wait for the base. The
//     merge is asked for again every BaseRetryDelay until the head is green, the
//     base is, or the base timeout of the policy has passed;
//   - a session that failed runs once more. The second failure without a
//     success in between hands the item over;
//   - a withdrawal before the merge hands the item over and starts nothing any
//     more. An acceptance after it starts the item anew, once the session or
//     the merge in flight has ended.
type DefaultV4 struct{ DefaultV3 }

// Subscribes implements Flow.
func (f DefaultV4) Subscribes() []string {
	return append(f.DefaultV3.Subscribes(), EventItemWithdrawn, EventJobDropped)
}

// Version implements Flow.
func (DefaultV4) Version() int { return 4 }

// Decide implements Flow.
func (f DefaultV4) Decide(item Item, ev Event, policy Policy) Decision {
	return decideDefault(f.Version(), item, ev, policy)
}

// priorities are the priorities of the sessions by role, from v2 on.
var priorities = map[string]int{RoleFix: PriorityFirst, RoleRepair: PriorityFirst, RoleReview: PriorityFirst + 1, RoleImplement: PriorityFirst + 2}

// defaultState is the state of an item of the default flow.
type defaultState struct {
	RequiredTags []string `json:"required_tags,omitempty"`
	// Branch is the branch of the pull request.
	Branch string `json:"branch,omitempty"`
	Pull   int    `json:"pull,omitempty"`
	// Head is the head commit of the pull request as last seen.
	Head string `json:"head,omitempty"`
	// Checks is the conclusion of the checks of Head; empty while unknown.
	Checks string `json:"checks,omitempty"`
	// Approved is the commit the latest review approved; empty when the
	// latest review asked for changes.
	Approved string `json:"approved,omitempty"`
	// Job is the session in flight, enqueued again when its lease is lost.
	Job *Job `json:"job,omitempty"`
	// Request is the position of the event whose decision asked for the
	// merge in flight; outcomes of older requests are skipped.
	Request int64 `json:"request,omitempty"`
	// Deadline is when the wait for the checks of Approved ends; Expired
	// says that it has.
	Deadline time.Time `json:"deadline,omitzero"`
	Expired  bool      `json:"expired,omitempty"`
	// RetryAt is when a failed merge is asked for again; MergeFailures counts
	// the failed calls since the approval.
	RetryAt       time.Time `json:"retry_at,omitzero"`
	MergeFailures int       `json:"merge_failures,omitempty"`
	// EarlyChecks holds, by head, the conclusions that arrived before the
	// implement session named its pull request. The reader writes each key
	// once, so nothing would deliver them again.
	EarlyChecks map[string]string `json:"early_checks,omitempty"`
	// CostLimit is the amount of the issue its sessions may cost, zero without
	// one, and Cost the known cost of those that ended. Only the report flow
	// sets them.
	CostLimit float64 `json:"cost_limit_usd,omitempty"`
	Cost      float64 `json:"cost_usd,omitempty"`
	// Cancelled counts the cancelled sessions since the last one that
	// succeeded. Only v2 sets it.
	Cancelled int `json:"cancelled,omitempty"`
	// Read is the position of the event whose decision asked for the read of
	// the pull request in flight, before a review. Only v2 sets it and the
	// fields below.
	Read int64 `json:"read,omitempty"`
	// Conflicts counts the sessions that solve conflicts; Solving says that
	// Job is one.
	Conflicts int  `json:"conflicts,omitempty"`
	Solving   bool `json:"solving,omitempty"`
	// Settled is the commit a review approved before a conflict kept it from
	// being merged; the next review looks only at what came after it.
	Settled string `json:"settled,omitempty"`
	// Opened is the pull request of the item GitHub showed while the flow had
	// none from a session. Only v3 sets it.
	Opened *openedPull `json:"opened,omitempty"`
	// Failure says how a session failed that runs once more; a session that
	// succeeds clears it. Only v4 sets it and the fields below.
	Failure string `json:"failure,omitempty"`
	// BaseDeadline is when the wait for the red base ends; it is set as long as
	// the merge waits for it. BaseExpired says that its timer has fired.
	BaseDeadline time.Time `json:"base_deadline,omitzero"`
	BaseExpired  bool      `json:"base_expired,omitempty"`
	// BaseAt is when the merge that waits for the base is asked for again.
	BaseAt time.Time `json:"base_at,omitzero"`
	// Running says that the item was handed over while a session was in flight:
	// until it has ended no other is started, so its result is never taken for
	// that of a later one.
	Running bool `json:"running,omitempty"`
	// Withdrawn says that the issue is taken back. Again says that it was
	// accepted after that, and that the item starts anew once the session or the
	// merge in flight has ended.
	Withdrawn bool `json:"withdrawn,omitempty"`
	Again     bool `json:"again,omitempty"`
	// Repair is the disturbance the repair session in flight looks at. Only v5
	// sets it and the fields below.
	Repair *repairState `json:"repair,omitempty"`
	// Repaired are the causes a repair session was started for, RepairSessions
	// is the number of these sessions. RepairNote says what became of the last
	// one after which the item went on.
	Repaired       []string `json:"repaired,omitempty"`
	RepairSessions int      `json:"repair_sessions,omitempty"`
	RepairNote     string   `json:"repair_note,omitempty"`
	// Claim is the position of the event whose decision asked for the claim on
	// the red base; Held says that the item has it.
	Claim int64 `json:"claim,omitempty"`
	Held  bool  `json:"held,omitempty"`
	// Unproven says why the approval of the last review did not count; a verdict
	// that counts clears it. Only v6 sets it.
	Unproven string `json:"unproven,omitempty"`
	// PausedSeconds is the paused time the deadlines already account for.
	PausedSeconds int64 `json:"paused_seconds,omitempty"`
	// Investigator is the role of the session that writes the report, Report
	// the latest one, Returned whether it went back to it, Security whether a
	// session ever marked a security flaw, Marked the findings that carried a
	// mark when the report went back and MarkLost whether a mark of the check named no finding. Only the
	// report flow sets them.
	Investigator string           `json:"investigator,omitempty"`
	Report       *protocol.Report `json:"report,omitempty"`
	Returned     bool             `json:"returned,omitempty"`
	Security     bool             `json:"security,omitempty"`
	Marked       []string         `json:"marked,omitempty"`
	MarkLost     bool             `json:"mark_lost,omitempty"`
	// Unreproduced says what the last implement session left out of its
	// reproduction, until one names it; Reproduction is what it then named.
	// Only v10 sets them, for a policy that asks for it.
	Unreproduced string                 `json:"unreproduced,omitempty"`
	Reproduction *protocol.Reproduction `json:"reproduction,omitempty"`
	// SentBack is what the latest review with the verdict changes looked at and
	// found, until a review approves. Only v11 sets it, for a policy that
	// narrows the review after a fix.
	SentBack *sentBack `json:"sent_back,omitempty"`
	// Touches are the paths of the Touches: line of the accepted text. Only
	// v12 sets them.
	Touches []string `json:"touches,omitempty"`
	// Looked are the pictures the latest approval names, Unseen says why one
	// did not count for them, until a review asks for changes. Only v13 sets
	// them, for a policy that needs pictures.
	Looked []string `json:"looked,omitempty"`
	Unseen string   `json:"unseen,omitempty"`
	// Protected is the approved head whose merge a protected path left to a
	// person. Only v14 sets it.
	Protected string `json:"protected,omitempty"`
	// FixFrom is the head the fix session in flight started from, FixAsked
	// says that a verdict changes asked for it, and Unchanged that the latest
	// such session in a row left that head. Only v15 sets them.
	FixFrom   string `json:"fix_from,omitempty"`
	FixAsked  bool   `json:"fix_asked,omitempty"`
	Unchanged bool   `json:"unchanged,omitempty"`
}

// openedPull is a pull request no session named.
type openedPull struct {
	Pull   int    `json:"pull"`
	Head   string `json:"head"`
	Branch string `json:"branch,omitempty"`
}

// Payloads of the events the default flow reads.
type (
	acceptedPayload struct {
		RequiredTags []string `json:"required_tags"`
		Paths        []string `json:"paths"`
	}
	pullPayload struct {
		Pull       int    `json:"pull"`
		Head       string `json:"head"`
		HeadRef    string `json:"head_ref"`
		Conclusion string `json:"conclusion"`
	}
	resultPayload struct {
		Outcome string          `json:"outcome"`
		Result  json.RawMessage `json:"result"`
		Summary string          `json:"summary"`
	}
	sessionResult struct {
		Number     int                `json:"number"`
		Branch     string             `json:"branch"`
		HeadCommit string             `json:"head_commit"`
		Verdict    string             `json:"verdict"`
		Commit     string             `json:"commit"`
		Findings   []protocol.Finding `json:"findings"`
		// Evidence is raw, so no shape of it makes the result unreadable.
		Evidence json.RawMessage `json:"evidence"`
		// Reproduction is raw for the same reason.
		Reproduction json.RawMessage `json:"reproduction"`
	}
)

// decider holds the inputs of one decision.
type decider struct {
	version int
	item    Item
	ev      Event
	policy  Policy
	st      defaultState
	// reset says that the sessions used are counted anew from this decision.
	reset bool
}

// Decide implements Flow.
func (f Default) Decide(item Item, ev Event, policy Policy) Decision {
	return decideDefault(f.Version(), item, ev, policy)
}

// decideDefault decides for every version of the default flow; an item keeps
// the version it started with, so what differs asks for the version.
func decideDefault(version int, item Item, ev Event, policy Policy) Decision {
	d := &decider{version: version, item: item, ev: ev, policy: policy}
	if item.Step == StepMerged || (item.Step == StepHandover && version < 3) {
		return d.stay()
	}
	if len(item.State) > 0 {
		if err := json.Unmarshal(item.State, &d.st); err != nil {
			if item.Step == StepHandover || item.Step == StepClosed {
				return d.stay()
			}
			return d.handover(CodeStateUnreadable, "the state of the item cannot be read: "+err.Error())
		}
	}
	extended := d.skipPauses()
	dec := d.next()
	if extended {
		dec = d.keepExtended(dec)
	}
	return dec
}

// skipPauses moves the deadlines of the waits that have not ended by the time
// the repository was paused since the last decision, and says whether it moved
// one.
func (d *decider) skipPauses() bool {
	paused := time.Duration(d.ev.PausedSeconds-d.st.PausedSeconds) * time.Second
	if paused <= 0 {
		return false
	}
	d.st.PausedSeconds = d.ev.PausedSeconds
	moved := false
	if !d.st.Deadline.IsZero() && !d.st.Expired {
		d.st.Deadline, moved = d.st.Deadline.Add(paused), true
	}
	if !d.st.BaseDeadline.IsZero() && !d.st.BaseExpired {
		d.st.BaseDeadline, moved = d.st.BaseDeadline.Add(paused), true
	}
	return moved
}

// keepExtended stores the moved deadlines with a decision that leaves the state
// as it is, and sets the timer of the wait for the checks anew: the one set
// before no longer names its end. The timer of the base asks again by itself.
func (d *decider) keepExtended(dec Decision) Decision {
	if dec.State == nil {
		state, err := json.Marshal(d.st)
		if err != nil {
			panic(err) // defaultState always marshals
		}
		dec.State = state
	}
	var next defaultState
	if err := json.Unmarshal(dec.State, &next); err != nil {
		panic(err) // it was marshalled from a defaultState
	}
	waits := dec.Step == StepChecks || dec.Step == StepMerge
	set := slices.ContainsFunc(dec.Actions, func(a Action) bool { return a.Kind == ActionTimer && a.Name == TimerChecks })
	if waits && !set && !next.Deadline.IsZero() && !next.Expired {
		dec.Actions = append(dec.Actions, Action{Kind: ActionTimer, Name: TimerChecks, At: next.Deadline})
	}
	return dec
}

// next follows the event from the step and the state of the item.
func (d *decider) next() Decision {
	version, item, ev := d.version, d.item, d.ev
	if item.Step == StepClosed {
		return d.ended()
	}
	if version >= 7 && ev.Type == EventItemTakenOver && item.Step != StepNew {
		return d.takenOver()
	}
	if version >= 4 && ev.Type == EventItemWithdrawn && item.Step != StepNew {
		return d.withdrawn()
	}
	if version >= 5 && (ev.Type == EventClaimed || ev.Type == EventClaimRefused) {
		return d.claimAnswer()
	}
	switch item.Step {
	case StepNew:
		if ev.Type == EventItemAccepted {
			return d.accepted()
		}
	case StepImplement, StepReview, StepFix, StepRepair:
		switch ev.Type {
		case EventJobResult:
			return d.result()
		case EventJobLeaseLost:
			return d.leaseLost()
		case EventPullRead:
			return d.pullRead()
		}
		return d.pullEvent()
	case StepChecks:
		if ev.Type == EventTimerFired {
			return d.timer()
		}
		return d.pullEvent()
	case StepMerge:
		if d.st.Withdrawn || d.st.Again {
			return d.stopping()
		}
		switch ev.Type {
		case EventMergeDone, EventMergeRefused, EventMergeFailed:
			return d.mergeOutcome()
		case EventTimerFired:
			return d.timer()
		}
		return d.mergeEvent()
	case StepHandover:
		return d.handedOver()
	}
	return d.stay()
}

// stay leaves the item as it is.
func (d *decider) stay() Decision { return Decision{Step: d.item.Step} }

// to moves the item to a step with the state and jobs. A change of the step
// is mirrored to the tracker and appended as item.step_changed.
func (d *decider) to(step string, jobs []Job, actions ...Action) Decision {
	actions = append(actions, d.releases(step)...)
	state, err := json.Marshal(d.st)
	if err != nil {
		panic(err) // defaultState always marshals
	}
	dec := Decision{Step: step, State: state, Jobs: jobs, Actions: actions, ResetSessions: d.reset}
	if step != d.item.Step {
		dec.Actions = append(dec.Actions, Action{Kind: ActionMirror, Step: step})
		payload, err := json.Marshal(map[string]any{"from": d.item.Step, "to": step, "at": d.ev.Time})
		if err != nil {
			panic(err)
		}
		dec.Events = append(dec.Events, NewEvent{Type: EventStepChanged, Key: "step_changed", Payload: payload})
	}
	return dec
}

// handover hands the item to a person: the final step. The code is one of
// HandoverCodes and names the kind of the reason.
func (d *decider) handover(code, reason string) Decision {
	if d.version >= 4 && d.st.Job != nil && d.ev.Type != EventJobResult && d.ev.Type != EventJobLeaseLost {
		d.st.Running = true
	}
	d.st.Job, d.st.Repair, d.st.Claim = nil, nil, 0
	return d.to(StepHandover, nil, Action{Kind: ActionHandover, Code: code, Reason: reason})
}

// user is the user the jobs of the item run for.
func (d *decider) user() string {
	if d.item.Owner != "" {
		return d.item.Owner
	}
	return d.policy.User
}

// session enqueues a session and moves to the step. A counted session the
// budget does not allow hands the item over instead; from StrongFrom on a
// counted session runs on the strong tier.
func (d *decider) session(step string, job Job) Decision {
	if job.Role != RoleImplement && d.reviewOff() {
		return d.handover(CodeSwitchedOff, "review is off; no "+job.Role+" session is started")
	}
	if d.costReached() {
		return d.costHandover(job.Role)
	}
	if job.Counted {
		if d.item.SessionsUsed >= d.policy.Budget {
			return d.handover(CodeBudgetUsed, fmt.Sprintf("the budget of %d worker sessions is used; the next %s session is not started",
				d.policy.Budget, job.Role))
		}
		job.Tier = d.tier(job.Role)
		if d.item.SessionsUsed+1 >= d.policy.StrongFrom {
			job.Tier = d.policy.StrongTier
		}
	}
	d.st.Job = &job
	return d.to(step, []Job{job})
}

// costReached says whether the known cost of the sessions has reached the cost
// limit of the issue. The tolerance is for the sum of amounts in binary.
func (d *decider) costReached() bool {
	return d.st.CostLimit > 0 && d.st.Cost >= d.st.CostLimit-1e-9
}

// costHandover hands the item over instead of the next session.
func (d *decider) costHandover(role string) Decision {
	return d.handover(CodeCostLimit, fmt.Sprintf(
		"the cost limit of $%.2f of the issue is reached with a known cost of $%.2f; no further %s session is started",
		d.st.CostLimit, d.st.Cost, role))
}

// tier is the tier of a session of a role before StrongFrom: that of the role,
// else the strong tier for a review, a repair or the check of a report and the policy's tier for the others.
func (d *decider) tier(role string) string {
	if t := d.policy.Roles[role].Tier; t != "" {
		return t
	}
	if role == RoleReview || role == RoleRepair || role == RoleCheckReport {
		return d.policy.StrongTier
	}
	return d.policy.Tier
}

// harness is the harness of the sessions of a role.
func (d *decider) harness(role string) string {
	if h := d.policy.Roles[role].Harness; h != "" {
		return h
	}
	return d.policy.Harness
}

// job builds a session of a role with the prompt of the policy.
func (d *decider) job(role, ref, resultSchema, findings string) (Job, bool) {
	text := d.policy.Prompt(role)
	if strings.TrimSpace(text) == "" {
		return Job{}, false
	}
	pull := ""
	if d.st.Pull > 0 {
		pull = strconv.Itoa(d.st.Pull)
	}
	replace := d.replacer(pull, findings)
	prompt := replace.Replace(text)
	if d.version >= 9 && role == RoleImplement {
		prompt += checkScope()
	}
	if d.reproduces() && role == RoleImplement {
		prompt += d.implementReproduction()
	}
	if d.needsPictures() && (role == RoleImplement || role == RoleFix) {
		prompt += "\n" + replace.Replace(strings.TrimSpace(picturesPrompt)) + "\n"
	}
	priority := 0
	if d.version >= 2 {
		priority = priorities[role]
	}
	return Job{
		Priority: priority,
		Role:     role, Prompt: prompt, PromptVersion: d.policy.PromptVersions[role], Ref: ref, Base: d.policy.Base, Tier: d.tier(role),
		Harness: d.harness(role), ResultSchema: resultSchema, RequiredTags: d.requiredTags(role),
		User: d.user(), Counted: role != RoleReview && role != RoleRepair,
	}, true
}

// replacer fills the placeholders of a prompt.
func (d *decider) replacer(pull, findings string) *strings.Replacer {
	return strings.NewReplacer(
		"{repo}", d.item.Repo, "{item}", strconv.Itoa(d.item.Number), "{base}", d.policy.Base,
		"{branch}", d.st.Branch, "{pull}", pull, "{head}", d.st.Head, "{findings}", findings,
	)
}

// start enqueues a session of a role, or hands over when the policy has no
// prompt for it.
func (d *decider) start(step, role, ref, resultSchema, findings string) Decision {
	job, ok := d.job(role, ref, resultSchema, findings)
	if !ok {
		return d.handover(CodeNoPrompt, "the policy has no prompt for the "+role+" session")
	}
	return d.session(step, job)
}

// review reviews the head. v2 first asks whether the pull request conflicts
// with its base: a review of a head that cannot be merged would be done twice.
func (d *decider) review() Decision {
	d.leaveMerge()
	if d.version >= 2 && !d.reviewOff() {
		d.st.Job, d.st.Read = nil, d.ev.Position
		return d.to(StepReview, nil, Action{Kind: ActionReadPull, Pull: d.st.Pull, Head: d.st.Head})
	}
	return d.startReview()
}

func (d *decider) startReview() Decision {
	job, ok := d.job(RoleReview, d.st.Head, resultVerdict, "")
	if !ok {
		return d.handover(CodeNoPrompt, "the policy has no prompt for the "+RoleReview+" session")
	}
	if d.version >= 2 {
		job.Prompt = strings.TrimRight(job.Prompt, "\n") + "\n\n" + d.reviewScope()
	}
	if d.version >= 6 {
		job.Prompt += d.evidenceScope()
	}
	if d.version >= 8 {
		job.Prompt += kindScope()
	}
	if d.reproduces() {
		job.Prompt += d.reviewReproduction()
	}
	job.Prompt += d.repeatScope()
	job.Prompt += d.reviewPictures(d.replacer(strconv.Itoa(d.st.Pull), ""))
	return d.session(StepReview, job)
}

// reviewScope tells a review of v2 what the flow takes care of itself, and
// what an earlier review approved already.
func (d *decider) reviewScope() string {
	text := "A conflict with " + d.policy.Base + " is not a finding: it is solved before the merge.\n"
	if d.st.Settled != "" {
		text += "\nA review approved this pull request at commit " + d.st.Settled + "; only a conflict with " + d.policy.Base +
			" kept it from being merged. Do not review again what was approved. Look at what the branch changed since then that does not come from " +
			d.policy.Base + ", at how the conflict was solved, and at whether both sides still fit together: nothing of either side is lost, and nothing is there twice.\n"
	}
	return text
}

// pullRead follows the answer to the read before a review: a conflict is
// solved first. A read without an answer does not hold up the review; the
// read before the merge finds the conflict then.
func (d *decider) pullRead() Decision {
	var r PullRead
	if err := json.Unmarshal(d.ev.Payload, &r); err != nil || d.ev.Source != SourceDispatcher ||
		d.st.Read == 0 || r.Request != d.st.Read || r.Pull != d.st.Pull {
		return d.stay()
	}
	d.st.Read = 0
	// Right after a push the read may still find the head before it, and a new
	// head may have come since: a conflict counts only for the head the review
	// is meant for. A head the flow does not know yet comes with its event.
	if r.Conflict && r.Head == d.st.Head {
		return d.solveConflict()
	}
	return d.startReview()
}

// solveConflict starts a session that brings the base into the branch. It
// counts against the conflict budget: other merges caused it, not the work.
func (d *decider) solveConflict() Decision {
	d.leaveMerge()
	budget := d.policy.ConflictBudget
	if budget <= 0 {
		budget = DefaultConflictBudget
	}
	if d.st.Conflicts >= budget {
		return d.repair(causeConflict, fmt.Sprintf("conflict: #%d conflicts with %s again after %d sessions that solved conflicts",
			d.st.Pull, d.policy.Base, d.st.Conflicts))
	}
	job, ok := d.job(RoleFix, d.st.Branch, resultCommits, "- the pull request conflicts with "+d.policy.Base+"; merge "+
		d.policy.Base+" into "+d.st.Branch+" and resolve the conflict. Keep what both sides meant, remove what is there twice after the merge, and change nothing else\n")
	if !ok {
		return d.handover(CodeNoPrompt, "the policy has no prompt for the "+RoleFix+" session")
	}
	job.Counted = false
	d.beginFix(d.st.Head, false)
	d.st.Conflicts++
	d.st.Solving = true
	dec := d.session(StepFix, job)
	payload, err := json.Marshal(map[string]any{"pull": d.st.Pull, "head": d.st.Head, "conflicts": d.st.Conflicts, "budget": budget})
	if err != nil {
		panic(err)
	}
	dec.Events = append(dec.Events, NewEvent{Type: EventConflictSession, Key: "conflict_session", Payload: payload})
	return dec
}

func (d *decider) fix(findings string) Decision {
	d.leaveMerge()
	d.beginFix(d.st.Head, false)
	return d.start(StepFix, RoleFix, d.st.Branch, resultCommits, findings)
}

// fixFindings starts the fix a verdict changes asks for; reviewed is the commit
// it looked at.
func (d *decider) fixFindings(reviewed, findings string) Decision {
	d.leaveMerge()
	if reviewed == "" {
		reviewed = d.st.Head
	}
	d.beginFix(reviewed, true)
	return d.start(StepFix, RoleFix, d.st.Branch, resultCommits, findings)
}

func (d *decider) accepted() Decision {
	var p acceptedPayload
	if err := json.Unmarshal(d.ev.Payload, &p); err != nil {
		return d.stay()
	}
	d.st = defaultState{RequiredTags: p.RequiredTags, Branch: d.ownBranch()}
	d.keepTouches(p)
	return d.start(StepImplement, RoleImplement, d.st.Branch, resultPullRequest, "")
}

// ownBranch is the branch the implement session works on.
func (d *decider) ownBranch() string { return fmt.Sprintf("agent/%d-delivery", d.item.Number) }

// leaseLost enqueues the session in flight again; it counts as a new one.
func (d *decider) leaseLost() Decision {
	if d.st.Job == nil {
		return d.stay()
	}
	if d.st.Job.Role == RoleRepair && d.st.Repair != nil {
		return d.repairLost()
	}
	if d.st.Solving {
		return d.solveConflict()
	}
	return d.session(d.item.Step, *d.st.Job)
}

// cancelled enqueues the session in flight again after its worker stopped it.
// It does not count: the session it replaces did. The state keeps the job as
// it was, so a lost lease of the new one counts as ever.
func (d *decider) cancelled(reason string) Decision {
	if d.costReached() {
		return d.costHandover(d.st.Job.Role)
	}
	if d.st.Job.Role != RoleImplement && d.reviewOff() {
		return d.handover(CodeSwitchedOff, "review is off; no "+d.st.Job.Role+" session is started")
	}
	d.st.Cancelled++
	if d.st.Cancelled >= MaxCancelled {
		reason = fmt.Sprintf("%d sessions in a row were cancelled; last: %s", d.st.Cancelled, reason)
		if d.st.Repair != nil {
			return d.unrepaired(reason)
		}
		return d.handover(CodeSessionsCancelled, reason)
	}
	job := *d.st.Job
	job.Counted = false
	return d.to(d.item.Step, []Job{job})
}

// failed enqueues the session in flight once more after it failed; the new one
// counts as the first did. The second failure since a session succeeded hands
// the item over.
func (d *decider) failed(reason string) Decision {
	if d.st.Repair != nil {
		// A repair is not repaired.
		return d.unrepaired(reason)
	}
	if d.st.Failure != "" {
		return d.repair(causeSession, "two sessions in a row failed; first: "+d.st.Failure+"; then: "+reason)
	}
	d.st.Failure = reason
	var dec Decision
	if d.st.Solving {
		dec = d.solveConflict()
	} else {
		dec = d.session(d.item.Step, *d.st.Job)
	}
	// A budget that allows no second try is not all a person has to know.
	if h := dec.Handover(); h != nil {
		h.Reason += "; last: " + reason
	}
	return dec
}

func (d *decider) result() Decision {
	// A result is written by the store; one from elsewhere is no session's.
	if d.st.Job == nil || d.ev.Source != SourceDispatcher {
		return d.stay()
	}
	role := d.st.Job.Role
	var p resultPayload
	if err := json.Unmarshal(d.ev.Payload, &p); err != nil {
		return d.handover(CodeResultUnusable, "the result of the "+role+" session cannot be read")
	}
	if p.Outcome != "succeeded" {
		reason := "the " + role + " session ended " + p.Outcome
		if p.Summary != "" {
			reason += ": " + p.Summary
		}
		if d.version >= 2 && p.Outcome == "cancelled" {
			return d.cancelled(reason)
		}
		if d.version >= 4 && p.Outcome == "failed" {
			return d.failed(reason)
		}
		code := CodeSessionFailed
		if p.Outcome == "cancelled" {
			code = CodeSessionsCancelled
		}
		return d.handover(code, reason)
	}
	var r sessionResult
	if err := json.Unmarshal(p.Result, &r); err != nil {
		return d.handover(CodeResultUnusable, "the result of the "+role+" session cannot be read")
	}
	d.st.Job, d.st.Cancelled, d.st.Solving, d.st.Failure = nil, 0, false, ""
	switch role {
	case RoleImplement:
		if r.Number <= 0 || r.HeadCommit == "" {
			return d.handover(CodeResultUnusable, "the implement session named no pull request")
		}
		d.st.Pull, d.st.Opened = r.Number, nil
		d.moveHead(r.HeadCommit)
		d.takeEarlyChecks()
		if d.reproduces() {
			reproduction, missing := readReproduction(r.Reproduction)
			if missing != "" {
				return d.unreproduced(missing)
			}
			d.st.Reproduction, d.st.Unreproduced = reproduction, ""
		}
		if d.reviewOff() {
			return d.unreviewed()
		}
		return d.review()
	case RoleFix:
		if r.HeadCommit == "" {
			return d.handover(CodeResultUnusable, "the fix session named no head commit")
		}
		d.moveHead(r.HeadCommit)
		if d.changedNothing(r.HeadCommit) {
			return d.nothingFixed(p.Summary)
		}
		return d.review()
	case RoleReview:
		return d.verdict(r)
	case RoleRepair:
		return d.repaired(r, p.Summary)
	}
	return d.handover(CodeUnknownSession, "a result of an unknown session "+role)
}

// verdict follows a review: changes give a fix; an approval of the head gives
// the merge step; an approval of an older commit gives a review of the head.
// Only this verdict, of the flow's own review session, approves a commit; from
// v6 on it has to show its evidence.
func (d *decider) verdict(r sessionResult) Decision {
	switch r.Verdict {
	case "changes":
		d.st.Approved, d.st.Settled, d.st.Unproven, d.st.Unseen = "", "", "", ""
		d.keepSentBack(r)
		findings := findingLines(r, d.version >= 8)
		if findings == "" {
			findings = "- the review asked for changes and named none\n"
		}
		return d.fixFindings(r.Commit, findings)
	case "approve":
		if d.version >= 6 {
			if why := lacksEvidence(r.Evidence); why != "" {
				return d.unproven(why)
			}
			d.st.Unproven = ""
		}
		d.st.Approved, d.st.SentBack, d.st.Unchanged = r.Commit, nil, false
		if d.needsPictures() {
			d.st.Looked = NamedPictures(r.Evidence)
		}
		facts := Facts{Head: d.st.Head, Checks: d.st.Checks, Approved: d.st.Approved}
		if ok, _, _ := CheckGates([]string{GateApprovedCommit}, facts); !ok {
			return d.review()
		}
		d.leaveMerge()
		d.st.Settled = ""
		// v2 lets the read before the merge say that the checks still run:
		// GitHub starts none for a pull request with a conflict, so the wait
		// for them would only end with its timeout.
		if d.st.Checks == "" && d.version < 2 {
			return d.waitForChecks(StepMerge)
		}
		// Green checks are merged; red ones are judged by the read before
		// the merge, which also reads the checks of the base.
		return d.requestMerge()
	}
	return d.handover(CodeNoVerdict, "the review gave no verdict")
}

// findingLines lists the findings of a verdict, one line each, with the kind of
// those that have one when withKind is set.
func findingLines(r sessionResult, withKind bool) string {
	var b strings.Builder
	for _, f := range r.Findings {
		b.WriteString("- ")
		if withKind && f.Kind != "" {
			b.WriteString("[" + string(f.Kind) + "] ")
		}
		if f.Path != "" {
			b.WriteString(f.Path)
			if f.Line > 0 {
				b.WriteString(":" + strconv.Itoa(f.Line))
			}
			b.WriteString(": ")
		}
		b.WriteString(f.Text + "\n")
	}
	return b.String()
}

// mergeGates are the gates of every merge of the default flow.
var mergeGates = []string{GateChecksGreen, GateApprovedCommit}

// leaveMerge forgets the merge in flight and its timers.
func (d *decider) leaveMerge() {
	d.st.Request, d.st.Deadline, d.st.Expired = 0, time.Time{}, false
	d.st.RetryAt, d.st.MergeFailures = time.Time{}, 0
	d.st.BaseDeadline, d.st.BaseExpired, d.st.BaseAt = time.Time{}, false, time.Time{}
	d.st.Claim = 0
}

// waitForBase keeps an approved head whose checks are red in the merge step
// while those of the base are red too. It ends with a handover once the base
// timeout has passed.
func (d *decider) waitForBase(o MergeOutcome) Decision {
	if d.st.BaseDeadline.IsZero() {
		d.st.BaseDeadline = d.ev.Time.Add(d.baseTimeout()).UTC()
	}
	if d.st.BaseExpired || !d.ev.Time.Before(d.st.BaseDeadline) {
		if d.mayRepair(causeBase) {
			// The item that had the claim is done, and the base is still red.
			return d.to(StepMerge, nil, d.claimBase())
		}
		if o.BaseChecks == "" {
			return d.repair(causeBase, fmt.Sprintf("the checks of %s failed, and the checks of the base %s %s",
				d.st.Head, d.policy.Base, baseStayingRed))
		}
		return d.repair(causeBase, d.redBase())
	}
	// The checks of the head have finished: checks that run again later get a
	// wait of their own.
	d.st.Deadline, d.st.Expired = time.Time{}, false
	actions := []Action{d.askAgainForBase()}
	if o.BaseChecks == "failure" && d.mayRepair(causeBase) {
		// v5 repairs before it waits: whether another item does so already is
		// what the dispatcher answers.
		actions = append(actions, d.claimBase())
	}
	return d.to(StepMerge, nil, actions...)
}

// redBase is the reason of a handover for a red head on a red base.
func (d *decider) redBase() string {
	return fmt.Sprintf("the checks of %s failed, and the checks of the base %s %s", d.st.Head, d.policy.Base, baseRedToo)
}

// The ends of the reasons for a red head on a base that is, or was, red.
const (
	baseRedToo     = "are red too"
	baseStayingRed = "were red too and have not turned green"
)

// ForRedBase reports whether the reason of a handover is a red base. What a
// flow adds to such a reason follows a semicolon.
func ForRedBase(reason string) bool {
	reason, _, _ = strings.Cut(reason, ";")
	return strings.HasPrefix(reason, "the checks of ") &&
		(strings.HasSuffix(reason, " "+baseRedToo) || strings.HasSuffix(reason, " "+baseStayingRed))
}

// askAgainForBase sets the timer that asks for the merge again, at the latest
// when the wait for the base ends. The read before it worked, so failed calls
// are counted anew: a long wait makes many.
func (d *decider) askAgainForBase() Action {
	d.st.MergeFailures = 0
	d.st.BaseAt = d.ev.Time.Add(BaseRetryDelay).UTC()
	if end := d.st.BaseDeadline; !d.st.BaseExpired && end.After(d.ev.Time) && end.Before(d.st.BaseAt) {
		d.st.BaseAt = end
	}
	return Action{Kind: ActionTimer, Name: TimerBase, At: d.st.BaseAt}
}

// waitForChecks moves to the step and sets the timer of the wait for the
// checks of the head, besides the other actions.
func (d *decider) waitForChecks(step string, others ...Action) Decision {
	d.st.Deadline = d.ev.Time.Add(time.Duration(d.checksTimeoutMinutes()) * time.Minute).UTC()
	return d.to(step, nil, append([]Action{{Kind: ActionTimer, Name: TimerChecks, At: d.st.Deadline}}, others...)...)
}

// checksTimeoutMinutes is the wait for the checks of a head.
func (d *decider) checksTimeoutMinutes() int {
	if m := d.policy.ChecksTimeoutMinutes; m > 0 {
		return m
	}
	return DefaultChecksTimeoutMinutes
}

// reviewOff says whether the policy switches the review off.
func (d *decider) reviewOff() bool { return slices.Contains(d.policy.StepsOff, StepReview) }

// takeEarlyChecks adopts the conclusion that arrived before the result for the
// head the result names, and drops the conclusions of every other head.
func (d *decider) takeEarlyChecks() {
	if c := d.st.EarlyChecks[d.st.Head]; c != "" {
		d.st.Checks = c
	}
	d.st.EarlyChecks = nil
}

// unreviewed follows the pull request of the implement session with review
// off: a handover once the checks of its head are known, else the wait for
// them.
func (d *decider) unreviewed() Decision {
	if d.st.Checks != "" {
		return d.handoverUnreviewed()
	}
	return d.waitForChecks(StepChecks)
}

// handoverUnreviewed hands the unreviewed pull request to a person, who
// merges it or not. The reason names the state of the checks: green, red or,
// while unknown, timed out.
func (d *decider) handoverUnreviewed() Decision {
	var checks string
	switch d.st.Checks {
	case "success":
		checks = "are green"
	case "":
		checks = fmt.Sprintf("timed out after %d minutes", d.checksTimeoutMinutes())
	default:
		checks = "are red"
	}
	return d.handover(CodeReviewOff, fmt.Sprintf("review is off, a person decides on the merge of #%d; the checks of %s %s",
		d.st.Pull, d.st.Head, checks))
}

// requestMerge asks the dispatcher to merge the approved head. The dispatcher
// reads the pull request once right before the merge and judges the gates by
// that read; the flow learns the outcome as an event.
func (d *decider) requestMerge() Decision {
	if d.reviewOff() {
		return d.handover(CodeSwitchedOff, "review is off; the dispatcher does not merge")
	}
	method := d.policy.MergeMethod
	if method == "" {
		method = DefaultMergeMethod
	}
	d.st.Request, d.st.RetryAt, d.st.BaseAt = d.ev.Position, time.Time{}, time.Time{}
	d.st.Claim, d.st.Read = 0, 0 // the read before the merge looks for a conflict itself
	gates := slices.Clone(mergeGates)
	for _, gate := range d.policy.Gates {
		if !slices.Contains(gates, gate) {
			gates = append(gates, gate)
		}
	}
	return d.to(StepMerge, nil, Action{
		Kind: ActionMerge, Pull: d.st.Pull, Head: d.st.Approved, Gates: gates, Method: method,
		Protected: d.protectedMerge(), Pictures: d.pictures(), Looked: d.looked(),
	})
}

// merged ends the item: GitHub reports its pull request merged.
func (d *decider) merged() Decision {
	d.st.Job = nil
	d.leaveMerge()
	return d.to(StepMerged, nil)
}

// timer follows a timer of the merge and checks steps: when the checks have
// not finished by their deadline, one last read decides, with review off the
// item is handed over; a failed merge, and one that waits for the base, is asked
// for again. A timer the state no longer holds is skipped.
func (d *decider) timer() Decision {
	var t Timer
	if err := json.Unmarshal(d.ev.Payload, &t); err != nil {
		return d.stay()
	}
	switch {
	case t.Name == TimerChecks && !d.st.Deadline.IsZero() && t.At.Equal(d.st.Deadline):
		if d.st.Checks != "" {
			return d.stay()
		}
		if d.item.Step == StepChecks {
			return d.handoverUnreviewed()
		}
		d.st.Expired = true
		return d.requestMerge()
	case t.Name == TimerMergeRetry && !d.st.RetryAt.IsZero() && t.At.Equal(d.st.RetryAt):
		return d.requestMerge()
	case t.Name == TimerBase && !d.st.BaseAt.IsZero() && t.At.Equal(d.st.BaseAt):
		if !t.At.Before(d.st.BaseDeadline) {
			d.st.BaseExpired = true
		}
		return d.requestMerge()
	}
	return d.stay()
}

// mergeOutcome follows the outcome of a merge action. A merge done ends the
// item whichever request it answers; the other outcomes count only for the
// request in flight.
func (d *decider) mergeOutcome() Decision {
	var o MergeOutcome
	if err := json.Unmarshal(d.ev.Payload, &o); err != nil || o.Pull != d.st.Pull {
		return d.stay()
	}
	if d.ev.Type == EventMergeDone {
		return d.merged()
	}
	if o.Request != d.st.Request {
		return d.stay()
	}
	d.st.Request = 0
	if d.ev.Type == EventMergeFailed {
		return d.mergeFailed(o)
	}
	switch o.Reason {
	case RefusedHeadChanged:
		if o.Head == "" {
			return d.handover(CodeHeadUnknown, "the merge found a new head and did not name it")
		}
		d.moveHead(o.Head)
		return d.review()
	case RefusedChecksPending:
		d.st.Checks = ""
		if d.st.Expired {
			return d.repair(causeChecks, fmt.Sprintf("the checks of %s did not finish within %d minutes", d.st.Head, d.checksTimeoutMinutes()))
		}
		var again []Action
		if !d.st.BaseDeadline.IsZero() {
			// The checks of the head run again while the merge waits for the
			// base. The log has each conclusion of a head once, so no event
			// may say that they failed again: keep asking.
			again = append(again, d.askAgainForBase())
		}
		if d.st.Deadline.IsZero() {
			return d.waitForChecks(StepMerge, again...)
		}
		return d.to(StepMerge, nil, again...)
	case RefusedChecksFailed:
		d.st.Checks = "failure"
		waiting := !d.st.BaseDeadline.IsZero()
		switch {
		case d.version < 4 && o.BaseChecks == "failure":
			return d.handover(CodeBaseRed, d.redBase())
		case d.version >= 4 && (o.BaseChecks == "failure" || (waiting && o.BaseChecks == "")):
			// A base whose checks run again is not green yet. Without a wait an
			// unknown base is none to wait for: it may have no checks at all.
			return d.waitForBase(o)
		case waiting:
			return d.fix("- the checks of " + d.st.Head + " ended failure. Those of " + d.policy.Base +
				" were red too and are green now: when the failure came from there, merge " + d.policy.Base + " into " + d.st.Branch + "\n")
		}
		return d.fix("- the checks of " + d.st.Head + " ended failure\n")
	case RefusedConflict:
		if d.version >= 2 {
			d.st.Settled = d.st.Approved
			return d.solveConflict()
		}
		return d.fix("- the pull request conflicts with " + d.policy.Base + "; merge " + d.policy.Base +
			" into " + d.st.Branch + " and resolve the conflict\n")
	case RefusedClosed:
		return d.closed()
	case RefusedNoPictures:
		return d.withoutPictures(o.Error)
	case RefusedPicturesUnseen:
		if d.version >= 13 {
			return d.unseenPictures(o.Error)
		}
	}
	reason := "the merge was refused: " + o.Reason
	if o.Error != "" {
		reason += ": " + o.Error
	}
	code := CodeMergeRefused
	switch o.Reason {
	case RefusedWorkflowFiles:
		code = CodeWorkflowFiles
	case RefusedProtectedPath:
		code = CodeProtectedPath
		if d.version >= 14 {
			d.st.Protected = d.st.Approved
		}
	}
	return d.handover(code, reason)
}

// mergeFailed counts a failed merge call: it is asked for again after
// MergeRetryDelay until the policy's attempts are used.
func (d *decider) mergeFailed(o MergeOutcome) Decision {
	d.st.MergeFailures++
	attempts := d.policy.MergeAttempts
	if attempts <= 0 {
		attempts = DefaultMergeAttempts
	}
	if d.st.MergeFailures >= attempts {
		return d.repair(causeMerge, fmt.Sprintf("the merge of #%d failed %d times; last: %s", d.st.Pull, d.st.MergeFailures, o.Error))
	}
	d.st.RetryAt = d.ev.Time.Add(MergeRetryDelay).UTC()
	return d.to(StepMerge, nil, Action{Kind: ActionTimer, Name: TimerMergeRetry, At: d.st.RetryAt})
}

// moveHead records a new head; its checks are not known yet.
func (d *decider) moveHead(head string) {
	if head != d.st.Head {
		d.st.Head, d.st.Checks = head, ""
	}
}

// pullEvent follows the pull request of the item: a new head, its checks, a
// merge and a close without a merge. Events of another pull request are
// skipped.
func (d *decider) pullEvent() Decision {
	var p pullPayload
	if err := json.Unmarshal(d.ev.Payload, &p); err != nil {
		return d.stay()
	}
	if d.st.Pull == 0 && d.ev.Type == EventChecksCompleted && p.Head != "" && p.Conclusion != "" {
		if d.st.EarlyChecks == nil {
			d.st.EarlyChecks = map[string]string{}
		}
		d.st.EarlyChecks[p.Head] = p.Conclusion
		return d.to(d.item.Step, nil)
	}
	if d.st.Pull == 0 && d.version >= 3 && d.follow(p) {
		return d.to(d.item.Step, nil)
	}
	if d.st.Pull == 0 || p.Pull != d.st.Pull {
		return d.stay()
	}
	switch d.ev.Type {
	case EventPullClosed:
		return d.closed()
	case EventPullMerged:
		return d.merged()
	case EventPullHeadChanged:
		if p.Head == "" || p.Head == d.st.Head {
			return d.stay()
		}
		d.moveHead(p.Head)
		if p.HeadRef != "" {
			d.st.Branch = p.HeadRef
		}
		if d.item.Step == StepMerge {
			return d.review()
		}
		return d.to(d.item.Step, nil)
	case EventChecksCompleted:
		if p.Head != d.st.Head || p.Conclusion == d.st.Checks {
			return d.stay()
		}
		d.st.Checks = p.Conclusion
		if d.item.Step == StepChecks && p.Conclusion != "" {
			return d.handoverUnreviewed()
		}
		if d.item.Step == StepMerge {
			// The read before the merge confirms the checks: green ones are
			// merged, red ones are judged with those of the base.
			return d.requestMerge()
		}
		return d.to(d.item.Step, nil)
	}
	return d.stay()
}

// closed hands the item over: its pull request was closed without a merge. v3
// forgets the pull request, so an item given back starts a new one.
func (d *decider) closed() Decision {
	reason := fmt.Sprintf("pull request #%d was closed without a merge", d.st.Pull)
	if d.version >= 3 {
		d.forgetPull()
	}
	return d.handover(CodePullClosed, reason)
}

func (d *decider) forgetPull() {
	d.st.Pull, d.st.Head, d.st.Checks, d.st.Approved, d.st.Settled = 0, "", "", "", ""
	d.st.Reproduction = nil
	d.st.Branch = d.ownBranch()
}

// follow keeps the pull request GitHub shows for the item while no session
// has named one. It reports whether the event changed what is kept.
func (d *decider) follow(p pullPayload) bool {
	switch d.ev.Type {
	case EventPullOpened, EventPullHeadChanged:
		if p.Pull <= 0 || p.Head == "" {
			return false
		}
		d.st.Opened = &openedPull{Pull: p.Pull, Head: p.Head, Branch: p.HeadRef}
		return true
	case EventPullClosed:
		if d.st.Opened != nil && d.st.Opened.Pull == p.Pull {
			d.st.Opened = nil
			return true
		}
	}
	return false
}

// handedOver follows an item a person has: v3 keeps what is known of its pull
// request, ends the item when the person merges it, and goes on when the
// person gives it back. Nothing else moves it.
func (d *decider) handedOver() Decision {
	if d.version >= 4 {
		switch d.ev.Type {
		case EventItemAccepted:
			return d.acceptedAgain()
		case EventJobResult, EventJobLeaseLost, EventJobDropped:
			return d.sessionEnded()
		}
	}
	switch d.ev.Type {
	case EventItemResumed:
		if d.ev.Source != SourceDispatcher {
			return d.stay()
		}
		if d.st.Withdrawn {
			return d.stay()
		}
		return d.startAgain()
	case EventPathsAllowed:
		return d.pathsAllowed()
	case EventMergeDone:
		// A merge asked for before the handover may still have happened.
		return d.mergeOutcome()
	case EventPullOpened, EventPullHeadChanged, EventChecksCompleted, EventPullClosed, EventPullMerged:
	default:
		return d.stay()
	}
	var p pullPayload
	if err := json.Unmarshal(d.ev.Payload, &p); err != nil || p.Pull <= 0 {
		return d.stay()
	}
	switch d.ev.Type {
	case EventPullMerged:
		// Whichever pull request of the item the person merged.
		d.st.Pull, d.st.Opened = p.Pull, nil
		if p.Head != "" {
			d.moveHead(p.Head)
		}
		return d.merged()
	case EventPullOpened:
		// A person who opens another pull request replaces the one before.
		if p.Head == "" {
			return d.stay()
		}
		d.forgetPull()
		d.follow(p)
		return d.to(d.item.Step, nil)
	case EventPullClosed:
		if d.st.Pull != 0 && p.Pull == d.st.Pull {
			d.forgetPull()
			return d.to(d.item.Step, nil)
		}
	}
	return d.pullEvent()
}

// ended follows an item whose issue was closed. An acceptance of the reopened
// issue starts it anew, with new budgets; from v3 on an open pull request is
// reviewed first, and until then it is followed as after a handover. A result
// of an old session changes nothing.
func (d *decider) ended() Decision {
	if d.ev.Type == EventItemAccepted {
		var p acceptedPayload
		if err := json.Unmarshal(d.ev.Payload, &p); err != nil {
			return d.stay()
		}
		if d.version < 3 {
			d.reset, d.item.SessionsUsed = true, 0
			return d.accepted()
		}
		d.st.Withdrawn, d.st.Again, d.st.Running, d.st.RequiredTags = false, false, false, p.RequiredTags
		d.keepTouches(p)
		return d.resumed()
	}
	if d.version < 3 {
		return d.stay()
	}
	switch d.ev.Type {
	case EventPullOpened, EventPullHeadChanged, EventChecksCompleted, EventPullClosed, EventPullMerged, EventMergeDone:
		return d.handedOver()
	}
	return d.stay()
}

// withdrawn follows an issue that was taken back: the item is handed over, and
// a session no worker has taken yet is dropped. A merge that was asked for may
// have happened already: its outcome is waited for, and the dispatcher refuses
// it when it has not. An item a person has already stays as it is.
func (d *decider) withdrawn() Decision {
	d.st.Withdrawn, d.st.Again = true, false
	var dec Decision
	switch {
	case d.item.Step == StepHandover:
		dec = d.to(StepHandover, nil)
	case d.item.Step == StepMerge && d.st.Request != 0:
		return d.to(StepMerge, nil)
	default:
		dec = d.handover(CodeWithdrawn, withdrawnReason)
	}
	if d.st.Running {
		dec.Actions = append(dec.Actions, Action{Kind: ActionDropJob})
	}
	return dec
}

// withdrawnReason is the reason of a handover after a withdrawal. The event
// does not say which of them it was.
const withdrawnReason = "the issue was taken back: it was closed, lost its accept label, got a skip label, or its text changed. " +
	"The branch and the pull request stay; accepting the issue again starts the item anew"

// stopping follows an item in the merge step whose issue was taken back while
// a merge was asked for. Only the outcome of that merge moves it.
func (d *decider) stopping() Decision {
	switch d.ev.Type {
	case EventItemAccepted:
		return d.acceptedAgain()
	case EventMergeDone:
		return d.merged()
	case EventMergeRefused, EventMergeFailed:
		var o MergeOutcome
		if err := json.Unmarshal(d.ev.Payload, &o); err != nil || o.Request != d.st.Request {
			return d.stay()
		}
		d.st.Request = 0
		if d.st.Again {
			return d.startAgain()
		}
		return d.handover(CodeWithdrawn, withdrawnReason)
	}
	var p pullPayload
	if err := json.Unmarshal(d.ev.Payload, &p); err != nil || d.st.Pull == 0 || p.Pull != d.st.Pull {
		return d.stay()
	}
	switch d.ev.Type {
	case EventPullMerged:
		return d.merged()
	case EventPullClosed:
		d.forgetPull()
	case EventPullHeadChanged:
		if p.Head != "" {
			d.moveHead(p.Head)
		}
		if p.HeadRef != "" {
			d.st.Branch = p.HeadRef
		}
	case EventChecksCompleted:
		if p.Head == d.st.Head {
			d.st.Checks = p.Conclusion
		}
	default:
		return d.stay()
	}
	return d.to(StepMerge, nil)
}

// acceptedAgain starts an item anew whose issue was accepted after it had been
// taken back, whatever the item was handed over for.
func (d *decider) acceptedAgain() Decision {
	var p acceptedPayload
	if err := json.Unmarshal(d.ev.Payload, &p); err != nil || !d.st.Withdrawn {
		return d.stay()
	}
	d.st.Withdrawn, d.st.RequiredTags = false, p.RequiredTags
	d.keepTouches(p)
	return d.startAgain()
}

// sessionEnded follows the end of a session that was in flight at the
// handover. Its result starts nothing by itself; what it pushed is kept, so an
// item that starts anew reviews it.
func (d *decider) sessionEnded() Decision {
	if !d.st.Running || d.ev.Source != SourceDispatcher {
		return d.stay()
	}
	d.st.Running = false
	var p resultPayload
	var r sessionResult
	if json.Unmarshal(d.ev.Payload, &p) == nil && p.Outcome == "succeeded" &&
		json.Unmarshal(p.Result, &r) == nil && r.HeadCommit != "" {
		if d.st.Pull == 0 && r.Number > 0 {
			d.st.Pull, d.st.Opened = r.Number, nil
			d.moveHead(r.HeadCommit)
			d.takeEarlyChecks()
		} else if d.st.Pull != 0 && (r.Number == 0 || r.Number == d.st.Pull) {
			d.moveHead(r.HeadCommit)
		}
		// The review of an item that starts anew is told what was named.
		if d.reproduces() {
			if reproduction, missing := readReproduction(r.Reproduction); missing == "" {
				d.st.Reproduction = reproduction
			}
		}
	}
	if d.st.Again {
		return d.startAgain()
	}
	return d.to(StepHandover, nil)
}

// startAgain starts an item anew, or waits until the session or the merge in
// flight has ended.
func (d *decider) startAgain() Decision {
	if d.st.Running || (d.item.Step == StepMerge && d.st.Request != 0) {
		d.st.Again = true
		return d.to(d.item.Step, nil)
	}
	d.st.Again = false
	return d.resumed()
}

// adoptOpened takes the pull request GitHub showed for an item no session named
// one for, and reports whether there was one.
func (d *decider) adoptOpened() bool {
	o := d.st.Opened
	if d.st.Pull != 0 || o == nil {
		return false
	}
	d.st.Pull, d.st.Opened = o.Pull, nil
	if o.Branch != "" {
		d.st.Branch = o.Branch
	}
	d.moveHead(o.Head)
	d.takeEarlyChecks()
	return true
}

// resumed goes on with an item a person gave back or accepted again: with a
// review of the head of its pull request, or from the start when none is open.
// The budgets start anew, and what was approved before is reviewed in full.
func (d *decider) resumed() Decision {
	d.reset, d.item.SessionsUsed = true, 0
	d.st.Job, d.st.Read, d.st.Cancelled, d.st.Conflicts, d.st.Solving = nil, 0, 0, 0, false
	d.st.Failure, d.st.Unproven, d.st.Unreproduced = "", "", ""
	d.st.Looked, d.st.Unseen = nil, ""
	d.st.Approved, d.st.Settled, d.st.SentBack, d.st.Protected = "", "", nil, ""
	d.st.Repair, d.st.Repaired, d.st.RepairSessions, d.st.RepairNote = nil, nil, 0, ""
	d.st.FixFrom, d.st.FixAsked, d.st.Unchanged = "", false, false
	d.leaveMerge()
	d.adoptOpened()
	var dec Decision
	switch {
	case d.st.Pull == 0:
		d.forgetPull()
		dec = d.start(StepImplement, RoleImplement, d.st.Branch, resultPullRequest, "")
	case d.reviewOff():
		dec = d.unreviewed()
	default:
		dec = d.review()
	}
	if dec.Step != StepHandover && d.item.Step == StepHandover {
		dec.Actions = append(dec.Actions, Action{Kind: ActionResume})
	}
	return dec
}
