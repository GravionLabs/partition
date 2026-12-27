// Package events holds the normalized events of the event log and the keys
// that make the same change one event, however it arrives.
package events

import (
	"context"
	"strconv"
	"strings"
	"time"

	"github.com/GravionLabs/partition/internal/store"
)

// SourceGitHub is the source of every event derived from GitHub. Webhooks and
// the reconciling reader share it, so their equal keys are duplicates.
const SourceGitHub = store.SourceGitHub

// Types of the events of GitHub.
const (
	ItemAccepted  = store.EventItemAccepted
	ItemWithdrawn = "item.withdrawn"
	// ItemClosed says that the issue of an accepted or withdrawn item is
	// closed, once per close.
	ItemClosed      = store.EventItemClosed
	PullOpened      = "pull_request.opened"
	PullHeadChanged = "pull_request.head_changed"
	PullMerged      = "pull_request.merged"
	PullClosed      = "pull_request.closed"
	ChecksCompleted = "checks.completed"
	// BaseRed and BaseGreen are events of a repository, not of an item: a
	// check of its base branch failed, and the base is green again.
	BaseRed   = "base.red"
	BaseGreen = "base.green"
	// BaseRepair is an event of a repository too, written by the dispatcher: an
	// issue was named as the repair of a red phase (BaseRepaired).
	BaseRepair = store.EventBaseRepair
	// The events of a replay run (docs/replay.md); their payload is a
	// store.ReplayRun.
	ReplayStarted  = store.EventReplayStarted
	ReplayFinished = store.EventReplayFinished
	ReplayStopped  = store.EventReplayStopped
	// ReleaseConflicting and ReleaseClean are events of a repository, not of
	// an item, so they wake no flow: a pull request from a release/* branch
	// into the default branch conflicts, and no longer does.
	ReleaseConflicting = "release.conflicting"
	ReleaseClean       = "release.clean"
	// CheckFlaky is an event of a repository, not of an item, so it wakes no
	// flow: a check failed on a commit and later passed on the same one.
	CheckFlaky = "check.flaky"
	// DefectReported and DefectWithdrawn are events of a repository, not of an
	// item, so they wake no flow: a bug issue counts, with the item it names
	// as the cause, and counts no more.
	DefectReported  = store.EventDefectReported
	DefectWithdrawn = store.EventDefectWithdrawn
)

// PlanRequested is an event of a repository, not of an item, so it wakes no
// flow: an open issue has the plan label of its repository. The dispatcher
// starts a task for it.
const PlanRequested = "plan.requested"

// Plan is the payload of PlanRequested.
type Plan struct {
	Repo  string `json:"repo"`
	Issue int    `json:"issue"`
	// Label is the plan label as configured.
	Label string `json:"label"`
	// TextSHA256 is the hash of the title and text of the issue.
	TextSHA256 string `json:"text_sha256"`
	// LabelEvent is the id of the latest event that set the label, so that a
	// label set anew asks again.
	LabelEvent int64 `json:"label_event"`
}

// PlanKey is the key of PlanRequested. after is the position of the request of
// the issue before it, 0 for the first: a text can change and change back.
func PlanKey(repo string, issue int, textSHA256 string, labelEvent, after int64) string {
	key := subject(repo, issue) + PlanRequested + "/" + textSHA256 + "/" + strconv.FormatInt(labelEvent, 10)
	if after != 0 {
		key += "/" + strconv.FormatInt(after, 10)
	}
	return key
}

// BreakdownRequested is an event of a repository, not of an item: an open
// Feature has the breakdown label of its repository. The dispatcher starts a
// task for it.
const BreakdownRequested = "breakdown.requested"

// Breakdown is the payload of BreakdownRequested.
type Breakdown struct {
	Repo  string `json:"repo"`
	Issue int    `json:"issue"`
	// Label is the breakdown label as configured.
	Label string `json:"label"`
	// LabelEvent is the id of the latest event that set the label: one such
	// event is one request.
	LabelEvent int64 `json:"label_event"`
}

// BreakdownKey is the key of BreakdownRequested. after is the position of the
// request of the issue before it, 0 for the first: GitHub names no event for a
// renamed label, whose id is then 0.
func BreakdownKey(repo string, issue int, labelEvent, after int64) string {
	key := subject(repo, issue) + BreakdownRequested + "/" + strconv.FormatInt(labelEvent, 10)
	if labelEvent == 0 && after != 0 {
		key += "/" + strconv.FormatInt(after, 10)
	}
	return key
}

// ItemReverted is the event of a merge that was taken back. The command of a
// person or the reactor writes it, with the source of the dispatcher; the item
// starts anew with its next acceptance.
const ItemReverted = "item.reverted"

// Reverted is the payload of ItemReverted.
type Reverted struct {
	// Pull is the merged pull request that is taken back, Commit its merge
	// commit.
	Pull   int    `json:"pull"`
	Commit string `json:"commit"`
	// Revert is the pull request that takes it back.
	Revert int    `json:"revert_pull"`
	Reason string `json:"reason"`
	// By is the login of the person, or partition.
	By string `json:"by"`
}

// RevertedKey is the key of ItemReverted: once per item and revert.
func RevertedKey(item store.ItemRef, revert int) string {
	return "reverted/" + item.String() + "/" + strconv.Itoa(revert)
}

// Calls is the payload of store.EventGitHubCalls: the calls of the dispatcher
// to GitHub from Since to the time of the event.
type Calls struct {
	Since time.Time `json:"since"`
	Calls []Call    `json:"calls"`
}

// Call counts the calls of one route with one token. Token names the token,
// such as installation:owner/repo; it is never the token itself.
type Call struct {
	Route       string `json:"route"`
	Token       string `json:"token"`
	Calls       int    `json:"calls"`
	NotModified int    `json:"not_modified"`
}

// Conclusions of ChecksCompleted.
const (
	ConclusionSuccess = "success"
	ConclusionFailure = "failure"
)

// Item is the payload of ItemAccepted and ItemWithdrawn.
type Item struct {
	Number     int    `json:"number"`
	BodySHA256 string `json:"body_sha256"`
	// Title is the title of the issue at acceptance. It is no part of the key:
	// an edited title alone accepts nothing again. Items accepted before the
	// event carried it have none.
	Title string `json:"title,omitempty"`
	// RequiredTags are the needs:<tag> labels, required of the item's jobs.
	RequiredTags []string `json:"required_tags,omitempty"`
	// Labels are all labels of the issue at acceptance, as GitHub names them.
	Labels []string `json:"labels,omitempty"`
	// Waiting is how many open issues of the repository waited for the item at
	// its acceptance, directly or through others; absent counts as none.
	Waiting int `json:"waiting,omitempty"`
	// Paths are those of the Touches: line of the issue at acceptance, the
	// files it plans to change; absent counts as no overlap with any item.
	Paths []string `json:"paths,omitempty"`
	// CostLimitUSD is the amount of the Cost limit: line of the issue at
	// acceptance; absent without a line that parses. It bounds what a report
	// may cost.
	CostLimitUSD float64 `json:"cost_limit_usd,omitempty"`
	// Tier is that of the Tier: line of the issue at acceptance, standard
	// without one; absent for an item accepted before the event carried it.
	Tier string `json:"tier,omitempty"`
	// ReleasedBy is who released the text and ReleasedByKind what that name
	// is, ByUser or ByGitHub; both are absent when nobody is named.
	ReleasedBy     string `json:"released_by,omitempty"`
	ReleasedByKind string `json:"released_by_kind,omitempty"`
	// User is the user of the releaser, whom the item belongs to from this
	// acceptance. Without one it belongs to the user of its repository, and
	// UserReason says why (store.Why...).
	User       string `json:"user,omitempty"`
	UserReason string `json:"user_reason,omitempty"`
}

// Closed is the payload of ItemClosed.
type Closed struct {
	Number int `json:"number"`
	// Reason is the one GitHub gives: completed, not_planned or duplicate.
	Reason   string    `json:"reason"`
	ClosedAt time.Time `json:"closed_at"`
}

// IssueClosedKey is the key of ItemClosed: once per close of the issue.
func IssueClosedKey(repo string, number int, closedAt time.Time) string {
	return subject(repo, number) + "issue_closed/" + strconv.FormatInt(closedAt.Unix(), 10)
}

// Pull is the payload of the pull request events.
type Pull struct {
	Pull    int    `json:"pull"`
	Head    string `json:"head"`
	HeadRef string `json:"head_ref,omitempty"`
	BaseRef string `json:"base_ref,omitempty"`
	// Fork marks a head in another repository.
	Fork bool `json:"fork,omitempty"`
	// Author is the login of who opened the pull request and AuthorType what
	// GitHub says they are, AuthorBot or User. Events of before have neither.
	Author     string `json:"author,omitempty"`
	AuthorType string `json:"author_type,omitempty"`
}

// AuthorBot is the AuthorType of a bot.
const AuthorBot = "Bot"

// DependencyBranch says whether a branch is one a bot updates dependencies on.
func DependencyBranch(ref string) bool {
	return strings.HasPrefix(ref, "renovate/") || strings.HasPrefix(ref, "dependabot/")
}

// What is new about a dependency update, the News of a DependencyReport.
const (
	DependencyRed    = "red"
	DependencyGreen  = "green"
	DependencyMerged = "merged"
	DependencyClosed = "closed"
)

// DependencyReport is what the dispatcher tells the tracker about a
// dependency update pull request.
type DependencyReport struct {
	Pull int
	// Head is the head commit the news is of, Base the base of the repository.
	Head string
	Base string
	News string
	// Failed names the checks that failed on Head, with DependencyRed.
	Failed []FailedCheck
	// Issue is the issue the log records for the pull request, 0 for none.
	Issue int
	// Create makes the issue when there is none.
	Create bool
}

// DependencyIssue is what came of a DependencyReport.
type DependencyIssue struct {
	// Number is the issue of the pull request, 0 when there is none.
	Number int
	// Wait, when set, says that nothing was written: the report is tried
	// again from then on.
	Wait time.Time
	// NotOne says that the pull request is no dependency update of a bot.
	NotOne bool
}

// DependencyAlert is an open Dependabot alert with a fixed version. Everything
// but Number and CreatedAt is text of an advisory or a repository.
type DependencyAlert struct {
	Number    int
	Ecosystem string
	Package   string
	// Range is the vulnerable version range, Fixed the first version outside.
	Range    string
	Fixed    string
	Severity string
	Manifest string
	// Advisory is the GHSA id.
	Advisory  string
	CreatedAt time.Time
}

// DependencyAlerts is what a read of the alerts of a repository gave.
type DependencyAlerts struct {
	Alerts []DependencyAlert
	// Missing, when set, says why the alerts can not be read and how to add
	// what is missing.
	Missing string
}

// AlertReport is what the dispatcher tells the tracker about alerts that are
// due and that the log names no issue for.
type AlertReport struct {
	Base   string
	Alerts []DependencyAlert
}

// NamedAlerts are the alerts an issue of the dispatcher names.
type NamedAlerts struct {
	Issue  int
	Alerts []int
}

// Checks is the payload of ChecksCompleted.
type Checks struct {
	Pull       int    `json:"pull"`
	Head       string `json:"head"`
	Conclusion string `json:"conclusion"`
	// Failed names the checks that failed, at most MaxFailedChecks. It is
	// absent on success and when they could not be read.
	Failed []FailedCheck `json:"failed_checks,omitempty"`
}

// MaxFailedChecks bounds the checks ChecksCompleted names.
const MaxFailedChecks = 20

// FlakyCheck is the payload of CheckFlaky.
type FlakyCheck struct {
	Repo  string `json:"repo"`
	Check string `json:"check"`
	// URL is the run that failed.
	URL    string `json:"url,omitempty"`
	Commit string `json:"commit"`
	Pull   int    `json:"pull"`
	// Item is the number of the item of the pull request, 0 without one.
	Item int `json:"item,omitempty"`
	// FailedAt is when the failure was read.
	FailedAt time.Time `json:"failed_at"`
}

// Defect is the payload of DefectReported and DefectWithdrawn.
type Defect struct {
	Repo string `json:"repo"`
	// Issue is the number of the bug issue.
	Issue int `json:"issue"`
	// Item is the number of the issue it names as the cause, absent for a bug
	// issue that names none. Nothing says that it is an item.
	Item int `json:"item,omitempty"`
	// CreatedAt is when the bug issue was created.
	CreatedAt time.Time `json:"created_at"`
}

// FlakyIssue is what came of reporting a flaky check to the tracker.
type FlakyIssue struct {
	// Number is the open issue of the check, 0 when there is none.
	Number int
	// Wait, when set, says that nothing was written: the report is tried
	// again from then on.
	Wait time.Time
}

// Code writes the name of a check as a Markdown code span on one line, so
// that it mentions nobody and links nothing.
func Code(name string) string {
	name = strings.Join(strings.Fields(name), " ")
	if r := []rune(name); len(r) > 200 {
		name = string(r[:200])
	}
	longest, run := 0, 0
	for _, r := range name {
		if r != '`' {
			run = 0
			continue
		}
		run++
		longest = max(longest, run)
	}
	fence := strings.Repeat("`", longest+1)
	if name == "" || strings.HasPrefix(name, "`") || strings.HasSuffix(name, "`") {
		name = " " + name + " "
	}
	return fence + name + fence
}

// RedBase is the payload of BaseRed.
type RedBase struct {
	Repo   string `json:"repo"`
	Branch string `json:"branch"`
	// Commit is the head of the base when it was seen red. The fault is in it
	// or in one of Merges, not necessarily in the head.
	Commit string        `json:"commit"`
	Failed []FailedCheck `json:"failed_checks"`
	// LastGreen is the last commit known to be green, empty with GreenUnknown.
	LastGreen    string `json:"last_green,omitempty"`
	GreenUnknown bool   `json:"green_unknown,omitempty"`
	// Merges are the commits of the base after LastGreen up to Commit, the
	// oldest first; with GreenUnknown those of the last 24 hours, at most 20.
	Merges []BaseMerge `json:"merges"`
}

// FailedCheck is a check that failed, of a head or of the base.
type FailedCheck struct {
	Name string `json:"name"`
	URL  string `json:"url,omitempty"`
}

// BaseMerge is one commit of the base. Pull is absent for a commit pushed
// without a pull request, Item for a pull request of no item.
type BaseMerge struct {
	Commit string `json:"commit"`
	Pull   int    `json:"pull,omitempty"`
	Item   int    `json:"item,omitempty"`
}

// GreenBase is the payload of BaseGreen.
type GreenBase struct {
	Repo   string `json:"repo"`
	Branch string `json:"branch"`
	Commit string `json:"commit"`
}

// BaseRepaired is the payload of BaseRepair.
type BaseRepaired struct {
	Repo   string `json:"repo"`
	Number int    `json:"number"`
	// Phase is the key of the base.red event that began the red phase.
	Phase string `json:"phase"`
	// Via says who knows it: the answer of a session of the role flow.KindRedBase
	// or flow.RoleRepair, a person (store.RepairByPerson) or the release of the
	// dispatcher (ReleaseKindRedRepair). By is the person, the item of the
	// session or partition.
	Via string `json:"via"`
	By  string `json:"by"`
}

// ReleasePull is the payload of ReleaseConflicting and ReleaseClean: the pull
// request and the pair of heads GitHub answered for.
type ReleasePull struct {
	Repo   string `json:"repo"`
	Pull   int    `json:"pull"`
	Branch string `json:"branch"`
	Head   string `json:"head"`
	// BaseBranch is the default branch, Base its head.
	BaseBranch string `json:"base_branch"`
	Base       string `json:"base"`
}

// ReleaseConflictKey is the key of ReleaseConflicting: once per pull request
// and pair of heads.
func ReleaseConflictKey(repo string, pull int, head, base string) string {
	return subject(repo, pull) + ReleaseConflicting + "/" + head + "/" + base
}

// ReleaseCleanKey is the key of the ReleaseClean that ends the conflict at the
// position.
func ReleaseCleanKey(repo string, pull int, conflict int64) string {
	return subject(repo, pull) + ReleaseClean + "/" + strconv.FormatInt(conflict, 10)
}

// States of a pull request in PullState.
const (
	StateOpen   = "OPEN"
	StateClosed = "CLOSED"
	StateMerged = "MERGED"
)

// Mergeable is the Mergeable of a pull request without a conflict.
const Mergeable = "MERGEABLE"

// Conflicting is the Mergeable of a pull request that conflicts with its
// base.
const Conflicting = "CONFLICTING"

// Unknown is the Mergeable of a pull request whose conflicts the code host has
// not worked out yet.
const Unknown = "UNKNOWN"

// PullState is what the merge reads of a pull request right before it
// merges: one read of the code host, not an event.
type PullState struct {
	// State is StateOpen, StateClosed or StateMerged.
	State string
	Head  string
	// Draft says that the pull request is a draft, which is not merged.
	Draft bool
	// Mergeable is MERGEABLE, CONFLICTING or UNKNOWN.
	Mergeable string
	// Checks is ConclusionSuccess when every check of Head has finished and
	// passed, ConclusionFailure when one failed, and empty while one runs or
	// none has started.
	Checks string
	// BaseChecks is the same for the head commit of the base branch.
	BaseChecks string
	// FailedChecks names the checks of Head that failed, each name once, and
	// BaseFailedChecks those of the base. A cancelled one did not fail. They
	// are empty when there are none or they cannot be read.
	FailedChecks, BaseFailedChecks []string
	// BaseRef is the name of the base branch.
	BaseRef string
	// ChangedFiles is the number of files the pull request changes.
	ChangedFiles int
}

// PullText is what a pull request says, and where it is from and into.
type PullText struct {
	Title, Body string
	// Branch is its head branch, Base the branch it is into.
	Branch, Base string
	// Commits are the messages of its commits.
	Commits []string
}

// subject is the start of every key: <repo>#<n>/ with the number of the item
// or pull request the event is about.
func subject(repo string, number int) string { return repo + "#" + strconv.Itoa(number) + "/" }

// AcceptedKey is the key of ItemAccepted.
func AcceptedKey(repo string, number int, bodySHA256 string) string {
	return subject(repo, number) + "ready/" + bodySHA256
}

// AcceptedAgainKey is the key of an ItemAccepted that follows an ItemWithdrawn
// at the position. The same text can be accepted again after each withdrawal,
// and both paths to GitHub find the same position in the log.
func AcceptedAgainKey(repo string, number int, bodySHA256 string, withdrawal int64) string {
	return AcceptedKey(repo, number, bodySHA256) + "/" + strconv.FormatInt(withdrawal, 10)
}

// WithdrawalOf is the key of the ItemWithdrawn that withdraws the acceptance
// with the key.
func WithdrawalOf(acceptedKey string) string {
	return strings.Replace(acceptedKey, "/ready/", "/withdrawn/", 1)
}

// HeadKey is the key of PullOpened and PullHeadChanged: one head commit is
// one event, whichever type the first sight of it gives.
func HeadKey(repo string, pull int, head string) string { return subject(repo, pull) + "head/" + head }

// MergedKey is the key of PullMerged.
func MergedKey(repo string, pull int) string { return subject(repo, pull) + "merged" }

// ClosedKey is the key of PullClosed.
func ClosedKey(repo string, pull int, head string) string {
	return subject(repo, pull) + "closed/" + head
}

// ChecksKey is the key of ChecksCompleted.
func ChecksKey(repo string, pull int, head, conclusion string) string {
	return subject(repo, pull) + "checks/" + head + "/" + conclusion
}

// FlakyKey is the key of CheckFlaky: once per check and commit.
func FlakyKey(repo, commit, check string) string {
	return subject(repo, 0) + CheckFlaky + "/" + commit + "/" + check
}

// DefectKey is the key of DefectReported: once per bug issue and cause, 0 for
// none. after is the position of the withdrawal of that pair, 0 for the first
// report: a line can go and come back.
func DefectKey(repo string, issue, item int, after int64) string {
	key := subject(repo, issue) + DefectReported + "/" + strconv.Itoa(item)
	if after != 0 {
		key += "/" + strconv.FormatInt(after, 10)
	}
	return key
}

// DefectWithdrawnKey is the key of the DefectWithdrawn that withdraws the
// DefectReported at the position.
func DefectWithdrawnKey(repo string, issue, item int, reported int64) string {
	return subject(repo, issue) + DefectWithdrawn + "/" + strconv.Itoa(item) + "/" + strconv.FormatInt(reported, 10)
}

// BaseKey is the key of BaseRed and BaseGreen. A repository has no number, so
// its subject is 0, which no item or pull request has: LatestPerSubject finds
// the last of the two there. after is the position of the one before, 0 for the
// first: a commit whose checks run again can turn red or green a second time.
func BaseKey(repo, typ, commit string, after int64) string {
	key := subject(repo, 0) + typ + "/" + commit
	if after != 0 {
		key += "/" + strconv.FormatInt(after, 10)
	}
	return key
}

// Log is what a source needs of the event log; *store.Store is one.
type Log interface {
	// AppendEvent stores an event once per source and key.
	AppendEvent(ctx context.Context, ev store.NewEvent) (position int64, duplicate bool, err error)
	// LatestPerSubject returns, for each number of a repository that starts a
	// key, the last event of the source among the types.
	LatestPerSubject(ctx context.Context, source, repo string, types ...string) (map[int]store.Event, error)
	// EventByKey returns the event of the source with the key, nil when there
	// is none.
	EventByKey(ctx context.Context, source, key string) (*store.Event, error)
	// RepoEventsSince returns the events of no item of the source and type
	// that were stored at since or later, in order.
	RepoEventsSince(ctx context.Context, source, typ string, since time.Time) ([]store.Event, error)
}

// RefineLabeled records that the refine label was set on an issue of a
// repository that starts refine runs after its label. It is an event of a
// repository, so it wakes no item.
const RefineLabeled = "refine.labeled"

// RefineLabel is the payload of RefineLabeled.
type RefineLabel struct {
	Repo  string `json:"repo"`
	Issue int    `json:"issue"`
	// Label is the refine label.
	Label string `json:"label"`
	// LabelEvent is the id of the event of the issue that set the label, At
	// when it did.
	LabelEvent int64     `json:"label_event"`
	At         time.Time `json:"at"`
}

// RefineLabelKey is the key of RefineLabeled.
func RefineLabelKey(repo string, issue int, labelEvent int64) string {
	return subject(repo, issue) + RefineLabeled + "/" + strconv.FormatInt(labelEvent, 10)
}

// SecretScanningAlerts is what a read of the secret scanning alerts of a
// repository answers. An alert is its number and nothing else: no secret, no
// type and no place of it goes further than the read.
type SecretScanningAlerts struct {
	// Open are the numbers of the open alerts.
	Open []int
	// Missing says what the app lacks to read them; the other field is empty.
	Missing string
}

// CodeScanningAlert is an open code scanning alert. Rule, Path and Line say
// where a flaw is: they go into no public place.
type CodeScanningAlert struct {
	Number int
	// Severity is critical, high, medium or low, empty for a note of no
	// severity.
	Severity  string
	Rule      string
	Path      string
	Line      int
	CreatedAt time.Time
}

// CodeScanningAlerts is what a read of the code scanning alerts of a
// repository gave.
type CodeScanningAlerts struct {
	Alerts []CodeScanningAlert
	// Missing says what has to be added before they can be read, empty when
	// they were.
	Missing string
}

// CodeScanningReport is what the dispatcher tells the tracker about code
// scanning alerts that are due.
type CodeScanningReport struct {
	// Batch names the issue, so that one written before a stop is found again.
	Batch  string
	Label  string
	Alerts []CodeScanningAlert
}

// CodeScanningIssue is an issue of code scanning alerts that the app wrote.
type CodeScanningIssue struct {
	Number int
	Batch  string
	Open   bool
}
