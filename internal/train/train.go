// Package train holds the rules of a merge train: which approved pull requests
// are tested and merged together.
//
// As a flow of internal/flow it is a pure function: the state of the train of
// one base and an event in, a new state and decisions out. It calls neither a
// code host nor a store, reads no clock and draws no random number; the time
// comes with the event. Whoever drives it, the dispatcher or a GitHub Action,
// carries the decisions out and reports what came of them as events. It names
// pull requests, commits and branches, and nothing else of partition.
//
// State, events and decisions are plain data that JSON holds without a loss.
//
// What a driver keeps:
//
//   - Events are handed over in the order in which they happened, and their
//     times strictly increase: every new event gets a time later than the one
//     before, also when the host gives both the same, and a redelivery keeps
//     its own. The time is what tells a new event from one that comes again, so
//     a new one with the time of another may be ignored.
//   - EventBaseMoved is only for a move by another hand, not for the merges the
//     train decided.
//   - A merge is made only when the head of the pull request and the commit of
//     the base are those the decision names. It is answered by EventMerged or
//     EventMergeFailed. When it failed because the head changed or the base
//     moved, that event comes first. A driver tries a failure that may pass, such
//     as an error of the host, again by itself: EventMergeFailed says the host
//     refuses.
//   - A build and a run of the checks that got no result are tried again by
//     the driver; the train waits.
package train

import (
	"strconv"
	"time"
)

// BranchPrefix starts the name of the branch of a train; the base and the
// number of the train follow.
const BranchPrefix = "partition/train/"

// State is the train of one base.
type State struct {
	// Base is the branch, Head the commit it is at, HeadAt when it got there.
	Base   string    `json:"base"`
	Head   string    `json:"head"`
	HeadAt time.Time `json:"head_at,omitzero"`
	// Size is the number of pull requests with which a train is full, at least
	// one. WaitSeconds is how long the first one waits for a train that is not.
	Size        int   `json:"size"`
	WaitSeconds int64 `json:"wait_seconds"`
	// Waiting are those that got on and have not left, in that order.
	Waiting []Car `json:"waiting,omitempty"`
	// Train is the train that runs; nil for none. A base has one at a time.
	Train *Train `json:"train,omitempty"`
	// Last is the number of the newest train.
	Last int `json:"last,omitempty"`
	// Ended is when a pull request last ended, by its number: an earlier
	// EventBoard that comes again does not let it get on once more.
	Ended map[int]time.Time `json:"ended,omitempty"`
}

// Car is a pull request on the train or waiting for it.
type Car struct {
	Pull    int       `json:"pull"`
	Head    string    `json:"head"`
	Boarded time.Time `json:"boarded"`
	// Leaving is why it leaves once its merge, which is under way, fails.
	Leaving Code `json:"leaving,omitempty"`
}

// Phases of a Train.
const (
	// PhaseBuilding waits for EventBuilt.
	PhaseBuilding = "building"
	// PhaseTesting waits for EventChecked.
	PhaseTesting = "testing"
	// PhaseMerging waits for the answer to the merge of the first car.
	PhaseMerging = "merging"
)

// Train is the train that runs.
type Train struct {
	// Number names the build under way. Every build has a new one.
	Number int    `json:"number"`
	Phase  string `json:"phase"`
	// Groups are the cars in their order. The first group is the one that is
	// built and tested; the others are the halves of a split that follow.
	Groups [][]Car `json:"groups"`
	// Commit is what was built, Attempt the run of its checks, from 1.
	Commit  string `json:"commit,omitempty"`
	Attempt int    `json:"attempt,omitempty"`
	// Tree is the tree of Commit; empty when the driver did not name it.
	Tree string `json:"tree,omitempty"`
	// Failed are the checks that failed in the first run of Commit.
	Failed []string `json:"failed,omitempty"`
	// Drop is why the train is dropped once the merge under way is answered.
	Drop Code `json:"drop,omitempty"`
	// Moved says that another hand moved the base during that merge.
	Moved bool `json:"moved,omitempty"`
	// Known are the trees that failed twice since the train left. They go with
	// the train, once its last group is done.
	Known []FailedTree `json:"known,omitempty"`
}

// FailedTree is a tree whose checks failed twice, in the build Train.
type FailedTree struct {
	Tree   string   `json:"tree"`
	Train  int      `json:"train"`
	Checks []string `json:"checks,omitempty"`
}

// Kinds of an Event.
const (
	// EventBoard: the pull request Pull gets on with the head Head.
	EventBoard = "board"
	// EventTime: nothing happened but time passed, see DecisionWait.
	EventTime = "time"
	// EventBuilt: the build of Train is Commit with the tree Tree; Conflicts are
	// left out of it. Commit is empty when all conflict.
	EventBuilt = "built"
	// EventChecked: the run Attempt of the checks of Commit, of Train, ended
	// Green, or not with the checks Failed.
	EventChecked = "checked"
	// EventMerged: Pull was merged for Train; the base is at Commit.
	EventMerged = "merged"
	// EventMergeFailed: the host did not merge Pull for Train, Error says why.
	EventMergeFailed = "merge_failed"
	// EventHeadChanged: the head of Pull is now Head.
	EventHeadChanged = "head_changed"
	// EventWithdraw: Pull is withdrawn.
	EventWithdraw = "withdraw"
	// EventBaseMoved: another hand moved the base to Commit.
	EventBaseMoved = "base_moved"
)

// Event is what happened.
type Event struct {
	Kind      string    `json:"kind"`
	Time      time.Time `json:"time"`
	Pull      int       `json:"pull,omitempty"`
	Head      string    `json:"head,omitempty"`
	Commit    string    `json:"commit,omitempty"`
	Tree      string    `json:"tree,omitempty"`
	Train     int       `json:"train,omitempty"`
	Attempt   int       `json:"attempt,omitempty"`
	Green     bool      `json:"green,omitempty"`
	Failed    []string  `json:"failed,omitempty"`
	Conflicts []int     `json:"conflicts,omitempty"`
	Error     string    `json:"error,omitempty"`
}

// Kinds of a Decision. The first four ask for something to be done, the others
// say what became of a pull request or a train.
const (
	// DecisionWait asks for an EventTime once At has passed.
	DecisionWait = "wait"
	// DecisionBuild asks to merge the heads of Cars one after the other onto
	// BaseCommit, on the branch Branch; EventBuilt answers. A result whose tree
	// is one of Known gets no branch, as its checks are not run.
	DecisionBuild = "build"
	// DecisionCheck asks for the run Attempt of the checks of Commit;
	// EventChecked answers.
	DecisionCheck = "check"
	// DecisionMerge asks to merge Pull at Head into the base that is at
	// BaseCommit; EventMerged or EventMergeFailed answers.
	DecisionMerge = "merge"
	// DecisionMerged says that Pull is merged.
	DecisionMerged = "merged"
	// DecisionLeftOut says that Pull is left out, with the Checks that failed
	// when its code is CodeRed.
	DecisionLeftOut = "left_out"
	// DecisionWithdrawn says that Pull is off as it was withdrawn.
	DecisionWithdrawn = "withdrawn"
	// DecisionFlaky names the Checks that failed and passed on the same commit.
	DecisionFlaky = "flaky"
	// DecisionKnown says that the build Commit of Train, of Cars, is not tested:
	// its tree failed the Checks twice in the build From.
	DecisionKnown = "known"
	// DecisionClose says that Train is over; its branch is not used again.
	DecisionClose = "close"
)

// Code is the kind of reason of a decision.
type Code string

// The codes, a closed list, see Codes.
const (
	CodeWaiting     Code = "waiting"
	CodeFull        Code = "full"
	CodeWaited      Code = "waited"
	CodeSplit       Code = "split"
	CodeNextHalf    Code = "next_half"
	CodeRebuilt     Code = "rebuilt"
	CodeBuilt       Code = "built"
	CodeRepeat      Code = "repeat"
	CodeGreen       Code = "green"
	CodeMerged      Code = "merged"
	CodeFlaky       Code = "flaky"
	CodeConflict    Code = "conflict"
	CodeRed         Code = "red"
	CodeHeadChanged Code = "head_changed"
	CodeWithdrawn   Code = "withdrawn"
	CodeBaseMoved   Code = "base_moved"
	CodeRefused     Code = "refused"
	CodeKnown       Code = "known"
)

// Codes returns every code a decision may carry.
func Codes() []Code {
	return []Code{CodeWaiting, CodeFull, CodeWaited, CodeSplit, CodeNextHalf, CodeRebuilt, CodeBuilt,
		CodeRepeat, CodeGreen, CodeMerged, CodeFlaky, CodeConflict, CodeRed, CodeHeadChanged,
		CodeWithdrawn, CodeBaseMoved, CodeRefused, CodeKnown}
}

// Head is a pull request at a commit.
type Head struct {
	Pull int    `json:"pull"`
	Head string `json:"head"`
}

// Decision is one thing the train decided.
type Decision struct {
	Kind string `json:"kind"`
	Code Code   `json:"code"`
	// Reason is Code as a sentence.
	Reason     string    `json:"reason"`
	At         time.Time `json:"at,omitzero"`
	Train      int       `json:"train,omitempty"`
	Branch     string    `json:"branch,omitempty"`
	BaseCommit string    `json:"base_commit,omitempty"`
	Cars       []Head    `json:"cars,omitempty"`
	Commit     string    `json:"commit,omitempty"`
	Attempt    int       `json:"attempt,omitempty"`
	Pull       int       `json:"pull,omitempty"`
	Head       string    `json:"head,omitempty"`
	Checks     []string  `json:"checks,omitempty"`
	Known      []string  `json:"known,omitempty"`
	From       int       `json:"from,omitempty"`
}

// Branch returns the name of the branch of the train number of the base.
func Branch(base string, number int) string {
	return BranchPrefix + base + "/" + strconv.Itoa(number)
}
