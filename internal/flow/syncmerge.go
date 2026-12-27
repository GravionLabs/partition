// The flow "sync" v2 (#448): the pull request of the session is reviewed by a
// session of its own, and the dispatcher merges the commit that review approved
// into the release branch with a merge commit. Whatever keeps it from that goes
// to a person.

package flow

import (
	"encoding/json"
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
)

// RoleSyncReview is the role of the session that judges the solution of a
// conflict.
const RoleSyncReview = KindSync + "-review"

// EventSyncLeft says that the pull request of a sync task is left to a person;
// its payload is a SyncLeft.
const EventSyncLeft = "task.sync_left"

// RefusedNotTheSync refuses the merge of a pull request that is not the one the
// session of a sync was asked for: another branch or base, or without one of
// both heads of the conflict.
const RefusedNotTheSync = "not_the_sync"

// SyncMerge says of a merge action that it merges the solution of a conflict.
// Only the flow of a sync sets it, see SyncMerger.
type SyncMerge struct {
	// Base is the release branch, Branch that of the pull request.
	Base   string `json:"base"`
	Branch string `json:"branch"`
	// Release and Default are the heads of the release and the default branch
	// that the pull request has to contain. A workflow file that is that of
	// Default does not leave the merge to a person.
	Release string `json:"release"`
	Default string `json:"default"`
}

// SyncLeft is the payload of EventSyncLeft.
type SyncLeft struct {
	Pull int    `json:"pull"`
	Why  string `json:"why"`
}

// SyncMerger is implemented by the flow whose merge actions have a Sync. No
// other flow of a task may merge, and no other flow may set it.
type SyncMerger interface {
	MergesSync()
}

var fullCommit = regexp.MustCompile(`^([0-9a-f]{40}|[0-9a-f]{64})$`)

// Sync is the flow "sync" v2. Until the session of the conflict has its pull
// request it decides like v1.
type Sync struct{}

// Name implements Flow.
func (Sync) Name() string { return KindSync }

// Version implements Flow.
func (Sync) Version() int { return 2 }

// TaskKind implements TaskFlow.
func (Sync) TaskKind() string { return KindSync }

// MergesSync implements SyncMerger.
func (Sync) MergesSync() {}

// Roles implements Flow.
func (Sync) Roles() []string { return []string{KindSync, RoleSyncReview} }

// Subscribes implements Flow.
func (Sync) Subscribes() []string {
	return append(Task{Kind: KindSync}.Subscribes(), EventTimerFired, EventMergeDone, EventMergeRefused, EventMergeFailed)
}

// Decide implements Flow.
func (s Sync) Decide(item Item, ev Event, policy Policy) Decision {
	stay := Decision{Step: item.Step}
	v1 := Task{Kind: KindSync}
	switch item.Step {
	case StepNew:
		return s.begin(item, ev, policy)
	case StepRunning, StepReview, StepMerge:
	default:
		return stay
	}
	if ev.Source != SourceDispatcher {
		return stay
	}
	var st taskState
	if len(item.State) > 0 {
		if err := json.Unmarshal(item.State, &st); err != nil {
			return v1.end(item, ev, st, StepFailed, "the state of the task cannot be read: "+err.Error())
		}
	}
	switch item.Step {
	case StepRunning:
		if ev.Type == EventJobResult && st.Job != nil {
			return s.opened(item, ev, st, policy)
		}
		// v1 knows none of the events of a merge.
		return v1.Decide(item, ev, policy)
	case StepReview:
		return s.review(item, ev, st, policy)
	}
	return s.merge(item, ev, st, policy)
}

// begin is v1 with the heads of the conflict, which the cause names, kept in
// the state.
func (Sync) begin(item Item, ev Event, policy Policy) Decision {
	v1 := Task{Kind: KindSync}
	d := v1.Decide(item, ev, policy)
	if d.Step != StepRunning {
		return d
	}
	var request TaskRequest
	var st taskState
	if json.Unmarshal(ev.Payload, &request) != nil || json.Unmarshal(d.State, &st) != nil {
		return v1.end(item, ev, taskState{}, StepFailed, "the request of the task cannot be read")
	}
	cause := strings.Split(request.Cause, "/")
	if len(cause) != 3 || !fullCommit.MatchString(cause[1]) || !fullCommit.MatchString(cause[2]) {
		return v1.end(item, ev, taskState{}, StepFailed, "the request of the task does not name both heads of the conflict")
	}
	st.Sync = &SyncMerge{Base: request.Base, Branch: request.Ref, Release: cause[1], Default: cause[2]}
	out := v1.to(item, ev, st, StepRunning, *st.Job)
	out.Actions = d.Actions
	return out
}

// opened follows the session of the conflict: its pull request gets a review.
func (s Sync) opened(item Item, ev Event, st taskState, policy Policy) Decision {
	v1 := Task{Kind: KindSync}
	var p resultPayload
	var r sessionResult
	if json.Unmarshal(ev.Payload, &p) != nil || p.Outcome != "succeeded" ||
		json.Unmarshal(p.Result, &r) != nil || r.Number <= 0 || !fullCommit.MatchString(r.HeadCommit) || st.Sync == nil {
		// Every other end is one of v1, which takes no head that is no commit.
		d := v1.Decide(item, ev, policy)
		if d.Step == StepDone {
			return v1.end(item, ev, st, StepFailed, "the session gave no pull request")
		}
		return d
	}
	if st.Dropping {
		return v1.end(item, ev, st, StepDropped, "")
	}
	st.Pull, st.Head, st.Cancelled = r.Number, r.HeadCommit, 0
	prompt := policy.Prompt(RoleSyncReview)
	if prompt == "" {
		return s.leave(item, ev, st, "the policy has no prompt for "+RoleSyncReview)
	}
	job := Job{
		Role: RoleSyncReview, PromptVersion: policy.PromptVersions[RoleSyncReview],
		Prompt: strings.NewReplacer("{repo}", item.Repo, "{pull}", strconv.Itoa(st.Pull), "{head}", st.Head,
			"{base}", st.Sync.Base, "{release}", st.Sync.Release, "{default}", st.Sync.Default).Replace(prompt),
		Ref: st.Head, Base: st.Sync.Base, Tier: policy.StrongTier, Harness: policy.Harness,
		ResultSchema: resultVerdict, RequiredTags: st.Job.RequiredTags, User: policy.User, Priority: PriorityTask,
	}
	if o, ok := policy.Roles[RoleSyncReview]; ok {
		if o.Tier != "" {
			job.Tier = o.Tier
		}
		if o.Harness != "" {
			job.Harness = o.Harness
		}
		job.Model = o.Model
	}
	st.Job = &job
	return v1.to(item, ev, st, StepReview, job)
}

// review follows the review session. It does not count against the budget,
// which is that of the sessions that resolve conflicts, so its lost leases are
// counted here.
func (s Sync) review(item Item, ev Event, st taskState, policy Policy) Decision {
	stay := Decision{Step: item.Step}
	v1 := Task{Kind: KindSync}
	if st.Job == nil || st.Sync == nil {
		return stay
	}
	switch ev.Type {
	case EventTaskDropped:
		st.Dropping = true
		d := v1.to(item, ev, st, StepReview)
		d.Actions = []Action{{Kind: ActionDropJob}}
		return d
	case EventJobDropped:
		if !st.Dropping {
			return stay
		}
		return v1.end(item, ev, st, StepDropped, "")
	case EventJobLeaseLost:
		st.Lost++
		switch {
		case st.Dropping:
			return v1.end(item, ev, st, StepDropped, "")
		case st.Lost >= policy.Budget:
			return s.leave(item, ev, st, fmt.Sprintf("the lease of the review was lost %d times", st.Lost))
		}
		return v1.to(item, ev, st, StepReview, *st.Job)
	case EventJobResult:
	default:
		return stay
	}
	var p resultPayload
	if err := json.Unmarshal(ev.Payload, &p); err != nil {
		return s.leave(item, ev, st, "the result of the review cannot be read")
	}
	if st.Dropping {
		return v1.end(item, ev, st, StepDropped, "")
	}
	if p.Outcome == "cancelled" {
		st.Cancelled++
		if st.Cancelled >= MaxCancelled {
			return s.leave(item, ev, st, fmt.Sprintf("%d reviews in a row were cancelled", st.Cancelled))
		}
		return v1.to(item, ev, st, StepReview, *st.Job)
	}
	var r sessionResult
	switch {
	case p.Outcome != "succeeded":
		return s.leave(item, ev, st, "the review ended "+p.Outcome)
	case json.Unmarshal(p.Result, &r) != nil || (r.Verdict != "approve" && r.Verdict != "changes"):
		return s.leave(item, ev, st, "the review gave no verdict")
	case r.Verdict == "changes":
		return s.leave(item, ev, st, "the review asked for changes")
	case r.Commit != st.Head:
		return s.leave(item, ev, st, "the review approved another commit than "+st.Head)
	}
	return s.requestMerge(item, ev, st, policy)
}

// requestMerge asks for the merge of the approved head. The method is merge,
// whatever the policy says: the release branch keeps both heads.
func (Sync) requestMerge(item Item, ev Event, st taskState, policy Policy) Decision {
	st.Job, st.Request, st.RetryAt = nil, ev.Position, time.Time{}
	gates := slices.Clone(mergeGates)
	for _, gate := range policy.Gates {
		if !slices.Contains(gates, gate) {
			gates = append(gates, gate)
		}
	}
	d := Task{Kind: KindSync}.to(item, ev, st, StepMerge)
	d.Actions = []Action{{Kind: ActionMerge, Pull: st.Pull, Head: st.Head, Gates: gates, Method: "merge", Sync: st.Sync}}
	return d
}

// retryMerge asks for the merge again after MergeRetryDelay, at the latest when
// the wait for the checks ends.
func (Sync) retryMerge(item Item, ev Event, st taskState) Decision {
	st.RetryAt = ev.Time.Add(MergeRetryDelay).UTC()
	if !st.Deadline.IsZero() && !st.Expired && st.Deadline.After(ev.Time) && st.Deadline.Before(st.RetryAt) {
		st.RetryAt = st.Deadline
	}
	d := Task{Kind: KindSync}.to(item, ev, st, StepMerge)
	d.Actions = []Action{{Kind: ActionTimer, Name: TimerMergeRetry, At: st.RetryAt}}
	return d
}

// merge follows the merge. No event says that the checks of the pull request of
// a task have finished, so a merge whose checks still run is asked for again
// until the timeout of the checks has passed.
func (s Sync) merge(item Item, ev Event, st taskState, policy Policy) Decision {
	stay := Decision{Step: item.Step}
	v1 := Task{Kind: KindSync}
	// No wait counts the time the repository was paused.
	if paused := ev.PausedSeconds - st.PausedSeconds; paused > 0 {
		if !st.Deadline.IsZero() {
			st.Deadline = st.Deadline.Add(time.Duration(paused) * time.Second)
		}
		st.PausedSeconds = ev.PausedSeconds
	}
	switch ev.Type {
	case EventTaskDropped:
		return v1.end(item, ev, st, StepDropped, "")
	case EventTimerFired:
		var t Timer
		if json.Unmarshal(ev.Payload, &t) != nil || st.RetryAt.IsZero() || !t.At.Equal(st.RetryAt) {
			return stay
		}
		st.Expired = !st.Deadline.IsZero() && !ev.Time.Before(st.Deadline)
		return s.requestMerge(item, ev, st, policy)
	case EventMergeDone, EventMergeRefused, EventMergeFailed:
	default:
		return stay
	}
	var o MergeOutcome
	if json.Unmarshal(ev.Payload, &o) != nil || o.Pull != st.Pull {
		return stay
	}
	if ev.Type == EventMergeDone {
		return v1.end(item, ev, st, StepDone, "")
	}
	if o.Request != st.Request {
		return stay
	}
	st.Request = 0
	minutes := policy.ChecksTimeoutMinutes
	if minutes <= 0 {
		minutes = DefaultChecksTimeoutMinutes
	}
	switch {
	case ev.Type == EventMergeFailed:
		st.Failures++
		attempts := policy.MergeAttempts
		if attempts <= 0 {
			attempts = DefaultMergeAttempts
		}
		if st.Failures >= attempts {
			return s.leave(item, ev, st, fmt.Sprintf("the merge failed %d times; last: %s", st.Failures, o.Error))
		}
		return s.retryMerge(item, ev, st)
	case o.Reason == RefusedChecksPending && st.Expired:
		return s.leave(item, ev, st, fmt.Sprintf("the checks of %s did not finish within %d minutes", st.Head, minutes))
	case o.Reason == RefusedChecksPending:
		st.Failures = 0
		if st.Deadline.IsZero() {
			st.Deadline = ev.Time.Add(time.Duration(minutes) * time.Minute).UTC()
			st.PausedSeconds = ev.PausedSeconds
		}
		return s.retryMerge(item, ev, st)
	case o.Reason == RefusedChecksFailed:
		return s.leave(item, ev, st, "the checks of "+st.Head+" failed")
	}
	why := "the merge was refused: " + o.Reason
	if o.Error != "" {
		why += ": " + o.Error
	}
	return s.leave(item, ev, st, why)
}

// leave ends the task as failed with its pull request left to a person.
func (Sync) leave(item Item, ev Event, st taskState, why string) Decision {
	payload, err := json.Marshal(SyncLeft{Pull: st.Pull, Why: why})
	if err != nil {
		panic(err) // a number and a string
	}
	d := Task{Kind: KindSync}.end(item, ev, st, StepFailed, why)
	d.Events = append(d.Events, NewEvent{Type: EventSyncLeft, Key: "sync_left", Payload: payload})
	return d
}

// Describe implements Describer.
func (Sync) Describe() Description {
	d := Task{Kind: KindSync}.Describe()
	d.Steps = []Step{
		{Name: StepNew, Kind: StepKindStart},
		{Name: StepRunning, Kind: StepKindSession, Role: KindSync},
		{Name: StepReview, Kind: StepKindSession, Role: RoleSyncReview},
		{Name: StepMerge, Kind: StepKindMerge},
		{Name: StepDone, Kind: StepKindEnd},
		{Name: StepFailed, Kind: StepKindEnd},
		{Name: StepDropped, Kind: StepKindEnd},
	}
	d.Transitions = []Transition{
		mainWay(StepNew, StepRunning, "the task is requested"),
		mainWay(StepRunning, StepReview, "the session opened a pull request"),
		mainWay(StepReview, StepMerge, "the review approved the commit"),
		mainWay(StepMerge, StepDone, "merged into the release branch"),
		trouble(StepNew, StepFailed, "the task cannot be started"),
		trouble(StepRunning, StepFailed, "the session failed, gave no result or ran out of tries"),
		trouble(StepRunning, StepDropped, "the task was taken back"),
		trouble(StepReview, StepFailed, "not approved; a person is asked"),
		trouble(StepReview, StepDropped, "the task was taken back"),
		trouble(StepMerge, StepFailed, "not merged; a person is asked"),
		trouble(StepMerge, StepDropped, "the task was taken back"),
	}
	return d
}
