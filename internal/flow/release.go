package flow

import (
	"encoding/json"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/GravionLabs/partition/internal/protocol"
)

// A release is a run of the flow KindRelease for one repository (ADR 0008). It
// runs no session of its own. It takes a commit of the base, has the candidate
// workflow of the repository build it, a task of KindCandidate try it and the
// faults written as issues, opens a pull request of that commit into the
// default branch and merges it once a person approved it.

// NameRelease is the name of the flow of a release.
const NameRelease = "release"

// Steps of a release besides StepNew.
const (
	StepChoosing  = "choosing"
	StepBuilding  = "building"
	StepTesting   = "testing"
	StepPreparing = "preparing"
	StepFixing    = "fixing"
	StepAsking    = "asking"
	StepApproval  = "approval"
	StepMerging   = "merging"
	StepReleasing = "releasing"
	StepReleased  = "released"
	StepEmpty     = "empty"
	StepStopped   = "stopped"
)

// Event types of a release, all written by the dispatcher.
const (
	// EventReleaseRequested starts a release.
	EventReleaseRequested = "release.requested"
	// EventReleaseStop takes a release back.
	EventReleaseStop = "release.stop_requested"
	// EventBaseRead is the answer to ActionReadBase; its payload is a BaseRead.
	EventBaseRead = "release.base_read"
	// EventReleaseMerged says that a release merged its commit into the
	// default branch; its payload is a ReleaseMerged.
	EventReleaseMerged = "release.merged"
	// EventRunStarted is the answer to ActionStartRun; its payload is a
	// RunStarted.
	EventRunStarted = "release.run_started"
	// EventRunRead is the answer to ActionReadRun; its payload is a RunRead.
	EventRunRead = "release.run_read"
	// EventTestStarted is the answer to ActionStartTest; its payload is a
	// TestStarted.
	EventTestStarted = "release.test_started"
	// EventTestEnded says that the task of a test ended; its payload is a
	// TestEnded.
	EventTestEnded = "release.test_ended"
	// EventFaultsWritten is the answer to ActionWriteFaults; its payload is a
	// FaultsWritten.
	EventFaultsWritten = "release.faults_written"
	// EventFaultsRead is the answer to ActionReadFaults; its payload is a
	// FaultsRead.
	EventFaultsRead = "release.faults_read"
	// EventReleaseContinue lets a release that asks a person go on.
	EventReleaseContinue = "release.continue_requested"
	// EventReleaseApprove is the approval of a person; its payload is a
	// ReleaseApproval.
	EventReleaseApprove = "release.approve_requested"
	// EventReleaseOpened is the answer to ActionOpenRelease; its payload is a
	// ReleaseOpened.
	EventReleaseOpened = "release.opened"
	// EventReleaseRead is the answer to ActionReadRelease, and
	// EventReleaseMergeAnswered that to ActionMergeRelease; the payload of
	// both is a ReleaseRead.
	EventReleaseRead          = "release.pull_read"
	EventReleaseMergeAnswered = "release.merge_answered"
	// EventReleaseRunAnswered is the answer to ActionReadReleaseRun; its
	// payload is a ReleaseRunRead.
	EventReleaseRunAnswered = "release.release_run_read"
)

// Timers of a release besides TimerBase.
const (
	// TimerStart is the wait before a start of a workflow is tried again.
	TimerStart = "start"
	// TimerRun is the wait before a run is read again.
	TimerRun = "run"
	// TimerTest is the wait before a start of a test is tried again.
	TimerTest = "test"
	// TimerFaults is the wait before the fault issues are written or read
	// again.
	TimerFaults = "faults"
	// TimerPull is the wait before the pull request is opened or read again.
	TimerPull = "pull"
)

// Waits of the building of a candidate.
const (
	// ReleaseStartWait is the time until a start that failed is tried again.
	ReleaseStartWait = 2 * time.Minute
	// ReleaseRunWait is the time between two reads of a run.
	ReleaseRunWait = time.Minute
	// ReleaseFaultsWait is the time between two reads of the fault issues.
	ReleaseFaultsWait = 2 * time.Minute
	// ReleaseRunTimeout is how long the run of a candidate may take.
	ReleaseRunTimeout = 60 * time.Minute
)

// ReleaseBaseWait is the time until a release that waits reads the base again.
const ReleaseBaseWait = 2 * time.Minute

// ReleaseEndSteps returns the final steps of a release.
func ReleaseEndSteps() []string { return []string{StepReleased, StepFailed, StepStopped, StepEmpty} }

// ReleaseSettings are the settings of the section release of a repository.
type ReleaseSettings struct {
	// CandidateWorkflow builds a candidate; empty takes the commit as one.
	CandidateWorkflow string `json:"candidate_workflow,omitempty"`
	// ReleaseWorkflow is followed after the merge; empty ends there.
	ReleaseWorkflow string `json:"release_workflow,omitempty"`
	// Test says that a session tries the candidate.
	Test bool `json:"test"`
	// TestNeeds are the tags the worker that tries a candidate must have, and
	// the one that does the check after the release.
	TestNeeds []string `json:"test_needs,omitempty"`
	// Check is the file of the repository with the instructions of the check
	// after a release; empty checks nothing. Only v2 of the flow reads it.
	Check string `json:"release_check,omitempty"`
}

// ReleaseCommit is one commit of a base that a release may take.
type ReleaseCommit struct {
	Commit string `json:"commit"`
	// Checks is success or failure as for a base, empty while they are not
	// done.
	Checks string `json:"checks,omitempty"`
	// Item is the item whose pull request was merged with the commit, zero
	// for none.
	Item int `json:"item,omitempty"`
}

// BaseRead is the answer to ActionReadBase.
type BaseRead struct {
	// Request is the position of the event whose decision asked for the read.
	Request int64 `json:"request"`
	// Commits are those of the base that the default branch and the last merged
	// release do not have, the newest first.
	Commits []ReleaseCommit `json:"commits"`
	// Lacks says that the newest green commit does not hold every merge of the
	// milestone that started the release.
	Lacks bool `json:"lacks,omitempty"`
	// Error says why nothing is known.
	Error string `json:"error,omitempty"`
}

// ReleaseMerged is the payload of EventReleaseMerged.
type ReleaseMerged struct {
	Commit string `json:"commit"`
}

// ReleaseRun is a run of a workflow for a release.
type ReleaseRun struct {
	ID  int64  `json:"id"`
	URL string `json:"url,omitempty"`
	// Started is when GitHub created the run; zero when the start did not say.
	Started time.Time `json:"started,omitzero"`
	// Attempt counts the attempts of a release run.
	Attempt int `json:"attempt,omitempty"`
}

// Candidate is what a release tries and releases: a commit and, when a
// workflow built it, its files.
type Candidate struct {
	Commit  string `json:"commit"`
	Version string `json:"version,omitempty"`
	// URL is that of the pre-release, or of the run that holds the artifact.
	URL string `json:"url,omitempty"`
	// Tag and Assets are those of the pre-release, Artifact is the name of the
	// artifact of a commit that changes workflow files; one of Tag and
	// Artifact is set.
	Tag      string   `json:"tag,omitempty"`
	Assets   []string `json:"assets,omitempty"`
	Artifact string   `json:"artifact,omitempty"`
}

// RunStarted is the answer to ActionStartRun.
type RunStarted struct {
	Request int64       `json:"request"`
	Run     *ReleaseRun `json:"run,omitempty"`
	// Error says why no run is known.
	Error string `json:"error,omitempty"`
}

// RunRead is the answer to ActionReadRun.
type RunRead struct {
	Request int64 `json:"request"`
	// Status and Conclusion are those of GitHub; empty when the read failed.
	Status     string `json:"status,omitempty"`
	Conclusion string `json:"conclusion,omitempty"`
	// Updated is when GitHub changed the run last: for a completed one, when
	// it ended.
	Updated time.Time `json:"updated,omitzero"`
	// Candidate is what a succeeded run gave, nil for none.
	Candidate *Candidate `json:"candidate,omitempty"`
	// Error says what could not be read.
	Error string `json:"error,omitempty"`
}

// ReleaseState is the state of a release.
type ReleaseState struct {
	// Milestone is the one that started the release, nil for a start by a
	// person. Left are the issues of it that are not in the candidate.
	Milestone *ReleaseMilestone `json:"milestone,omitempty"`
	Left      []string          `json:"left,omitempty"`
	// Commit is the one the release took, Items are the items of the release.
	Commit string `json:"commit,omitempty"`
	Items  []int  `json:"items,omitempty"`
	// Request names the release and candidate to the workflow, Run is the run
	// that builds it, Candidate what came of it.
	Request   string      `json:"request,omitempty"`
	Run       *ReleaseRun `json:"run,omitempty"`
	Candidate *Candidate  `json:"candidate,omitempty"`
	// Earlier is the number of candidates before this one, Previous the last
	// of them and PreviousItems the items it held.
	Earlier       int        `json:"earlier,omitempty"`
	Previous      *Candidate `json:"previous,omitempty"`
	PreviousItems []int      `json:"previous_items,omitempty"`
	// Attempt counts the tests of the release, Tries those of this round, and
	// Task is the task of the running one.
	Attempt int `json:"attempt,omitempty"`
	Tries   int `json:"tries,omitempty"`
	Task    int `json:"task,omitempty"`
	// Report is what the last test that counted found, with an entry for every
	// item and criterion the session was given.
	Report *protocol.CandidateReportResult `json:"report,omitempty"`
	// Faults are the fault issues of the release.
	Faults []FaultIssue `json:"faults,omitempty"`
	// Counted is the number of candidates that count toward the limit, Limit
	// that limit, zero for MaxCandidates.
	Counted int `json:"counted,omitempty"`
	Limit   int `json:"limit,omitempty"`
	// Writing says that the faults of the report are being written, Asks why
	// the release asks a person, empty for a test that failed.
	Writing bool   `json:"writing,omitempty"`
	Asks    string `json:"asks,omitempty"`
	// Fixed are the fault issues whose merges the next candidate must hold.
	Fixed []int `json:"fixed,omitempty"`
	// Branch is that of the candidate, Pull and PullURL its pull request into
	// the default branch.
	Branch  string `json:"branch,omitempty"`
	Pull    int    `json:"pull,omitempty"`
	PullURL string `json:"pull_url,omitempty"`
	// Approved is the commit a person approved, ApprovedBy that person.
	Approved   string `json:"approved,omitempty"`
	ApprovedBy string `json:"approved_by,omitempty"`
	// StopAsked says that a stop arrived while the merge was asked for: the
	// release ends once a read shows that nothing was merged.
	StopAsked bool `json:"stop_asked,omitempty"`
	// Next is the time of the timer that reads the pull request again.
	Next time.Time `json:"next,omitzero"`
	// Merge is the commit the merge made on the default branch and MergedAt
	// when; Deploy is the release run that is followed, RunFailure what a
	// person was asked about, RunEnded that it was about the end of that run,
	// FailedJob its failed job. Version and ReleaseURL are those of a succeeded
	// run.
	Merge      string      `json:"merge,omitempty"`
	MergedAt   time.Time   `json:"merged_at,omitzero"`
	Deploy     *ReleaseRun `json:"release_run,omitempty"`
	RunFailure string      `json:"run_failure,omitempty"`
	RunEnded   bool        `json:"run_ended,omitempty"`
	FailedJob  *ReleaseJob `json:"failed_job,omitempty"`
	Version    string      `json:"version,omitempty"`
	ReleaseURL string      `json:"release_url,omitempty"`
	// After is the commit of a replaced candidate; the next one is newer.
	After string `json:"after,omitempty"`
	// Summary says what was tried.
	Summary string `json:"summary,omitempty"`
	// Waiting says what the release waits for.
	Waiting string `json:"waiting,omitempty"`
	// Reason says why it ended.
	Reason string `json:"reason,omitempty"`
}

// Release is the flow of a release, v1. ReleaseV2 adds the check after it.
type Release struct{}

// Name implements Flow.
func (Release) Name() string { return NameRelease }

// Version implements Flow.
func (Release) Version() int { return 1 }

// Roles implements Flow.
func (Release) Roles() []string { return nil }

// Subscribes implements Flow.
func (Release) Subscribes() []string {
	return []string{EventReleaseRequested, EventReleaseStop, EventBaseRead, EventRunStarted, EventRunRead, EventTimerFired,
		EventTestStarted, EventTestEnded, EventReleaseContinue,
		EventReleaseApprove, EventReleaseOpened, EventReleaseRead, EventReleaseMergeAnswered,
		EventFaultsWritten, EventFaultsRead, EventReleaseRunAnswered}
}

// Decide implements Flow.
func (r Release) Decide(item Item, ev Event, policy Policy) Decision {
	stay := Decision{Step: item.Step}
	// Only the dispatcher says anything about a release.
	if ev.Source != "dispatcher" {
		return stay
	}
	if slices.Contains(ReleaseEndSteps(), item.Step) {
		return r.late(item, ev)
	}
	var st ReleaseState
	if len(item.State) > 0 {
		if err := json.Unmarshal(item.State, &st); err != nil {
			return r.end(item, ev, ReleaseState{}, StepFailed, "the state of the release cannot be read")
		}
	}
	switch {
	case ev.Type == EventReleaseStop && item.Step == StepMerging:
		// The dispatcher does not merge after a stop. Whether the call was made
		// before, only its answer says.
		st.StopAsked = true
		return r.to(item, ev, st, StepMerging, "")
	case ev.Type == EventReleaseStop && item.Step == StepAsking && st.Asks == AsksRun:
		return r.end(item, ev, st, StepFailed,
			"a person gave up the release run, which "+st.RunFailure+"; the commit is on the default branch")
	case ev.Type == EventReleaseStop && item.Step == StepReleasing:
		// A merge is not taken back: only a failed run is given up. A release
		// that was merged before the run was followed has no commit to follow.
		if st.Merge != "" {
			return stay
		}
		return r.end(item, ev, st, StepFailed, "a person gave up the release run; the commit is on the default branch")
	case ev.Type == EventReleaseStop:
		d := r.end(item, ev, st, StepStopped, "a person stopped it")
		if item.Step == StepTesting && st.Task > 0 {
			d.Actions = []Action{{Kind: ActionDropTest, Task: st.Task}}
		}
		if st.Branch != "" {
			d.Actions = append(d.Actions, closeAction(st, "the release is stopped"))
		}
		return d
	case item.Step == StepReleasing || item.Step == StepAsking && st.Asks == AsksRun:
		return r.follow(item, ev, policy, st)
	case ev.Type == EventReleaseApprove:
		return r.approve(item, ev, st)
	case ev.Type == EventReleaseRequested && item.Step == StepNew:
		if policy.User == "" || policy.Release == nil {
			return r.end(item, ev, st, StepFailed, "the repository "+item.Repo+" has no release section")
		}
		st.Waiting = "the read of the base"
		return r.to(item, ev, st, StepChoosing, "", Action{Kind: ActionReadBase})
	case ev.Type == EventBaseRead && item.Step == StepChoosing:
		return r.choose(item, ev, policy, st)
	case ev.Type == EventTimerFired && item.Step == StepChoosing:
		var timer Timer
		if err := json.Unmarshal(ev.Payload, &timer); err != nil || timer.Name != TimerBase {
			return stay
		}
		return r.to(item, ev, st, StepChoosing, "", Action{Kind: ActionReadBase})
	case item.Step == StepBuilding:
		return r.build(item, ev, policy, st)
	case item.Step == StepTesting && st.Writing:
		return r.written(item, ev, st)
	case item.Step == StepTesting:
		return r.testing(item, ev, policy, st)
	case item.Step == StepFixing:
		return r.fixing(item, ev, st)
	case item.Step == StepAsking && ev.Type == EventReleaseContinue && st.Asks == AsksFaults:
		st.Asks = ""
		st.Limit = max(st.Limit, MaxCandidates) + MaxCandidates
		return r.fix(item, ev, st)
	case item.Step == StepAsking && ev.Type == EventReleaseContinue && st.Asks != "":
		return r.goOn(item, ev, st)
	case item.Step == StepAsking && ev.Type == EventReleaseContinue:
		st.Tries = 0
		return r.test(item, ev, st, "")
	case item.Step == StepPreparing || item.Step == StepApproval || item.Step == StepMerging || item.Step == StepAsking:
		return r.pullRequest(item, ev, policy, st)
	}
	return stay
}

// build follows the run of the candidate workflow: it is started, read until it
// ends and gives the candidate, or the release fails with its link.
func (r Release) build(item Item, ev Event, policy Policy, st ReleaseState) Decision {
	stay := Decision{Step: item.Step}
	if policy.Release == nil || st.Commit == "" {
		return stay
	}
	workflow := policy.Release.CandidateWorkflow
	wait := func(waiting, timer string, after time.Duration) Decision {
		st.Waiting = waiting
		return r.to(item, ev, st, StepBuilding, "", Action{Kind: ActionTimer, Name: timer, At: ev.Time.Add(after).UTC()})
	}
	switch ev.Type {
	case EventTimerFired:
		var timer Timer
		if err := json.Unmarshal(ev.Payload, &timer); err != nil {
			return stay
		}
		switch {
		case timer.Name == TimerStart && st.Run == nil:
			return r.to(item, ev, st, StepBuilding, "", Action{Kind: ActionStartRun, Name: st.Request, Head: st.Commit})
		case timer.Name == TimerRun && st.Run != nil:
			return r.to(item, ev, st, StepBuilding, "", Action{Kind: ActionReadRun, Run: st.Run.ID, Head: st.Commit})
		}
	case EventRunStarted:
		if st.Run != nil {
			return stay
		}
		var started RunStarted
		if err := json.Unmarshal(ev.Payload, &started); err != nil {
			return r.end(item, ev, st, StepFailed, "the start of "+workflow+" cannot be read")
		}
		if started.Run == nil {
			return wait("a start of "+workflow+" that works; the last one failed: "+started.Error, TimerStart, ReleaseStartWait)
		}
		st.Run = started.Run
		if st.Run.Started.IsZero() {
			st.Run.Started = ev.Time.UTC()
		}
		return wait("the run of "+workflow+" "+st.Run.URL, TimerRun, ReleaseRunWait)
	case EventRunRead:
		if st.Run == nil {
			return stay
		}
		var read RunRead
		if err := json.Unmarshal(ev.Payload, &read); err != nil {
			return r.end(item, ev, st, StepFailed, "the read of the run cannot be read: "+st.Run.URL)
		}
		fail := func(why string) Decision {
			return r.end(item, ev, st, StepFailed, "the run of "+workflow+" "+why+": "+st.Run.URL)
		}
		tooLong := fmt.Sprintf("took longer than %d minutes", int(ReleaseRunTimeout/time.Minute))
		again := "the run of " + workflow + " " + st.Run.URL
		if read.Error != "" {
			again += "; the last read failed: " + read.Error
		}
		switch {
		case read.Status == "completed" && read.Updated.Sub(st.Run.Started) > ReleaseRunTimeout:
			return fail(tooLong)
		case read.Status == "completed" && read.Conclusion != "success":
			return fail("ended with " + read.Conclusion)
		case read.Status == "completed" && read.Error == "" && read.Candidate == nil:
			return fail("succeeded without a candidate")
		case read.Status == "completed" && read.Error == "":
			st.Candidate = read.Candidate
			if st.Candidate.URL == "" {
				st.Candidate.URL = st.Run.URL
			}
			return r.built(item, ev, policy, st)
		case read.Status != "" && read.Status != "completed" && ev.Time.Sub(st.Run.Started) > ReleaseRunTimeout:
			return fail(tooLong)
		}
		return wait(again, TimerRun, ReleaseRunWait)
	}
	return stay
}

// ReleaseNeedsPerson reports whether only a person brings a release on from the
// step: it asks one, for an approval or otherwise, or waits for fault issues
// that a person releases.
func ReleaseNeedsPerson(step string) bool { return slices.Contains(ReleaseWaitSteps(), step) }

// ReleaseWaitSteps are the steps ReleaseNeedsPerson reports.
func ReleaseWaitSteps() []string { return []string{StepAsking, StepApproval, StepFixing} }

// built follows a candidate: it is tried, unless nothing can be.
func (r Release) built(item Item, ev Event, policy Policy, st ReleaseState) Decision {
	if policy.Release.Test {
		st.Tries = 0
		return r.test(item, ev, st, "")
	}
	st.Summary = "Nothing was tried: the release section sets test: false."
	return r.prepare(item, ev, st)
}

// choose takes the newest commit of the base with green checks. Without one
// the release reads the base again later; with no commit at all it is empty.
func (r Release) choose(item Item, ev Event, policy Policy, st ReleaseState) Decision {
	var read BaseRead
	if err := json.Unmarshal(ev.Payload, &read); err != nil {
		return r.end(item, ev, st, StepFailed, "the read of the base cannot be read")
	}
	again := Action{Kind: ActionTimer, Name: TimerBase, At: ev.Time.Add(ReleaseBaseWait).UTC()}
	if read.Error != "" {
		st.Waiting = "a read of the base that works; the last one failed: " + read.Error
		return r.to(item, ev, st, StepChoosing, "", again)
	}
	if len(read.Commits) == 0 {
		st.Waiting = ""
		return r.end(item, ev, st, StepEmpty, "the base holds nothing new")
	}
	// A replaced candidate is followed by a newer commit only.
	newer := read.Commits
	if i := slices.IndexFunc(newer, func(c ReleaseCommit) bool { return c.Commit == st.After }); i >= 0 {
		newer = newer[:i]
	}
	if len(newer) == 0 {
		st.Waiting = "a commit of the base that is newer than " + short(st.After)
		return r.to(item, ev, st, StepChoosing, "", again)
	}
	green := slices.IndexFunc(newer, func(c ReleaseCommit) bool {
		return c.Checks == "success"
	})
	if green < 0 {
		head := read.Commits[0]
		state := "they are not done"
		if head.Checks == "failure" {
			state = "they failed"
		}
		st.Waiting = fmt.Sprintf("green checks of a new commit of the base; at the head %s %s", short(head.Commit), state)
		return r.to(item, ev, st, StepChoosing, "", again)
	}
	if read.Lacks && st.Milestone != nil {
		st.Waiting = "green checks of a commit of the base that holds the merges of the milestone " + st.Milestone.Title
		return r.to(item, ev, st, StepChoosing, "", again)
	}
	// The next candidate holds the fixes of the faults of the last one.
	var missing []string
	for _, n := range st.Fixed {
		if !slices.ContainsFunc(read.Commits[green:], func(c ReleaseCommit) bool { return c.Item == n }) {
			missing = append(missing, "#"+strconv.Itoa(n))
		}
	}
	if len(missing) > 0 {
		st.Waiting = "green checks of a commit of the base that holds the merges of " + strings.Join(missing, ", ")
		return r.to(item, ev, st, StepChoosing, "", again)
	}
	st.Fixed, st.After = nil, ""
	st.Branch, st.Pull, st.PullURL, st.Approved, st.ApprovedBy = "", 0, "", "", ""
	if st.Candidate != nil {
		// A further candidate: the one before is what changes are counted from.
		st.Earlier++
		st.Previous, st.PreviousItems = st.Candidate, st.Items
		st.Candidate, st.Run, st.Report, st.Summary = nil, nil, nil, ""
	}
	st.Commit = read.Commits[green].Commit
	// What an earlier candidate lacked says nothing about this one.
	st.Items, st.Left = nil, nil
	for _, c := range slices.Backward(read.Commits[green:]) {
		if c.Item > 0 && !slices.Contains(st.Items, c.Item) {
			st.Items = append(st.Items, c.Item)
		}
	}
	if policy.Release == nil {
		return r.end(item, ev, st, StepFailed, "the policy of the release has no release section")
	}
	if policy.Release.CandidateWorkflow == "" {
		// Without candidates the commit is the candidate.
		st.Candidate = &Candidate{Commit: st.Commit}
		return r.built(item, ev, policy, st)
	}
	st.Request = fmt.Sprintf("release-%d-%d", item.Number, st.Earlier+1)
	st.Waiting = "the start of " + policy.Release.CandidateWorkflow
	return r.to(item, ev, st, StepBuilding, "", Action{Kind: ActionStartRun, Name: st.Request, Head: st.Commit})
}

// to is a decision that leaves the release in a step with the actions.
func (Release) to(item Item, ev Event, st ReleaseState, step, reason string, actions ...Action) Decision {
	state, err := json.Marshal(st)
	if err != nil {
		panic(err) // strings and numbers only
	}
	d := Decision{Step: step, State: state, Actions: actions}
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

// end is a decision that ends the release; the reason is in its state and in
// the log.
func (r Release) end(item Item, ev Event, st ReleaseState, step, reason string) Decision {
	st.Waiting, st.Reason = "", reason
	return r.to(item, ev, st, step, reason)
}

// short is the start of a commit id, as people write it.
func short(commit string) string {
	return commit[:min(len(commit), 12)]
}
