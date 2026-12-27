// Package protocol holds the messages of the worker protocol (docs/protocol.md)
// and validates them against the JSON Schemas in schema/protocol.
//
// A job is a flow-agnostic session: nothing here knows what a role means.
package protocol

import (
	"encoding/json"
	"log/slog"
	"slices"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

// Version is the protocol version this package speaks.
const Version = 1

// Paths of the six exchanges, all POST.
const (
	PathRegister  = "/v1/register"
	PathPull      = "/v1/pull"
	PathHeartbeat = "/v1/heartbeat"
	PathEvents    = "/v1/events"
	PathResult    = "/v1/result"
	// PathToken asks for a new token of the session app.
	PathToken = "/v1/token"
)

// Reasons of a refused registration.
const (
	ReasonUnknownToken    = "unknown_token"
	ReasonRevokedToken    = "revoked_token"
	ReasonProtocolVersion = "protocol_version"
)

// LeaseStatus says whether the lease of a request still holds.
type LeaseStatus string

const (
	StatusOK        LeaseStatus = "ok"
	StatusLeaseLost LeaseStatus = "lease_lost"
)

// Outcome of a session.
type Outcome string

const (
	OutcomeSucceeded Outcome = "succeeded"
	OutcomeFailed    Outcome = "failed"
	OutcomeCancelled Outcome = "cancelled"
)

// Names of the result shapes that ship with the protocol.
const (
	ResultPullRequest = "pull_request"
	ResultVerdict     = "verdict"
	ResultCommits     = "commits"
	ResultReport      = "report"
	// ResultCandidateReport is what the test of a release candidate reports
	// (ADR 0008).
	ResultCandidateReport = "candidate_report"
	// ResultReleasePoints is what the check after a release reports.
	ResultReleasePoints = "release_points"
	// ResultProposals is the result of a learn task.
	ResultProposals = "proposals"
	// ResultInvestigation is the report of a session of the report flow.
	ResultInvestigation = "investigation"
	// ResultReportCheck is what the second session says about that report.
	ResultReportCheck = "report_check"
	// ResultProjectReview is the report of a session of the flow
	// project-review; its check has the shape ResultReportCheck.
	ResultProjectReview = "project_review"
	// ResultBreakdown is the issues a breakdown proposes (see Breakdown); its
	// check has the shape ResultVerdict.
	ResultBreakdown = "breakdown"
	// ResultRefinement is the result of a refine task (see Refinement).
	ResultRefinement = "refinement"
	// ResultRefineAnswers is the result of the task that works the answers of
	// a person into the texts of a refine run (see RefinementAnswers).
	ResultRefineAnswers = "refine_answers"
)

// Message is a request or response of the protocol.
type Message interface {
	// definition is the schema of the message.
	definition() string
	version() int
}

// Header is the part every message carries.
type Header struct {
	ProtocolVersion int `json:"protocol_version"`
}

func (h Header) version() int { return h.ProtocolVersion }

// Harness is a coding agent of a worker with the accounts it can use.
type Harness struct {
	Harness  string   `json:"harness"`
	Accounts []string `json:"accounts"`
	// Models are those the store may choose for this harness (models of
	// worker.yaml). Without any, the store changes nothing for it, and Efforts
	// are not sent either.
	Models []string `json:"models,omitempty"`
	// Tiers are the tiers the worker has, of worker.yaml and of the settings it
	// took. A worker of a version before may name none. Efforts are those the
	// harness knows.
	Tiers   []string `json:"tiers,omitempty"`
	Efforts []string `json:"efforts,omitempty"`
	// NoTools says that the worker runs a session without tools (Session.NoTools)
	// with this harness. A worker that does not say so gets no such job.
	NoTools bool `json:"no_tools,omitempty"`
}

// MaxVersionLength bounds the version of a worker or dispatcher, in characters.
const MaxVersionLength = 64

// ValidVersion reports whether v can be named as the version of a worker or
// dispatcher: a short text without control characters.
func ValidVersion(v string) bool {
	return v != "" && utf8.ValidString(v) && utf8.RuneCountInString(v) <= MaxVersionLength &&
		!strings.ContainsFunc(v, unicode.IsControl)
}

// RegisterRequest announces a worker.
type RegisterRequest struct {
	Header
	Name      string    `json:"name"`
	Tags      []string  `json:"tags"`
	Harnesses []Harness `json:"harnesses"`
	Slots     int       `json:"slots"`
	// Version is that of the worker's binary; empty when it names none.
	Version string `json:"version,omitempty"`
	// MaxSlots is the bound the machine sets for the slots of the store; 0 is
	// none.
	MaxSlots int `json:"max_slots,omitempty"`
	// Revision is that of the settings the worker applies, 0 before it got
	// any. A worker that names none does not follow settings.
	Revision *int64 `json:"revision,omitempty"`
	// Refused are the keys of the settings the worker did not apply.
	Refused []RefusedSetting `json:"refused,omitempty"`
	// KeptWorktrees is the number of the kept worktrees of the worker and
	// KeptBytes the size of their files. Both are nil until the worker counted
	// them and after a count that failed.
	KeptWorktrees *int   `json:"kept_worktrees,omitempty"`
	KeptBytes     *int64 `json:"kept_bytes,omitempty"`
	// Kept names the kept worktrees by the job and lease of their session, at
	// most MaxKeptReported of them; KeptWorktrees counts all of them.
	Kept []KeptLease `json:"kept,omitempty"`
	// Preconditions are the checks of the machine for fenced sessions; absent
	// until the worker made them.
	Preconditions []Precondition `json:"preconditions,omitempty"`
}

// MaxKeptReported is how many kept worktrees a registration names at most.
const MaxKeptReported = 1000

// KeptLease is the job and lease of the session that left a kept worktree.
type KeptLease struct {
	Job   string `json:"job"`
	Lease string `json:"lease"`
}

// RegisterResponse accepts a worker (User, Worker) or refuses it (Reason).
type RegisterResponse struct {
	Header
	Accepted bool   `json:"accepted"`
	User     string `json:"user,omitempty"`
	Worker   string `json:"worker,omitempty"`
	Reason   string `json:"reason,omitempty"`
	// Settings are those of an accepted worker; absent when they could not be
	// read.
	Settings *SentSettings `json:"settings,omitempty"`
}

// Account is the limit state of one harness account.
type Account struct {
	Harness  string     `json:"harness"`
	Account  string     `json:"account"`
	AtLimit  bool       `json:"at_limit"`
	ResetsAt *time.Time `json:"resets_at,omitempty"`
}

// PullRequest asks for a job.
type PullRequest struct {
	Header
	FreeSlots int       `json:"free_slots"`
	Accounts  []Account `json:"accounts"`
	// Repos restricts the pull to jobs of these repositories, compared without
	// case; nil is every repository. An empty list is refused.
	Repos []string `json:"repos,omitzero"`
}

// PullResponse carries one job, or none when Job is nil.
type PullResponse struct {
	Header
	Job *Job `json:"job"`
	// Settings are absent when they could not be read.
	Settings *SentSettings `json:"settings,omitempty"`
}

// Job is a leased session.
type Job struct {
	JobID          string    `json:"job_id"`
	LeaseID        string    `json:"lease_id"`
	FencingToken   int64     `json:"fencing_token"`
	LeaseExpiresAt time.Time `json:"lease_expires_at"`
	User           string    `json:"user"`
	Session        Session   `json:"session"`
	// GitHubToken is the token of the session app for the repository of the
	// session; nil when the dispatcher has no session app.
	GitHubToken *SessionToken `json:"github_token,omitempty"`
}

// SessionToken is a short-lived GitHub token of the session app. It is never
// printed or logged.
type SessionToken struct {
	Token     string    `json:"token"`
	ExpiresAt time.Time `json:"expires_at"`
}

// String names the token by its end only.
func (t SessionToken) String() string {
	return "session token until " + t.ExpiresAt.UTC().Format(time.RFC3339)
}

// GoString is String, so that %#v shows no token either.
func (t SessionToken) GoString() string { return t.String() }

// LogValue is String.
func (t SessionToken) LogValue() slog.Value { return slog.StringValue(t.String()) }

// TokenRequest asks for a new token for the job of a lease.
type TokenRequest struct {
	Header
	Lease
	JobID string `json:"job_id"`
}

// TokenResponse carries the new token, or StatusLeaseLost and none.
type TokenResponse struct {
	Header
	Status      LeaseStatus   `json:"status"`
	GitHubToken *SessionToken `json:"github_token,omitempty"`
}

// Session is what the worker runs.
type Session struct {
	Repo   string `json:"repo"`
	Item   string `json:"item"`
	Role   string `json:"role"`
	Prompt string `json:"prompt"`
	// Ref is a branch to work on, or a commit to start detached at.
	Ref          string `json:"ref"`
	Base         string `json:"base"`
	Tier         string `json:"tier"`
	Harness      string `json:"harness"`
	Model        string `json:"model,omitempty"`
	ResultSchema string `json:"result_schema"`
	// NoTools asks for a session without tools; nil is a session as usual.
	NoTools *NoTools `json:"no_tools,omitempty"`
}

// NoTools are the limits of a session without tools (docs/worker.md). Such a
// session has no tool, no MCP server, nothing of the machine in its context and
// no GitHub token, and its result is read from the output of the harness.
type NoTools struct {
	// MaxCostUSD is the most the session may spend.
	MaxCostUSD float64 `json:"max_cost_usd"`
	// TimeLimitSeconds is the longest it may run; a shorter limit of the worker
	// holds instead.
	TimeLimitSeconds int `json:"time_limit_seconds"`
}

// Lease identifies the lease a request belongs to.
type Lease struct {
	LeaseID      string `json:"lease_id"`
	FencingToken int64  `json:"fencing_token"`
}

// HeartbeatRequest extends a lease.
type HeartbeatRequest struct {
	Header
	Lease
	Note string `json:"note"`
}

// HeartbeatResponse carries the new expiry, or StatusLeaseLost.
type HeartbeatResponse struct {
	Header
	Status         LeaseStatus `json:"status"`
	LeaseExpiresAt *time.Time  `json:"lease_expires_at,omitempty"`
	// Settings are absent when they could not be read.
	Settings *SentSettings `json:"settings,omitempty"`
}

// EventEntry is one agent-events event with an id unique within the lease.
type EventEntry struct {
	ID    string          `json:"id"`
	Event json.RawMessage `json:"event"`
}

// EventsRequest delivers a batch of session events.
type EventsRequest struct {
	Header
	Lease
	Events []EventEntry `json:"events"`
}

// EventsResponse lists the ids the dispatcher has stored, also earlier ones.
type EventsResponse struct {
	Header
	Status   LeaseStatus `json:"status"`
	Accepted []string    `json:"accepted,omitzero"`
}

// ResultRequest ends a session.
type ResultRequest struct {
	Header
	Lease
	Outcome Outcome `json:"outcome"`
	// Result has the shape of Session.ResultSchema, see ValidateResult.
	Result  json.RawMessage `json:"result,omitempty"`
	Summary string          `json:"summary"`
	// Usage is nil when the worker does not report it or no session started.
	Usage *Usage `json:"usage,omitempty"`
}

// Usage is what a session used. A nil value is not known.
type Usage struct {
	// DurationMS is how long the harness ran, measured by the worker.
	DurationMS *int64 `json:"duration_ms,omitempty"`
	Turns      *int64 `json:"turns,omitempty"`
	// CostUSD is the cost of the session as the harness names it.
	CostUSD *float64 `json:"cost_usd,omitempty"`
	// Models has one entry per model, also those of subagents.
	Models []ModelUsage `json:"models,omitempty"`
	// Effort is the effort the worker passed to the harness; empty when the
	// tier named none.
	Effort string `json:"effort,omitempty"`
	// Commands are the calls of the shell tool the worker saw, CommandMS the
	// time they ran, time shared by calls that overlap counted once.
	Commands  *int64 `json:"commands,omitempty"`
	CommandMS *int64 `json:"command_ms,omitempty"`
}

// ModelUsage is the part of one model in a session. A nil value is not known.
type ModelUsage struct {
	Model            string   `json:"model"`
	InputTokens      *int64   `json:"input_tokens,omitempty"`
	OutputTokens     *int64   `json:"output_tokens,omitempty"`
	CacheReadTokens  *int64   `json:"cache_read_tokens,omitempty"`
	CacheWriteTokens *int64   `json:"cache_write_tokens,omitempty"`
	CostUSD          *float64 `json:"cost_usd,omitempty"`
}

// ResultResponse says whether the result was taken.
type ResultResponse struct {
	Header
	Status LeaseStatus `json:"status"`
}

// PullRequestResult is the result shape pull_request.
type PullRequestResult struct {
	Number     int    `json:"number"`
	HeadCommit string `json:"head_commit"`
	// Reproduction is what an implement session shows of a bug when its prompt
	// asks for it. No result is refused for it, so it may have another shape on
	// the wire.
	Reproduction json.RawMessage `json:"reproduction,omitempty"`
	// ConflictFiles are the files that conflicted, see WithConflictFiles.
	ConflictFiles []string `json:"conflict_files,omitempty"`
}

// Reproduction is the test that fails without the fix of a bug, or why the bug
// cannot be shown by a test.
type Reproduction struct {
	Test    string `json:"test,omitempty"`
	Command string `json:"command,omitempty"`
	// Failure is the failing line of the output of Command without the fix.
	Failure string `json:"failure,omitempty"`
	NoTest  string `json:"no_test,omitempty"`
}

// Finding is one point of a verdict.
type Finding struct {
	Text string `json:"text"`
	Path string `json:"path,omitempty"`
	Line int    `json:"line,omitempty"`
	// Kind is one of FindingKinds, or empty when the review named none of them.
	Kind FindingKind `json:"kind,omitempty"`
}

// FindingKind says what a finding is about, so findings can be counted.
type FindingKind string

// The kinds of a finding. A review takes the first that fits, in this order.
const (
	KindCriterionMissed FindingKind = "criterion-missed"
	KindWrongBehavior   FindingKind = "wrong-behavior"
	KindTestMissing     FindingKind = "test-missing"
	KindTestWeak        FindingKind = "test-weak"
	KindDocsOutdated    FindingKind = "docs-outdated"
	KindRuleBroken      FindingKind = "rule-broken"
	KindDesign          FindingKind = "design"
	KindSecurity        FindingKind = "security"
	KindOther           FindingKind = "other"
	// KindUnknown is what a finding without a kind counts as. It is not one a
	// review can give.
	KindUnknown FindingKind = "unknown"
)

// FindingKinds are the kinds a review can give, in their order.
var FindingKinds = []FindingKind{
	KindCriterionMissed, KindWrongBehavior, KindTestMissing, KindTestWeak, KindDocsOutdated,
	KindRuleBroken, KindDesign, KindSecurity, KindOther,
}

// UnmarshalJSON reads a kind. Anything but one of FindingKinds, also a value
// that is no string, is no kind and no error: the review must not be lost.
func (k *FindingKind) UnmarshalJSON(data []byte) error {
	*k = ""
	var s string
	if json.Unmarshal(data, &s) == nil && slices.Contains(FindingKinds, FindingKind(s)) {
		*k = FindingKind(s)
	}
	return nil
}

// Counted is the kind a finding counts as.
func (k FindingKind) Counted() FindingKind {
	if !slices.Contains(FindingKinds, k) {
		return KindUnknown
	}
	return k
}

// RepairFault is a fault a repair session saw that is not of its change.
type RepairFault struct {
	Title string `json:"title"`
	// Check is the name of the failing test or check, Run the run that shows it.
	Check string `json:"check,omitempty"`
	Run   string `json:"run,omitempty"`
	Error string `json:"error,omitempty"`
	// Issue is the open issue the session found for it, zero for none.
	Issue int `json:"issue,omitempty"`
}

// VerdictResult is the result shape verdict.
type VerdictResult struct {
	Verdict  string    `json:"verdict"`
	Commit   string    `json:"commit"`
	Findings []Finding `json:"findings"`
	// Evidence is what a review shows for the acceptance criteria. No result is
	// refused for it, so an entry may have another shape on the wire.
	Evidence []Evidence `json:"evidence,omitempty"`
	// Faults are what a repair session reports. No result is refused for them
	// either.
	Faults []RepairFault `json:"faults,omitempty"`
	// Notes are what a review saw that does not block.
	Notes Notes `json:"notes,omitempty"`
	// Items and MainPath are what an acceptance tried, in the shape of a
	// candidate report. No result is refused for them, so they may have
	// another shape on the wire.
	Items    json.RawMessage `json:"items,omitempty"`
	MainPath json.RawMessage `json:"main_path,omitempty"`
}

// TriedPath is what an acceptance found on the main path of the product.
type TriedPath struct {
	Result string `json:"result"`
	Done   string `json:"done"`
}

// Evidence says whether a criterion is met, and by which test or place.
type Evidence struct {
	Criterion string `json:"criterion"`
	Met       bool   `json:"met"`
	Test      string `json:"test,omitempty"`
	Path      string `json:"path,omitempty"`
	Symbol    string `json:"symbol,omitempty"`
	Note      string `json:"note,omitempty"`
	// Pictures are the pictures of the pull request the review looked at, as
	// links or paths on the branch of the pictures.
	Pictures []string `json:"pictures,omitempty"`
}

// ReportEntry is one point of a report.
type ReportEntry struct {
	// Kind is fault or improvement.
	Kind    string `json:"kind"`
	Subject string `json:"subject"`
	// Events are the positions in the log the entry rests on.
	Events    []int64 `json:"events"`
	Figure    string  `json:"figure"`
	Direction string  `json:"direction"`
	Size      string  `json:"size"`
	Text      string  `json:"text"`
}

// ReportResult is the result shape report. Its schema refuses unknown fields.
type ReportResult struct {
	Entries []ReportEntry `json:"entries"`
}

// RuleProposal is one rule a learn session proposes.
type RuleProposal struct {
	// Cause names what the findings have in common.
	Cause string `json:"cause"`
	// Findings are the ids of the findings it rests on.
	Findings []string `json:"findings"`
	// Measure is gate, agents, lesson or issue-text.
	Measure string `json:"measure"`
	Wording string `json:"wording"`
	Helped  string `json:"helped"`
}

// Measures of a RuleProposal, the preferred first.
const (
	MeasureGate      = "gate"
	MeasureAgents    = "agents"
	MeasureLesson    = "lesson"
	MeasureIssueText = "issue-text"
)

// ProposalsResult is the result shape proposals. Its schema refuses unknown
// fields.
type ProposalsResult struct {
	Proposals []RuleProposal `json:"proposals"`
}

// Results of a criterion in a candidate report.
const (
	CriterionWorks   = "works"
	CriterionFails   = "fails"
	CriterionUntried = "untried"
)

// CandidateCriterion is what was found for one acceptance criterion, counted
// from 1 in the list the session was given.
type CandidateCriterion struct {
	Criterion int    `json:"criterion"`
	Result    string `json:"result"`
	// Done says what was done, or why it was not tried.
	Done string `json:"done"`
}

// CandidateItem is what was found for one item of a release.
type CandidateItem struct {
	Item     int                  `json:"item"`
	Criteria []CandidateCriterion `json:"criteria"`
}

// CandidateFault is a fault the test saw. Item, Criterion and Issue are zero
// when they are not known.
type CandidateFault struct {
	Title     string `json:"title"`
	Steps     string `json:"steps"`
	Expected  string `json:"expected"`
	Observed  string `json:"observed"`
	Item      int    `json:"item,omitempty"`
	Criterion int    `json:"criterion,omitempty"`
	Issue     int    `json:"issue,omitempty"`
}

// CandidateReportResult is the result shape candidate_report. Its schema
// refuses unknown fields.
type CandidateReportResult struct {
	Commit string           `json:"commit"`
	Items  []CandidateItem  `json:"items"`
	Faults []CandidateFault `json:"faults"`
}

// ReleaseCheckResult is the result shape release_points. Its schema refuses
// unknown fields.
type ReleaseCheckResult struct {
	Points []ReleaseCheckPoint `json:"points"`
}

// ReleaseCheckPoint is one point of the check after a release: whether it
// holds and what the session saw.
type ReleaseCheckPoint struct {
	Point string `json:"point"`
	Holds bool   `json:"holds"`
	Saw   string `json:"saw"`
}

// CommitsResult is the result shape commits.
type CommitsResult struct {
	Branch     string `json:"branch"`
	HeadCommit string `json:"head_commit"`
	// ConflictFiles are the files that conflicted, see WithConflictFiles.
	ConflictFiles []string `json:"conflict_files,omitempty"`
}

func (RegisterRequest) definition() string   { return "register.schema.json#/$defs/request" }
func (RegisterResponse) definition() string  { return "register.schema.json#/$defs/response" }
func (PullRequest) definition() string       { return "pull.schema.json#/$defs/request" }
func (PullResponse) definition() string      { return "pull.schema.json#/$defs/response" }
func (HeartbeatRequest) definition() string  { return "heartbeat.schema.json#/$defs/request" }
func (HeartbeatResponse) definition() string { return "heartbeat.schema.json#/$defs/response" }
func (EventsRequest) definition() string     { return "events.schema.json#/$defs/request" }
func (EventsResponse) definition() string    { return "events.schema.json#/$defs/response" }
func (ResultRequest) definition() string     { return "result.schema.json#/$defs/request" }
func (ResultResponse) definition() string    { return "result.schema.json#/$defs/response" }
func (TokenRequest) definition() string      { return "token.schema.json#/$defs/request" }
func (TokenResponse) definition() string     { return "token.schema.json#/$defs/response" }
