// Package flow holds the exchangeable flow of ADR 0004 and the flows.
//
// A flow is a pure function: the state of an item, the next event of the item
// and the policy in, a decision out. It calls neither GitHub nor the store,
// reads no clock and draws no random number; time comes with the event. The
// dispatcher stores the decision and enqueues its jobs in one transaction.
//
// The inputs and outputs (Item, Event, Policy, Decision) are JSON and are
// described by the schemas in schema/flow, so a flow in another language can
// be held to the same fixtures in testdata/flow.
package flow

import (
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"slices"
	"time"

	"github.com/GravionLabs/partition/internal/protocol"
)

// StepNew is the step of an item no event has moved yet. Every flow starts
// there.
const StepNew = "new"

// Kinds of an Action.
const (
	ActionMerge    = "merge"
	ActionHandover = "handover"
	ActionMirror   = "mirror"
	ActionTimer    = "timer"
	// ActionReadPull asks whether a pull request conflicts with its base; the
	// answer is the event EventPullRead.
	ActionReadPull = "read_pull"
	// ActionResume takes back what a handover wrote to the tracker.
	ActionResume = "resume"
	// ActionDropJob drops the session of the item that no worker has taken yet;
	// the event EventJobDropped follows. One that runs is left alone.
	ActionDropJob = "drop_job"
	// ActionClaim asks for a name of which one item of a repository has the
	// claim at a time, until At. EventClaimed or EventClaimRefused is the answer;
	// the item that has it already gets it again.
	ActionClaim = "claim"
	// ActionRelease ends the claim of the item on a name at At. It has no answer,
	// and does nothing when another item has the claim.
	ActionRelease = "release"
	// ActionReadBase asks for the commits of the base a release may take; the
	// answer is the event EventBaseRead.
	ActionReadBase = "read_base"
	// ActionStartRun starts the candidate workflow of a release for the commit
	// Head, under the name Name; the answer is the event EventRunStarted. A
	// run of that name that exists is taken instead.
	ActionStartRun = "start_run"
	// ActionReadRun reads the run Run that builds the commit Head; the answer
	// is the event EventRunRead.
	ActionReadRun = "read_run"
	// ActionReadReleaseRun reads the run of the release workflow for the merge
	// commit Head; the answer is EventReleaseRunAnswered.
	ActionReadReleaseRun = "read_release_run"
	// ActionStartTest starts the task that tries the candidate of a release,
	// commit Head, with the cause Name; the answer is the event
	// EventTestStarted.
	ActionStartTest = "start_test"
	// ActionStartCheck starts the task that checks a finished release, at the
	// commit Head, with the cause Name. It has no answer the release decides
	// about: the check never changes the release.
	ActionStartCheck = "start_check"
	// ActionDropTest takes back the task Task, the test of a release that was
	// stopped, unless a worker has it.
	ActionDropTest = "drop_test"
	// ActionWriteFaults writes the faults of the report of a release as issues
	// or comments; its outcome is EventFaultsWritten.
	ActionWriteFaults = "write_faults"
	// ActionFileFaults writes the Faults a repair session reported as issues or
	// comments; Name is ClaimBase when the first is that of a red base. It has
	// no answer and is tried until it is done.
	ActionFileFaults = "file_faults"
	// ActionReadFaults reads the fault issues of a release; its outcome is
	// EventFaultsRead.
	ActionReadFaults = "read_faults"
	// ActionOpenRelease creates the branch Name at the commit Head, unless it
	// is there, and the pull request from it into the default branch; its
	// outcome is EventReleaseOpened.
	ActionOpenRelease = "open_release"
	// ActionReadRelease reads the release pull request Pull of the commit Head
	// and how the default branch differs from it; its outcome is
	// EventReleaseRead.
	ActionReadRelease = "read_release"
	// ActionMergeRelease reads the same once more and merges the pull request
	// with a merge commit when a person approved Head and nothing stands
	// against it; its outcome is EventReleaseMergeAnswered.
	ActionMergeRelease = "merge_release"
	// ActionCloseRelease closes the open pull request of the branch Name with
	// the Reason and deletes the branch. It has no answer and is tried until
	// it is done.
	ActionCloseRelease = "close_release"
)

// MergeMethods are the methods a merge action may name.
var MergeMethods = []string{"merge", "squash", "rebase"}

// Flow decides what follows an event of an item.
type Flow interface {
	// Name is the name the registry and the store know the flow by.
	Name() string
	// Version is stored with every item; an item finishes on the version it
	// started with, and only an open one keeps it registered.
	Version() int
	// Roles lists the roles of the sessions the flow starts.
	Roles() []string
	// Subscribes lists the event types the flow reacts to; the other events
	// of an item are skipped.
	Subscribes() []string
	// Decide returns the decision for the next event of the item. It must be
	// deterministic and free of I/O.
	Decide(item Item, ev Event, policy Policy) Decision
}

// OptionalSteps is implemented by a flow with steps a policy may switch off,
// see Policy.StepsOff. A flow without it has none.
type OptionalSteps interface {
	OptionalSteps() []string
}

// PolicyGates is implemented by a flow whose merge a policy may give more
// gates, see Policy.Gates. A flow without it has none.
type PolicyGates interface {
	PolicyGates() []string
}

// Item is the state of an item as a flow sees it.
type Item struct {
	Repo   string `json:"repo"`
	Number int    `json:"number"`
	// Owner is the user of the item; empty for none.
	Owner        string `json:"owner,omitempty"`
	Step         string `json:"step"`
	SessionsUsed int    `json:"sessions_used"`
	// State is the flow's own state, a JSON object; nil for none.
	State json.RawMessage `json:"state,omitempty"`
}

// Event is one event of the log of an item.
type Event struct {
	Position int64     `json:"position"`
	Source   string    `json:"source"`
	Key      string    `json:"key"`
	Type     string    `json:"type"`
	Time     time.Time `json:"time"`
	// PausedSeconds is how long the repository of the item had been paused up
	// to Time, all its pauses together. No wait of a flow counts that time.
	PausedSeconds int64 `json:"paused_seconds,omitempty"`
	// Payload is a JSON object.
	Payload json.RawMessage `json:"payload"`
}

// Policy is the configuration a flow decides with.
type Policy struct {
	// User is the user whose workers take the jobs of an item with no owner.
	User string `json:"user"`
	// Base is the branch the work is meant for.
	Base    string `json:"base"`
	Harness string `json:"harness"`
	// Tier is the tier of a session before StrongFrom unless the issue names
	// one, StrongTier the one from then on and of every review.
	Tier       string `json:"tier"`
	StrongTier string `json:"strong_tier"`
	// Budget is the number of worker sessions an item may use.
	Budget int `json:"budget"`
	// ConflictBudget is the number of sessions an item may use to solve
	// conflicts with the base; they do not count against Budget. Zero is the
	// default of the flow.
	ConflictBudget int `json:"conflict_budget,omitempty"`
	// StrongFrom is the first session, counted from 1, on the strong tier.
	StrongFrom int `json:"strong_from"`
	// Prompts holds the prompt text per role, and for a decision also the
	// stored PromptParts by name. With PromptsAtJob only those the
	// configuration names; without it, as items accepted before have it, a
	// copy of every prompt of the policy.
	Prompts map[string]string `json:"prompts"`
	// PromptsAtJob has a role without a prompt in Prompts take the default of
	// the running version when its job is made.
	PromptsAtJob bool `json:"prompts_at_job,omitempty"`
	// PromptVersions is the version of each role or part whose prompt in Prompts a
	// person stored. The dispatcher sets it for a decision; it is in no stored
	// policy.
	PromptVersions map[string]int64 `json:"prompt_versions,omitempty"`
	// MergeMethod is merge, squash or rebase; empty is squash.
	MergeMethod string `json:"merge_method,omitempty"`
	// Merge is MergeTrain when the dispatcher merges through a merge train
	// (docs/flow.md#merge-train); empty is MergeDirect. TrainSize and
	// TrainWaitMinutes are set with MergeTrain only.
	Merge            string `json:"merge,omitempty"`
	TrainSize        int    `json:"train_size,omitempty"`
	TrainWaitMinutes int    `json:"train_wait_minutes,omitempty"`
	// ChecksTimeoutMinutes bounds the wait for the checks of an approved
	// head; zero is the default of the flow.
	ChecksTimeoutMinutes int `json:"checks_timeout_minutes,omitempty"`
	// MergeAttempts is the number of merge calls that may fail before the
	// item is handed over; zero is the default of the flow.
	MergeAttempts int `json:"merge_attempts,omitempty"`
	// BaseTimeoutMinutes bounds the wait for a red base to turn green; zero is
	// the default of the flow.
	BaseTimeoutMinutes int `json:"base_timeout_minutes,omitempty"`
	// Roles overrides the tier, harness and model of the sessions of a role.
	Roles map[string]RoleOverride `json:"roles,omitempty"`
	// Gates are gates a merge must pass on top of those of the flow.
	Gates []string `json:"gates,omitempty"`
	// StepsOff are the optional steps of the flow that are switched off.
	StepsOff []string `json:"steps_off,omitempty"`
	// Reproduction is ReproductionRequired when the implement session has to
	// show that its test fails without the fix, else empty; see
	// PolicyReproduction.
	Reproduction string `json:"reproduction,omitempty"`
	// RepeatReview is RepeatReviewChanges when the review after a fix looks at
	// the findings and what changed since, else empty for a full review; see
	// PolicyRepeatReview.
	RepeatReview string `json:"repeat_review,omitempty"`
	// Pictures are the paths whose change needs pictures linked in the pull
	// request; see PolicyPictures and NeedsPictures.
	Pictures []string `json:"pictures,omitempty"`
	// Release is the section release of the repository; only the flow of a
	// release has it.
	Release *ReleaseSettings `json:"release,omitempty"`
}

// RoleOverride is what a policy sets for the sessions of one role; an empty
// field leaves it as the flow has it.
type RoleOverride struct {
	// Tier replaces the tier before StrongFrom, for a review the strong tier.
	Tier    string `json:"tier,omitempty"`
	Harness string `json:"harness,omitempty"`
	// Model is the model the jobs of the role name, whatever their tier;
	// empty leaves it to the tier of the worker.
	Model string `json:"model,omitempty"`
}

// Decision is what a flow decides for one event.
type Decision struct {
	// Step is the next step; the same step for no change.
	Step string `json:"step"`
	// State is the new state; nil leaves it as it is.
	State   json.RawMessage `json:"state,omitempty"`
	Jobs    []Job           `json:"jobs,omitempty"`
	Actions []Action        `json:"actions,omitempty"`
	Events  []NewEvent      `json:"events,omitempty"`
	// ResetSessions counts the sessions of the item anew, from those of this
	// decision on: a person gave the item back.
	ResetSessions bool `json:"reset_sessions,omitempty"`
}

// Job is a session to enqueue.
type Job struct {
	Role         string   `json:"role"`
	Prompt       string   `json:"prompt"`
	Ref          string   `json:"ref"`
	Base         string   `json:"base"`
	Tier         string   `json:"tier"`
	Harness      string   `json:"harness"`
	Model        string   `json:"model,omitempty"`
	ResultSchema string   `json:"result_schema"`
	RequiredTags []string `json:"required_tags,omitempty"`
	User         string   `json:"user"`
	// Counted says whether the session counts against the budget.
	Counted bool `json:"counted"`
	// Priority orders the jobs a worker may take, from PriorityFirst to
	// PriorityLast; zero is PriorityFirst.
	Priority int `json:"priority,omitempty"`
	// PromptVersion is the version of the stored prompt Prompt was made from;
	// zero for a default or a file.
	PromptVersion int64 `json:"prompt_version,omitempty"`
	// PartVersions are the versions of the stored PromptParts that were added
	// to Prompt, by name.
	PartVersions map[string]int64 `json:"part_versions,omitempty"`
}

// Bounds of Job.Priority.
const (
	PriorityFirst = 1
	PriorityLast  = 4
)

// PriorityStart is the priority of a session that starts an item. From it on
// a job carries how many issues wait for its item, which orders the jobs of one
// priority; sessions of an item that has begun keep the order they came in.
const PriorityStart = 3

// Action is a step outside the store: a merge, a handover to a person or its
// end, a mirror of the step to the tracker, a timer, a read of a pull request,
// the end of a job that waits, or a claim and its end.
type Action struct {
	Kind string `json:"kind"`
	// Reason says why a handover happens, Code which kind of reason it is: one
	// of HandoverCodes. A handover recorded before there were codes has none.
	Reason string `json:"reason,omitempty"`
	Code   string `json:"code,omitempty"`
	// Step is the step a mirror sets.
	Step string `json:"step,omitempty"`
	// Pull, Head and Gates name what a merge merges and what must hold first,
	// Method how it merges. A read names Pull and the Head it is meant for.
	Pull   int      `json:"pull,omitempty"`
	Head   string   `json:"head,omitempty"`
	Gates  []string `json:"gates,omitempty"`
	Method string   `json:"method,omitempty"`
	// Sync is set on the merge of the solution of a conflict.
	Sync *SyncMerge `json:"sync,omitempty"`
	// Protected is set on a merge the rule of the protected paths holds for.
	Protected *ProtectedMerge `json:"protected,omitempty"`
	// Pictures are the paths of Policy.Pictures on a merge: a pull request
	// that changes one and links no picture is refused with RefusedNoPictures.
	Pictures []string `json:"pictures,omitempty"`
	// Looked are the pictures the approval names, each by its path on
	// PicturesBranch, on a merge with Pictures: a pull request that needs
	// pictures and links another one is refused with RefusedPicturesUnseen.
	// Without the field that is not asked; empty names none.
	Looked []string `json:"looked,omitzero"`
	// Train is set when the merge of ActionMerge goes through a merge train.
	Train *TrainRules `json:"train,omitempty"`
	// Name and At are a timer: the dispatcher appends timer.fired with both
	// once At has passed, once per item, name and time. A claim and a release
	// have the name of the claim and its end.
	Name string    `json:"name,omitempty"`
	At   time.Time `json:"at,omitzero"`
	// Run is the id of the run of a workflow that is read.
	Run int64 `json:"run,omitempty"`
	// Task is the number of a task.
	Task int `json:"task,omitempty"`
	// Report is what a publish writes.
	Report *protocol.Report `json:"report,omitempty"`
	// Faults are what ActionFileFaults writes.
	Faults []protocol.RepairFault `json:"faults,omitempty"`
}

// TrainRules say how the merge train of a policy leaves.
type TrainRules struct {
	Size        int `json:"size"`
	WaitMinutes int `json:"wait_minutes"`
}

// The ways a policy merges, and the defaults of a train.
const (
	MergeDirect             = "direct"
	MergeTrain              = "train"
	DefaultTrainSize        = 3
	DefaultTrainWaitMinutes = 10
)

// ProtectedMerge is what the rule of the protected paths needs of the item. In
// a repository that has a list of them, of the binary or of partition.yaml, the
// dispatcher leaves a protected path to a person unless the accepted text names
// it.
type ProtectedMerge struct {
	// Touches are the paths of the Touches: line of the accepted text.
	Touches []string `json:"touches,omitempty"`
}

// NewEvent is an event to append to the log of the item. The dispatcher makes
// the key unique per item and triggering event.
type NewEvent struct {
	Type    string          `json:"type"`
	Key     string          `json:"key"`
	Payload json.RawMessage `json:"payload"`
}

// Counted returns the number of jobs of the decision that count against the
// budget.
func (d Decision) Counted() int {
	n := 0
	for _, j := range d.Jobs {
		if j.Counted {
			n++
		}
	}
	return n
}

// Handover returns the handover action of the decision, or nil.
func (d Decision) Handover() *Action {
	for i := range d.Actions {
		if d.Actions[i].Kind == ActionHandover {
			return &d.Actions[i]
		}
	}
	return nil
}

// Apply returns the item after the decision: its step, its state and the
// sessions it used.
func Apply(item Item, d Decision) Item {
	item.Step = d.Step
	if d.State != nil {
		item.State = d.State
	}
	if d.ResetSessions {
		item.SessionsUsed = 0
	}
	item.SessionsUsed += d.Counted()
	return item
}

// Check refuses a decision that breaks a rule every flow must keep: a step,
// at most one job, the budget, known actions with their fields (a merge with
// a known method and gates), and events
// with a type, a key unique in the decision and an object payload.
func Check(item Item, policy Policy, d Decision) error {
	if d.Step == "" {
		return errors.New("flow: a decision needs a step")
	}
	if len(d.Jobs) > 1 {
		return fmt.Errorf("flow: a decision enqueues %d jobs of one item", len(d.Jobs))
	}
	if used := Apply(item, d).SessionsUsed; used > policy.Budget {
		return fmt.Errorf("flow: %d sessions exceed the budget of %d", used, policy.Budget)
	}
	if d.State != nil && !isObject(d.State) {
		return errors.New("flow: the state of a decision is not a JSON object")
	}
	for _, j := range d.Jobs {
		if j.Role == "" || j.Prompt == "" || j.Ref == "" || j.Base == "" || j.Tier == "" ||
			j.Harness == "" || j.ResultSchema == "" || j.User == "" {
			return fmt.Errorf("flow: job %q lacks a field", j.Role)
		}
		if j.Priority < 0 || j.Priority > PriorityLast {
			return fmt.Errorf("flow: job %q has the priority %d, want %d to %d", j.Role, j.Priority, PriorityFirst, PriorityLast)
		}
	}
	for _, a := range d.Actions {
		switch {
		case a.Kind == ActionMerge && (a.Pull <= 0 || a.Head == "" || len(a.Gates) == 0):
			return errors.New("flow: a merge needs a pull request, a head and gates")
		case a.Kind == ActionMerge && !slices.Contains(MergeMethods, a.Method):
			return fmt.Errorf("flow: unknown merge method %q", a.Method)
		case a.Kind == ActionReadPull && (a.Pull <= 0 || a.Head == ""):
			return errors.New("flow: a read needs a pull request and a head")
		case a.Kind == ActionTimer && (a.Name == "" || a.At.IsZero()):
			return errors.New("flow: a timer needs a name and a time")
		case (a.Kind == ActionClaim || a.Kind == ActionRelease) && (a.Name == "" || a.At.IsZero()):
			return errors.New("flow: a claim and its release need a name and a time")
		case a.Kind == ActionStartRun && (a.Name == "" || a.Head == ""):
			return errors.New("flow: a start of a run needs a name and a commit")
		case a.Kind == ActionReadRun && (a.Run <= 0 || a.Head == ""):
			return errors.New("flow: a read of a run needs a run and a commit")
		case a.Kind == ActionReadReleaseRun && a.Head == "":
			return errors.New("flow: a read of a release run needs a commit")
		case a.Kind == ActionStartTest && (a.Name == "" || a.Head == ""):
			return errors.New("flow: a start of a test needs a cause and a commit")
		case a.Kind == ActionStartCheck && (a.Name == "" || a.Head == ""):
			return errors.New("flow: a start of a check needs a cause and a commit")
		case a.Kind == ActionDropTest && a.Task <= 0:
			return errors.New("flow: a drop of a test needs a task")
		case a.Kind == ActionOpenRelease && (a.Name == "" || a.Head == ""):
			return errors.New("flow: a release pull request needs a branch and a commit")
		case (a.Kind == ActionReadRelease || a.Kind == ActionMergeRelease) && (a.Pull <= 0 || a.Head == ""):
			return errors.New("flow: a read or merge of a release needs a pull request and a commit")
		case a.Kind == ActionCloseRelease && (a.Name == "" || a.Reason == ""):
			return errors.New("flow: a close of a release needs a branch and a reason")
		case a.Kind == ActionPublishReport && a.Report == nil:
			return errors.New("flow: a publish needs a report")
		case a.Kind == ActionFileFaults && len(a.Faults) == 0:
			return errors.New("flow: a write of faults needs a fault")
		case a.Kind == ActionHandover && a.Reason == "":
			return errors.New("flow: a handover needs a reason")
		case a.Kind == ActionHandover && !slices.Contains(HandoverCodes, a.Code):
			return fmt.Errorf("flow: a handover needs a known code, not %q", a.Code)
		case a.Kind == ActionMirror && a.Step == "":
			return errors.New("flow: a mirror needs a step")
		case a.Kind != ActionMerge && a.Kind != ActionHandover && a.Kind != ActionMirror && a.Kind != ActionTimer && a.Kind != ActionReadPull && a.Kind != ActionResume && a.Kind != ActionDropJob && a.Kind != ActionClaim && a.Kind != ActionRelease && a.Kind != ActionReadBase && a.Kind != ActionStartRun && a.Kind != ActionReadRun && a.Kind != ActionReadReleaseRun && a.Kind != ActionStartTest && a.Kind != ActionStartCheck && a.Kind != ActionDropTest && a.Kind != ActionWriteFaults && a.Kind != ActionReadFaults && a.Kind != ActionFileFaults &&
			a.Kind != ActionOpenRelease && a.Kind != ActionReadRelease && a.Kind != ActionMergeRelease && a.Kind != ActionCloseRelease && a.Kind != ActionPublishReport:
			return fmt.Errorf("flow: unknown action %q", a.Kind)
		}
		for _, g := range a.Gates {
			if _, ok := gates[g]; !ok {
				return fmt.Errorf("flow: unknown gate %q", g)
			}
		}
	}
	keys := map[string]bool{}
	for _, e := range d.Events {
		if e.Type == "" || e.Key == "" || !isObject(e.Payload) {
			return errors.New("flow: an event needs a type, a key and an object payload")
		}
		if keys[e.Key] {
			return fmt.Errorf("flow: event key %q twice in one decision", e.Key)
		}
		keys[e.Key] = true
	}
	return nil
}

func isObject(raw json.RawMessage) bool {
	var v map[string]any
	return json.Unmarshal(raw, &v) == nil && v != nil
}

// Subscribed reports whether the flow reacts to the event type.
func Subscribed(f Flow, eventType string) bool { return slices.Contains(f.Subscribes(), eventType) }

// Registry maps names and versions to flows.
type Registry struct {
	flows map[string]map[int]Flow
}

// NewRegistry returns a registry of the flows. A name and version twice is
// refused.
func NewRegistry(flows ...Flow) (*Registry, error) {
	r := &Registry{flows: map[string]map[int]Flow{}}
	for _, f := range flows {
		if f.Name() == "" || f.Version() < 1 {
			return nil, fmt.Errorf("flow: %T needs a name and a version from 1", f)
		}
		versions := r.flows[f.Name()]
		if versions == nil {
			versions = map[int]Flow{}
			r.flows[f.Name()] = versions
		}
		if _, ok := versions[f.Version()]; ok {
			return nil, fmt.Errorf("flow: %s v%d is registered twice", f.Name(), f.Version())
		}
		versions[f.Version()] = f
	}
	return r, nil
}

// Builtin returns the registry of the flows of this repository. A flow has its
// latest version and at most the one before, while an item is open on it.
func Builtin() *Registry {
	r, err := NewRegistry(Default{}, DefaultV17{}, Draft{}, DraftV2{}, Report{}, ReportV2{},
		Task{Kind: KindRedBase}, Task{Kind: KindPlan}, Task{Kind: KindAcceptance},
		Task{Kind: KindObserve}, Task{Kind: KindCandidate}, Task{Kind: KindLearn}, Task{Kind: KindRefine}, Task{Kind: KindRefineAnswers}, Task{Kind: KindSync}, Sync{},
		ProjectReview{}, Breakdown{}, Release{}, ReleaseV2{},
		Task{Kind: KindReleaseCheck}, Task{Kind: KindOnboard})
	if err != nil {
		panic(err)
	}
	return r
}

// Get returns the flow of an item by the name and version stored with it: the
// latest version for one that is gone. A version that a person names is looked up
// with Registered.
func (r *Registry) Get(name string, version int) (Flow, bool) {
	if r.Gone(name, version) {
		return r.Latest(name)
	}
	return r.Registered(name, version)
}

// Registered returns exactly this version of a flow.
func (r *Registry) Registered(name string, version int) (Flow, bool) {
	f, ok := r.flows[name][version]
	return f, ok
}

// Gone reports whether the flow had this version and has it no longer. A version
// after the latest one is not gone: a later release may have it.
func (r *Registry) Gone(name string, version int) bool {
	latest, ok := r.Latest(name)
	if !ok || version < 1 || version >= latest.Version() {
		return false
	}
	_, registered := r.Registered(name, version)
	return !registered
}

// Oldest returns the lowest registered version of each flow. Every version
// before it is gone.
func (r *Registry) Oldest() map[string]int {
	oldest := map[string]int{}
	for name := range r.flows {
		oldest[name] = r.Versions(name)[0]
	}
	return oldest
}

// Latest returns the highest version of a flow, the one a new item starts on.
func (r *Registry) Latest(name string) (Flow, bool) {
	var latest Flow
	for v, f := range r.flows[name] {
		if latest == nil || v > latest.Version() {
			latest = f
		}
	}
	return latest, latest != nil
}

// Versions returns the registered versions of a flow, ascending; none for a
// flow that is not registered.
func (r *Registry) Versions(name string) []int {
	return slices.Sorted(maps.Keys(r.flows[name]))
}

// All returns every flow, ordered by name and version.
func (r *Registry) All() []Flow {
	var all []Flow
	for _, versions := range r.flows {
		for _, f := range versions {
			all = append(all, f)
		}
	}
	slices.SortFunc(all, func(a, b Flow) int {
		if a.Name() != b.Name() {
			if a.Name() < b.Name() {
				return -1
			}
			return 1
		}
		return a.Version() - b.Version()
	})
	return all
}
