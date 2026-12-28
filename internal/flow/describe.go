package flow

// This file describes the steps of the flows and the ways between them as
// data. Nothing decides with a description: the contract tests hold it to what
// the flows decide over their fixtures.

// Describer is implemented by a flow that describes its steps and the
// transitions between them; every flow of Builtin does. A version of a flow
// that embeds another one has a method of its own, or it would describe that one.
type Describer interface {
	// Describe returns the description. It is pure: every call returns the same
	// steps and transitions in the same order, which the caller may change.
	Describe() Description
}

// Description is the steps of a flow and what leads from one to the next.
type Description struct {
	Steps       []Step       `json:"steps"`
	Transitions []Transition `json:"transitions"`
}

// StepKind says what an item does in a step.
type StepKind string

// Kinds of a step.
const (
	// StepKindStart is the step no event has moved an item out of.
	StepKindStart StepKind = "start"
	// StepKindSession is a step with a session of the flow.
	StepKindSession StepKind = "session"
	// StepKindWait is a wait for something no person has to do.
	StepKindWait StepKind = "wait"
	// StepKindMerge is the merge.
	StepKindMerge StepKind = "merge"
	// StepKindPerson is a step only a person brings an item on from.
	StepKindPerson StepKind = "person"
	// StepKindEnd ends the item.
	StepKindEnd StepKind = "end"
)

// Step is one step of a flow.
type Step struct {
	Name string   `json:"name"`
	Kind StepKind `json:"kind"`
	// Role is the role of the session of the step; empty for a step without.
	Role string `json:"role,omitempty"`
	// OtherRoles are roles whose session an item may get in this step instead
	// of that of Role.
	OtherRoles []string `json:"other_roles,omitempty"`
	// Optional says that a policy may switch the step off.
	Optional bool `json:"optional,omitempty"`
}

// AnyStep as Transition.From stands for every step but the one the transition
// leads to and those that end an item.
const AnyStep = "*"

// Transition is one way from a step to another. A step an item stays in is no
// transition, but for a disturbance that starts a further session of the step
// which is told something new: From and To are then the same.
type Transition struct {
	From string `json:"from"`
	To   string `json:"to"`
	// Cause says in a few words what leads there.
	Cause string `json:"cause"`
	// Disturbance says that this is not the normal way of the flow.
	Disturbance bool `json:"disturbance,omitempty"`
	// Main says that this is a way of the main way: the one chain from the
	// start of the flow to where an item usually gets, for a display to draw
	// stronger. It is set by hand for each flow.
	Main bool `json:"main,omitempty"`
}

// way is a transition of the normal way.
func way(from, to, cause string) Transition { return Transition{From: from, To: to, Cause: cause} }

// mainWay is a transition of the normal way that is part of the main way.
func mainWay(from, to, cause string) Transition {
	return Transition{From: from, To: to, Cause: cause, Main: true}
}

// trouble is a transition of a disturbance.
func trouble(from, to, cause string) Transition {
	return Transition{From: from, To: to, Cause: cause, Disturbance: true}
}

// The steps and transition every flow of an issue ends with.
var (
	stepHandover = Step{Name: StepHandover, Kind: StepKindPerson}
	stepClosed   = Step{Name: StepClosed, Kind: StepKindEnd}
	// handoverClosed is made by the dispatcher, for every flow.
	handoverClosed = trouble(StepHandover, StepClosed, "the issue was closed")
)

// Describe implements Describer.
func (Default) Describe() Description {
	const (
		personMerged = "a person merged the pull request"
		again        = "accepted again while a merge was in flight"
	)
	t := []Transition{
		mainWay(StepNew, StepImplement, "the item is accepted"),
		mainWay(StepImplement, StepReview, "the session opened a pull request"),
		way(StepImplement, StepChecks, "the session opened a pull request and review is off"),
		mainWay(StepReview, StepMerge, "the review approved the head"),
		way(StepReview, StepFix, "the review asked for changes or the pull request conflicts with its base"),
		way(StepFix, StepReview, "the session pushed a commit, or for the first time in a row changed nothing"),
		way(StepChecks, StepHandover, "the checks ended or timed out; a person decides on the merge"),
		mainWay(StepMerge, StepMerged, "the pull request is merged"),
		trouble(StepReview, StepMerged, personMerged),
		trouble(StepFix, StepMerged, personMerged),
		trouble(StepChecks, StepMerged, personMerged),
		trouble(StepMerge, StepReview, "the pull request has a new head, or its approval does not name every picture"),
		trouble(StepMerge, StepFix, "a check failed, the pull request conflicts with its base or lacks pictures its policy needs"),
		trouble(AnyStep, StepHandover, "the flow cannot go on, or the item is taken back"),
		handoverClosed,

		trouble(StepImplement, StepRepair, "two sessions in a row failed"),
		trouble(StepReview, StepRepair, "two sessions in a row failed or the conflict budget is used"),
		trouble(StepFix, StepRepair, "two sessions in a row failed or the conflict budget is used"),
		trouble(StepMerge, StepRepair, "the base is red, the merge failed, the checks did not finish or the conflict budget is used"),
		trouble(StepRepair, StepImplement, "the repair session says go on and there is no pull request, or no reproduction was named yet"),
		trouble(StepRepair, StepReview, "the item goes on with a head no review approved"),
		trouble(StepRepair, StepFix, "the item goes on with the fix it stopped at"),
		trouble(StepRepair, StepMerge, "the item goes on with the approved head"),
		trouble(StepRepair, StepMerged, personMerged),

		// A closed item is of the kind end, so the handover from every step does
		// not cover it.
		trouble(StepClosed, StepHandover, "the issue was accepted again and review is off or the item cannot go on"),
	}
	// A person gives a handed-over item back; a closed one is accepted again.
	for _, from := range []string{StepHandover, StepClosed} {
		cause := "the item is given back or accepted again"
		if from == StepClosed {
			cause = "the issue was accepted again"
		}
		t = append(t,
			trouble(from, StepImplement, cause+" and has no pull request"),
			trouble(from, StepReview, cause+" and has a pull request"),
			trouble(from, StepChecks, cause+" and review is off"),
			trouble(from, StepMerged, personMerged),
		)
	}
	t = append(t,
		trouble(StepMerge, StepImplement, again+", the pull request closed"),
		trouble(StepMerge, StepChecks, again+", review is off"),
		// With a policy that asks for a reproduction: the one way that stays in
		// its step, and the pull request the step then already has.
		trouble(StepImplement, StepImplement, "the result names no reproduction of the bug: one more session is told what is missing"),
		trouble(StepImplement, StepMerged, personMerged),
		trouble(StepHandover, StepMerge, "the item is given back after GitHub did not start a check: the approval still counts"),
		trouble(StepFix, StepHandover, "two fix sessions in a row changed nothing after a review asked for changes"),
		trouble(StepMerge, StepHandover, "GitHub did not start a check of the head"),
	)
	return Description{
		Steps: []Step{
			{Name: StepNew, Kind: StepKindStart},
			{Name: StepImplement, Kind: StepKindSession, Role: RoleImplement},
			{Name: StepReview, Kind: StepKindSession, Role: RoleReview, Optional: true},
			{Name: StepFix, Kind: StepKindSession, Role: RoleFix},
			{Name: StepRepair, Kind: StepKindSession, Role: RoleRepair, Optional: true},
			{Name: StepChecks, Kind: StepKindWait},
			{Name: StepMerge, Kind: StepKindMerge},
			stepHandover,
			{Name: StepMerged, Kind: StepKindEnd},
			stepClosed,
		},
		Transitions: t,
	}
}

// Describe implements Describer.
func (Draft) Describe() Description {
	return Description{
		Steps: []Step{
			{Name: StepNew, Kind: StepKindStart},
			{Name: StepImplement, Kind: StepKindSession, Role: RoleImplement},
			stepHandover,
			stepClosed,
		},
		Transitions: []Transition{
			mainWay(StepNew, StepImplement, "the item is accepted"),
			mainWay(StepImplement, StepHandover, "the session opened a pull request; a person reviews and merges it"),
			trouble(AnyStep, StepHandover, "the flow cannot go on"),
			handoverClosed,
		},
	}
}

// Describe implements Describer.
func (t Task) Describe() Description {
	return Description{
		Steps: []Step{
			{Name: StepNew, Kind: StepKindStart},
			{Name: StepRunning, Kind: StepKindSession, Role: t.Kind},
			{Name: StepDone, Kind: StepKindEnd},
			{Name: StepFailed, Kind: StepKindEnd},
			{Name: StepDropped, Kind: StepKindEnd},
		},
		Transitions: []Transition{
			mainWay(StepNew, StepRunning, "the task is requested"),
			mainWay(StepRunning, StepDone, "the session gave its result"),
			trouble(StepNew, StepFailed, "the task cannot be started"),
			trouble(StepRunning, StepFailed, "the session failed, gave no result or ran out of tries"),
			trouble(StepRunning, StepDropped, "the task was taken back"),
		},
	}
}

// Describe implements Describer.
func (Release) Describe() Description {
	t := []Transition{
		mainWay(StepNew, StepChoosing, "the release is requested"),
		mainWay(StepChoosing, StepBuilding, "a commit of the base has green checks"),
		way(StepChoosing, StepTesting, "the commit is the candidate"),
		way(StepChoosing, StepPreparing, "the commit is the candidate and nothing is tried"),
		mainWay(StepBuilding, StepTesting, "the run built the candidate"),
		way(StepBuilding, StepPreparing, "the run built the candidate and nothing is tried"),
		mainWay(StepTesting, StepPreparing, "the candidate passed the test"),
		mainWay(StepPreparing, StepApproval, "the checks of the release pull request are green"),
		mainWay(StepApproval, StepMerging, "a person approved the candidate"),
		mainWay(StepMerging, StepReleasing, "merged; the release workflow is followed"),
		way(StepMerging, StepReleased, "merged into the default branch"),
		mainWay(StepReleasing, StepReleased, "the release run succeeded"),
		way(StepPreparing, StepMerging, "the checks are green and the candidate was approved already"),

		trouble(StepNew, StepFailed, "the repository has no release section"),
		trouble(StepChoosing, StepEmpty, "the base holds nothing new"),
		trouble(StepBuilding, StepFailed, "the run of the candidate failed or took too long"),
		trouble(StepTesting, StepFixing, "the candidate has faults"),
		trouble(StepTesting, StepAsking, "the test failed twice or the limit of candidates is reached"),
		trouble(StepFixing, StepChoosing, "fault issues were merged"),
		trouble(StepFixing, StepPreparing, "every fault issue was closed without a merge"),

		trouble(StepPreparing, StepAsking, "a person has to act on the branch or pull request"),
		trouble(StepApproval, StepAsking, "a person has to act on the pull request"),
		trouble(StepMerging, StepAsking, "a person has to act on the pull request"),
		trouble(StepApproval, StepPreparing, "the checks run again"),
		trouble(StepMerging, StepPreparing, "the merge did not happen or could not be read"),
		trouble(StepPreparing, StepReleasing, "a person merged the pull request"),
		trouble(StepPreparing, StepReleased, "a person merged the pull request"),
		trouble(StepApproval, StepReleasing, "a person merged the pull request"),
		trouble(StepApproval, StepReleased, "a person merged the pull request"),

		trouble(StepAsking, StepTesting, "a person asked to test again"),
		trouble(StepAsking, StepFixing, "a person allowed more candidates"),
		trouble(StepAsking, StepChoosing, "a person asked for a newer commit"),
		trouble(StepAsking, StepPreparing, "what a person was asked about is settled"),
		trouble(StepAsking, StepApproval, "the pull request can be approved again"),
		trouble(StepAsking, StepMerging, "a person asked to merge again, or the approval holds"),
		trouble(StepAsking, StepReleasing, "the release run goes on or a person merged the pull request"),
		trouble(StepAsking, StepReleased, "the release run succeeded or a person merged the pull request"),
		trouble(StepReleasing, StepAsking, "the release run failed, did not appear or takes too long"),

		trouble(StepAsking, StepFailed, "a person gave up the release run"),
		trouble(StepReleasing, StepFailed, "a person gave up the release run"),
		trouble(AnyStep, StepFailed, "the release or what it read cannot be read"),
	}
	// A stop ends a release at once, but for one that merges: then only after a
	// read that shows nothing was merged.
	for _, from := range []string{StepNew, StepChoosing, StepBuilding, StepTesting, StepPreparing, StepFixing, StepAsking, StepApproval} {
		t = append(t, trouble(from, StepStopped, "a person stopped or closed the release"))
	}
	t = append(t, trouble(StepMerging, StepStopped, "a stop or a closed pull request, and nothing was merged"))
	return Description{
		Steps: []Step{
			{Name: StepNew, Kind: StepKindStart},
			{Name: StepChoosing, Kind: StepKindWait},
			{Name: StepBuilding, Kind: StepKindWait},
			{Name: StepTesting, Kind: StepKindWait},
			{Name: StepFixing, Kind: StepKindPerson},
			{Name: StepPreparing, Kind: StepKindWait},
			{Name: StepAsking, Kind: StepKindPerson},
			{Name: StepApproval, Kind: StepKindPerson},
			{Name: StepMerging, Kind: StepKindMerge},
			{Name: StepReleasing, Kind: StepKindWait},
			{Name: StepReleased, Kind: StepKindEnd},
			{Name: StepEmpty, Kind: StepKindEnd},
			{Name: StepStopped, Kind: StepKindEnd},
			{Name: StepFailed, Kind: StepKindEnd},
		},
		Transitions: t,
	}
}
