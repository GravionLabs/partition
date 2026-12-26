package protocol

import (
	"encoding/json"
	"fmt"
	"time"
)

// The read side (docs/read.md) is no part of the worker protocol: its messages
// carry ReadVersion as "version".
const ReadVersion = 1

// Paths of the read side, both GET.
const (
	PathState  = "/v1/state"
	PathStream = "/v1/events"
	// PathFindings takes the query parameters repo and number.
	PathFindings = "/v1/findings"
	// PathItemEvents takes repo and number, and optionally after and limit.
	PathItemEvents = "/v1/item-events"
	// PathTotals takes the query parameters since, until and repo.
	PathTotals = "/v1/totals"
	PathReport = "/v1/report"
	// PathTrends takes since, until, time_zone and repo.
	PathTrends = "/v1/trends"
	PathFlows  = "/v1/flows"
	PathIntake = "/v1/intake"
)

// PathSettings is where a signed-in person reads the settings, with GET, and
// changes one, with POST, on the web listener only (docs/read.md). The body of
// a POST is a SettingChange.
const PathSettings = "/v1/settings"

// MaxSettingBytes is the largest body of a SettingChange.
const MaxSettingBytes = 16 << 10

// The settings a signed-in person reads and changes.
const (
	// SettingCostLimit is the setting of the instance.
	SettingCostLimit = "daily_cost_limit"
	// SettingSchedule is that of a worker.
	SettingSchedule = "schedule"
	// SettingRepository is that of a repository: everything the store holds
	// of it.
	SettingRepository = "repository"
	// SettingAcceptLabel and SettingSkipLabels are the labels of the
	// instance.
	SettingAcceptLabel = "accept_label"
	SettingSkipLabels  = "skip_labels"
	// SettingWorkerDefaults are the settings of every worker, a setting of the
	// instance; SettingWorker those of one worker, which count before them.
	SettingWorkerDefaults = "worker_defaults"
	SettingWorker         = "worker"
)

// Why a request about settings is refused: the value of "error" in the
// refusal, beside RefusedNoRight.
const (
	RefusedInvalid  = "invalid"
	RefusedTooLarge = "too_large"
	// RefusedInvalidValue: the check of the command refuses the value.
	RefusedInvalidValue = "invalid_value"
	// RefusedNoWorker: there is no such worker.
	RefusedNoWorker = "no_worker"
	// RefusedChangedSince: the setting changed since the state the change
	// names.
	RefusedChangedSince = "changed_since"
)

// Setting is a setting with the state it is in. Revision names that state: it
// grows with every change and is 0 for a setting that was never set.
type Setting struct {
	Name     string `json:"name"`
	Repo     string `json:"repo,omitempty"`
	User     string `json:"user,omitempty"`
	Worker   string `json:"worker,omitempty"`
	Revision int64  `json:"revision"`
	// Value is null for no limit or no schedule.
	Value json.RawMessage `json:"value"`
	By    string          `json:"by,omitempty"`
	At    *time.Time      `json:"at,omitempty"`
}

// Settings is the answer of GET /v1/settings.
type Settings struct {
	Version  int       `json:"version"`
	Settings []Setting `json:"settings"`
}

// SettingChange asks to change a setting from the state Revision names. User
// and Worker are those of a schedule, Repo that of a repository.
type SettingChange struct {
	Name     string          `json:"name"`
	Repo     string          `json:"repo,omitempty"`
	User     string          `json:"user,omitempty"`
	Worker   string          `json:"worker,omitempty"`
	Revision int64           `json:"revision"`
	Value    json.RawMessage `json:"value"`
}

// SettingChangeResponse is the answer of a change: the setting as it is.
type SettingChangeResponse struct {
	Version int     `json:"version"`
	Setting Setting `json:"setting"`
}

// SettingConflict refuses a change of a setting that changed since, with the
// setting as it is.
type SettingConflict struct {
	Error   string  `json:"error"`
	Version int     `json:"version"`
	Setting Setting `json:"setting"`
}

// DecodeSettingChange reads the body of a change. An unknown field is refused.
func DecodeSettingChange(data []byte) (SettingChange, error) {
	var change SettingChange
	_, err := check("setting-change.schema.json", data)
	if err == nil {
		err = json.Unmarshal(data, &change)
	}
	if err != nil {
		return SettingChange{}, fmt.Errorf("setting change: %w", err)
	}
	return change, nil
}

// ValidateSettings checks the settings against their schema.
func ValidateSettings(data []byte) error {
	if _, err := check("settings.schema.json", data); err != nil {
		return fmt.Errorf("settings: %w", err)
	}
	return nil
}

// ValidateSettingChangeResponse checks the answer of a change against its
// schema.
func ValidateSettingChangeResponse(data []byte) error {
	if _, err := check("setting-change-response.schema.json", data); err != nil {
		return fmt.Errorf("setting change response: %w", err)
	}
	return nil
}

// ValidateSettingConflict checks a refused change against its schema.
func ValidateSettingConflict(data []byte) error {
	if _, err := check("setting-conflict.schema.json", data); err != nil {
		return fmt.Errorf("setting conflict: %w", err)
	}
	return nil
}

// PathTakeOver is the write of a signed-in person on an item, a POST on the web
// listener only (docs/read.md). Its body is a TakeOverRequest.
const PathTakeOver = "/v1/take-over"

// MaxTakeOverBytes is the largest body of a TakeOverRequest.
const MaxTakeOverBytes = 4 << 10

// Why a take-over is refused: the value of "error" in the refusal.
const (
	// RefusedNoRight: the role or the grant of the repository is missing.
	RefusedNoRight = "no_right"
	// RefusedMergeAsked: a merge was asked for, and it is not stopped.
	RefusedMergeAsked = "merge_asked"
	// RefusedTakenOver: the item is taken over already.
	RefusedTakenOver = "taken_over_already"
	// RefusedEnded: the item is handed over, merged or closed.
	RefusedEnded = "handed_over_or_ended"
	// RefusedNotInWork: no session of the item was started yet.
	RefusedNotInWork = "not_in_work"
	// RefusedNotDecided: the item goes on again, and the dispatcher has not
	// taken that yet; ask again.
	RefusedNotDecided = "not_decided_yet"
	// RefusedFlow: the flow of the item does not know the take-over.
	RefusedFlow = "flow_without_take_over"
)

// TakeOverRequest asks to take an item over.
type TakeOverRequest struct {
	Repo   string `json:"repo"`
	Number int    `json:"number"`
}

// TakeOverResponse is the answer of a take-over: the step the item goes to.
type TakeOverResponse struct {
	Version int    `json:"version"`
	Repo    string `json:"repo"`
	Number  int    `json:"number"`
	Step    string `json:"step"`
}

// DecodeTakeOver reads the body of a take-over. An unknown field is refused,
// unlike in the messages of workers.
func DecodeTakeOver(data []byte) (TakeOverRequest, error) {
	var request TakeOverRequest
	_, err := check("take-over.schema.json", data)
	if err == nil {
		err = json.Unmarshal(data, &request)
	}
	if err != nil {
		return TakeOverRequest{}, fmt.Errorf("take-over: %w", err)
	}
	return request, nil
}

// ValidateTakeOverResponse checks the answer of a take-over against its schema.
func ValidateTakeOverResponse(data []byte) error {
	if _, err := check("take-over-response.schema.json", data); err != nil {
		return fmt.Errorf("take-over response: %w", err)
	}
	return nil
}

// The writes of a signed-in person on pauses, the slots of workers and
// handed-over items, each a POST on the web listener only (docs/read.md).
const (
	PathPause    = "/v1/pause"
	PathUnpause  = "/v1/unpause"
	PathSlots    = "/v1/slots"
	PathGiveBack = "/v1/give-back"
	PathPriority = "/v1/priority"
)

// MaxWriteBytes is the largest body of these writes.
const MaxWriteBytes = 4 << 10

// Why they are refused, beside RefusedNoRight, RefusedInvalid,
// RefusedTooLarge, RefusedInvalidValue and RefusedNoWorker.
const (
	// RefusedNoRepo: the repository is granted to no user; for the open issues,
	// there is none, the reader may not see it or it is switched off.
	RefusedNoRepo = "no_repo"
	// RefusedNotHandedOver: the item is not handed over.
	RefusedNotHandedOver = "not_handed_over"
	// RefusedFinal: a handover is final on the flow of the item.
	RefusedFinal = "handover_final"
	// RefusedWithdrawn: the issue is closed or no longer ready.
	RefusedWithdrawn = "withdrawn"
	// RefusedSessionRuns: a session of the item still runs.
	RefusedSessionRuns = "session_running"
	// RefusedNoPermission: the item takes no permission for protected paths: it
	// is merged or closed, or its repository has no list of them.
	RefusedNoPermission = "no_permission_possible"
	// RefusedGivenBack: it was given back and that is not taken yet.
	RefusedGivenBack = "given_back_already"
)

// Kinds of a pause.
const (
	// PauseAll: nothing new starts and nothing is merged.
	PauseAll = "all"
	// PauseNewItems: no issue gets its first session; what was started goes on.
	PauseNewItems = "new_items"
)

// PauseRequest asks to pause or unpause a repository, or with an empty Repo
// the instance. Kind, PauseAll or PauseNewItems, and Reason are those of a
// pause; without a Kind it is PauseAll.
type PauseRequest struct {
	Repo   string `json:"repo,omitempty"`
	Kind   string `json:"kind,omitempty"`
	Reason string `json:"reason,omitempty"`
}

// PauseResponse is the answer of a pause or unpause: whether anything
// changed, and the pauses that hold the scope now.
type PauseResponse struct {
	Version int    `json:"version"`
	Repo    string `json:"repo,omitempty"`
	Changed bool   `json:"changed"`
	// Replaced says that a pause of everything replaced one of new items.
	Replaced bool        `json:"replaced,omitempty"`
	Pauses   []ReadPause `json:"pauses"`
}

// PriorityRequest asks to set the priority of an issue: high, normal or low.
type PriorityRequest struct {
	Repo     string `json:"repo"`
	Number   int    `json:"number"`
	Priority string `json:"priority"`
}

// PriorityResponse is the answer of a PriorityRequest.
type PriorityResponse struct {
	Version  int    `json:"version"`
	Repo     string `json:"repo"`
	Number   int    `json:"number"`
	Old      string `json:"old"`
	Priority string `json:"priority"`
	Changed  bool   `json:"changed"`
	// State is accepted, blocked or not_accepted.
	State string `json:"state"`
	// UnreleasedBlockers are those nobody released, which are not worked on,
	// each as owner/repo#n.
	UnreleasedBlockers []string `json:"unreleased_blockers"`
	// RaisedBy is the high issue that makes this one count as high.
	RaisedBy string `json:"raised_by,omitempty"`
}

// DecodePriority reads the body of a change of a priority.
func DecodePriority(data []byte) (PriorityRequest, error) {
	return decodeWrite[PriorityRequest]("priority.schema.json", data)
}

// ValidatePriorityResponse checks the answer of a change of a priority.
func ValidatePriorityResponse(data []byte) error {
	_, err := check("priority-response.schema.json", data)
	return err
}

// The paths of the writes of a signed-in person on an issue that is no item
// (ADR 0014), both POST on the web listener only.
const (
	PathReady  = "/v1/ready"
	PathRefine = "/v1/refine"
)

// Why a write on an issue is refused, beside RefusedNoRight, RefusedInvalid,
// RefusedNoRepo, RefusedNoGitHub and RefusedGitHubRead.
const (
	RefusedPullRequest   = "pull_request"
	RefusedIssueClosed   = "issue_closed"
	RefusedCollecting    = "collecting_issue"
	RefusedAlreadyItem   = "already_item"
	RefusedIssueChanged  = "issue_changed"
	RefusedRepositoryOff = "repository_off"
	RefusedRefinementOff = "refinement_off"
	RefusedGitHubWrite   = "github_write_failed"
	RefusedReleaseEnded  = "release_ended"
)

// Whether the ready mark is on the issue.
const (
	MarkWritten = "written"
	// MarkPending: the release is recorded and the dispatcher writes the mark
	// later.
	MarkPending = "pending"
)

// ReadyRequest asks to mark an issue as ready, with the title and the SHA-256
// of the body, its line endings as LF, that the person saw.
type ReadyRequest struct {
	Repo       string `json:"repo"`
	Number     int    `json:"number"`
	Title      string `json:"title"`
	BodySHA256 string `json:"body_sha256"`
}

// ReadyResponse is the answer of a ReadyRequest. SkipLabels, Blockers and
// Requires are what still holds the issue back.
type ReadyResponse struct {
	Version    int      `json:"version"`
	Repo       string   `json:"repo"`
	Number     int      `json:"number"`
	Mark       string   `json:"mark"`
	SkipLabels []string `json:"skip_labels"`
	Blockers   []string `json:"blockers"`
	Requires   []string `json:"requires"`
}

// RefineRequest asks to give an issue to the refinement.
type RefineRequest struct {
	Repo   string `json:"repo"`
	Number int    `json:"number"`
}

// RefineResponse is the answer of a RefineRequest. Added is false when the
// issue had the label already.
type RefineResponse struct {
	Version int    `json:"version"`
	Repo    string `json:"repo"`
	Number  int    `json:"number"`
	Label   string `json:"label"`
	Added   bool   `json:"added"`
}

// DecodeReady reads the body of a ready mark of the web app.
func DecodeReady(data []byte) (ReadyRequest, error) {
	return decodeWrite[ReadyRequest]("ready.schema.json", data)
}

// ValidateReadyResponse checks the answer of a ready mark.
func ValidateReadyResponse(data []byte) error {
	_, err := check("ready-response.schema.json", data)
	return err
}

// DecodeRefine reads the body of a handover to the refinement.
func DecodeRefine(data []byte) (RefineRequest, error) {
	return decodeWrite[RefineRequest]("refine.schema.json", data)
}

// ValidateRefineResponse checks the answer of a handover to the refinement.
func ValidateRefineResponse(data []byte) error {
	_, err := check("refine-response.schema.json", data)
	return err
}

// SlotsRequest asks to limit the slots of a worker, until a time or without
// end; Slots nil removes the limit.
type SlotsRequest struct {
	User   string     `json:"user"`
	Worker string     `json:"worker"`
	Slots  *int       `json:"slots"`
	Until  *time.Time `json:"until,omitempty"`
}

// SlotsResponse is the slots of a worker after a SlotsRequest.
type SlotsResponse struct {
	Version int    `json:"version"`
	User    string `json:"user"`
	Worker  string `json:"worker"`
	Max     int    `json:"max"`
	Used    int    `json:"used"`
	// Limit is that set by hand, nil without one.
	Limit *SlotsLimit `json:"limit"`
}

// SlotsLimit is a limit set by hand.
type SlotsLimit struct {
	Slots int        `json:"slots"`
	Until *time.Time `json:"until,omitempty"`
	By    string     `json:"by"`
}

// PathDismissTask is the write that dismisses a failed task, a POST on the web
// listener only (docs/read.md). Its body is a DismissTaskRequest.
const PathDismissTask = "/v1/dismiss-task"

// Why a dismissal is refused, beside RefusedNoRight.
const (
	// RefusedNoTask: there is no such task, or the person may not see it.
	RefusedNoTask = "no_task"
	// RefusedNotFailed: only a failed task is dismissed.
	RefusedNotFailed = "not_failed"
)

// DismissTaskRequest asks to dismiss a failed task; Number is that of the task.
type DismissTaskRequest struct {
	Repo   string `json:"repo"`
	Number int    `json:"number"`
}

// DismissTaskResponse is the answer of a DismissTaskRequest. Changed is false
// for a task that was dismissed already.
type DismissTaskResponse struct {
	Version int    `json:"version"`
	Repo    string `json:"repo"`
	Number  int    `json:"number"`
	Changed bool   `json:"changed"`
}

// DecodeDismissTask reads the body of a dismissal.
func DecodeDismissTask(data []byte) (DismissTaskRequest, error) {
	return decodeWrite[DismissTaskRequest]("dismiss-task.schema.json", data)
}

// ValidateDismissTaskResponse checks the answer of a dismissal.
func ValidateDismissTaskResponse(data []byte) error {
	_, err := check("dismiss-task-response.schema.json", data)
	return err
}

// PathAllowedPaths takes the query parameters repo and number, and a POST an
// AllowPathsRequest.
const PathAllowedPaths = "/v1/allowed-paths"

// AllowPathsRequest allows an issue every protected path, or takes that back.
type AllowPathsRequest struct {
	Repo   string `json:"repo"`
	Number int    `json:"number"`
	Allow  bool   `json:"allow"`
	// BodySHA256 is that of the accepted text the person saw; it is not needed
	// to take the permission back.
	BodySHA256 string `json:"body_sha256,omitempty"`
}

// AllowedPaths is the permission of an issue to change protected paths.
type AllowedPaths struct {
	Version int    `json:"version"`
	Repo    string `json:"repo"`
	Number  int    `json:"number"`
	// MayChange says that the reader may give the permission, or take it back.
	MayChange bool `json:"may_change"`
	// BodySHA256 is that of the accepted text, empty without one.
	BodySHA256 string `json:"body_sha256"`
	Allowed    bool   `json:"allowed"`
	// By and Since are who gave the permission that holds, and when.
	By    string     `json:"by,omitempty"`
	Since *time.Time `json:"since,omitempty"`
	// Never are the paths a person merges also with the permission.
	Never []string `json:"never"`
	// Merged are the paths the merge changed by the permission of MergedBy.
	Merged   []string `json:"merged"`
	MergedBy string   `json:"merged_by,omitempty"`
}

// DecodeAllowPaths reads the body of a permission.
func DecodeAllowPaths(data []byte) (AllowPathsRequest, error) {
	return decodeWrite[AllowPathsRequest]("allow-paths.schema.json", data)
}

// ValidateAllowedPaths checks an answer with a permission.
func ValidateAllowedPaths(data []byte) error {
	_, err := check("allowed-paths.schema.json", data)
	return err
}

// GiveBackRequest asks to give a handed-over item back.
type GiveBackRequest struct {
	Repo   string `json:"repo"`
	Number int    `json:"number"`
}

// GiveBackResponse is the answer of a GiveBackRequest.
type GiveBackResponse struct {
	Version int    `json:"version"`
	Repo    string `json:"repo"`
	Number  int    `json:"number"`
}

func decodeWrite[T any](schema string, data []byte) (T, error) {
	var request T
	_, err := check(schema, data)
	if err == nil {
		err = json.Unmarshal(data, &request)
	}
	if err != nil {
		var zero T
		return zero, fmt.Errorf("%s: %w", schema, err)
	}
	return request, nil
}

// DecodePause reads the body of a pause; an unknown field is refused, as by
// the other decoders of these writes.
func DecodePause(data []byte) (PauseRequest, error) {
	return decodeWrite[PauseRequest]("pause.schema.json", data)
}

// DecodeUnpause reads the body of an unpause, which has no reason.
func DecodeUnpause(data []byte) (PauseRequest, error) {
	return decodeWrite[PauseRequest]("unpause.schema.json", data)
}

// PathWorkers takes the changes of workers of an admin, on the web listener.
const PathWorkers = "/v1/workers"

// The actions of a WorkerChange.
const (
	WorkerAdd      = "add"
	WorkerNewToken = "new_token"
	WorkerRemove   = "remove"
)

// Why a change of a worker is refused, beside RefusedNoRight, RefusedInvalid,
// RefusedTooLarge, RefusedInvalidValue and RefusedNoWorker.
const (
	// RefusedWorkerExists: a worker of the name is not removed.
	RefusedWorkerExists = "worker_exists"
	// RefusedNoUser: there is no such user.
	RefusedNoUser = "no_user"
	// RefusedRunningSessions: the worker runs sessions; see WorkerRefused.
	RefusedRunningSessions = "running_sessions"
	// RefusedNoListener: the dispatcher does not know how workers reach it.
	RefusedNoListener = "no_listener"
)

// WorkerChange adds a worker, gives it a new token or removes it.
type WorkerChange struct {
	Action string `json:"action"`
	User   string `json:"user"`
	Worker string `json:"worker"`
}

// WorkerChangeResponse answers a WorkerChange. Token, Command and Config are
// those of a new token, which no other answer says again.
type WorkerChangeResponse struct {
	Version int    `json:"version"`
	User    string `json:"user"`
	Worker  string `json:"worker"`
	Token   string `json:"token,omitempty"`
	// Command starts the worker, Config is a worker.yaml to begin with.
	Command string `json:"command,omitempty"`
	Config  string `json:"config,omitempty"`
}

// WorkerRefused refuses the removal of a worker with running sessions.
type WorkerRefused struct {
	Error    string          `json:"error"`
	Sessions []WorkerSession `json:"sessions"`
}

// WorkerSession is a running session of a worker.
type WorkerSession struct {
	Repo   string `json:"repo"`
	Number int    `json:"number"`
	Kind   string `json:"kind"`
	Role   string `json:"role"`
}

// DecodeWorkerChange reads the body of a change of a worker.
func DecodeWorkerChange(data []byte) (WorkerChange, error) {
	return decodeWrite[WorkerChange]("worker-change.schema.json", data)
}

// ValidateWorkerChangeResponse and ValidateWorkerRefused check an answer
// against its schema.
func ValidateWorkerChangeResponse(data []byte) error {
	_, err := check("worker-change-response.schema.json", data)
	return err
}

func ValidateWorkerRefused(data []byte) error {
	_, err := check("worker-refused.schema.json", data)
	return err
}

// DecodeSlots reads the body of a limit of slots.
func DecodeSlots(data []byte) (SlotsRequest, error) {
	return decodeWrite[SlotsRequest]("slots.schema.json", data)
}

// DecodeGiveBack reads the body of a give-back.
func DecodeGiveBack(data []byte) (GiveBackRequest, error) {
	return decodeWrite[GiveBackRequest]("give-back.schema.json", data)
}

// ValidatePauseResponse, ValidateSlotsResponse and ValidateGiveBackResponse
// check an answer against its schema.
func ValidatePauseResponse(data []byte) error {
	_, err := check("pause-response.schema.json", data)
	return err
}

// ValidateSlotsResponse checks the answer of a limit of slots.
func ValidateSlotsResponse(data []byte) error {
	_, err := check("slots-response.schema.json", data)
	return err
}

// ValidateGiveBackResponse checks the answer of a give-back.
func ValidateGiveBackResponse(data []byte) error {
	_, err := check("give-back-response.schema.json", data)
	return err
}

// MaxTotalsDays is the longest period of a ReadTotals, ReadTrends and
// ReadReport in days. MaxTotalsPeriod is that in time: with the hour by which
// days of a time zone are longer when the clocks are set back within them.
const (
	MaxTotalsDays   = 90
	MaxTotalsPeriod = MaxTotalsDays*24*time.Hour + time.Hour
)

// WorkerSilentAfter is how long after it was last seen a worker counts as
// silent.
const WorkerSilentAfter = 2 * time.Minute

// Why no worker takes a waiting job: the reason of a ReadWaitingJob, the first
// that applies.
const (
	WaitPaused       = "paused"
	WaitCostLimit    = "daily_cost_limit"
	WaitUserDisabled = "user_disabled"
	WaitNotGranted   = "not_granted"
	// WaitOpenItemsLimit: its repository has as many items in work as its limit,
	// and no session of the item was started yet. It comes before what the
	// workers say.
	WaitOpenItemsLimit   = "open_items_limit"
	WaitNoWorker         = "no_worker"
	WaitNoWorkerSeen     = "no_worker_seen"
	WaitNoWorkerWithTags = "no_worker_with_tags"
	WaitNoFreeSlot       = "no_free_slot"
	WaitAccountsAtLimit  = "accounts_at_limit"
	WaitSlotLimit        = "slot_limit"
	WaitQueued           = "queued"
)

// Why the reader cannot read a repository: the code of a ReadUnreadableRepo.
const (
	UnreadableBaseBranchMissing = "base_branch_missing"
	UnreadableNotReachable      = "not_reachable"
	UnreadableNoPermission      = "no_permission"
	UnreadableReadFailed        = "read_failed"
)

// ReadUnreadableRepo is a repository whose last read by the reader of GitHub
// failed.
type ReadUnreadableRepo struct {
	Repo string `json:"repo"`
	Code string `json:"code"`
	// Reason is the fixed sentence of the code.
	Reason string `json:"reason"`
	// Branch is the missing base branch, only of base_branch_missing.
	Branch string `json:"branch,omitempty"`
	// Since is the first failure in a row.
	Since time.Time `json:"since"`
}

// The reasons an item holds up released issues of an idle instance.
const (
	HolderHandedOver  = "handed_over"
	HolderNotReleased = "not_released"
	HolderMergedOpen  = "merged_open"
)

// ReadIdle is the idle time of the instance that has not ended.
type ReadIdle struct {
	Since time.Time `json:"since"`
	// Holders are the items that hold up released issues, those that hold up
	// the most first.
	Holders []ReadIdleHolder `json:"holders"`
}

// ReadIdleHolder is an item that waits for a person, or a blocker.
type ReadIdleHolder struct {
	Repo   string `json:"repo"`
	Number int    `json:"number"`
	// Title is empty when the dispatcher does not know it.
	Title  string `json:"title,omitempty"`
	Reason string `json:"reason"`
	// Holds is the number of released issues it holds up, over any number of
	// steps; 0 for a handed-over item nothing else waits for.
	Holds int `json:"holds"`
}

// ReadState is the answer of GET /v1/state.
type ReadState struct {
	Version  int       `json:"version"`
	Position int64     `json:"position"`
	ReadAt   time.Time `json:"read_at"`
	// DispatcherVersion is empty when the dispatcher names none.
	DispatcherVersion string           `json:"dispatcher_version,omitempty"`
	Workers           []ReadWorker     `json:"workers"`
	Items             []ReadItem       `json:"items"`
	WaitingJobs       []ReadWaitingJob `json:"waiting_jobs"`
	Leases            []ReadLease      `json:"leases"`
	// BlockedIssues are no items. UnreadRepos were not read yet, so what
	// waits in them is unknown. A dispatcher of an older release sends neither.
	BlockedIssues []ReadBlockedIssue `json:"blocked_issues,omitzero"`
	UnreadRepos   []string           `json:"unread_repos,omitzero"`
	// UnreadableRepos are the reader's repositories whose last read failed. It
	// is left out when there is none, also by a dispatcher of an older release.
	UnreadableRepos []ReadUnreadableRepo `json:"unreadable_repos,omitempty"`
	// Pauses are those that hold, of the instance and of the reader's
	// repositories. A dispatcher of an older release sends none.
	Pauses []ReadPause `json:"pauses,omitzero"`
	// CostLimit is nil without a limit for the cost of a day.
	CostLimit *ReadCostLimit `json:"cost_limit,omitempty"`
	// Idle is nil while the instance is not idle.
	Idle *ReadIdle `json:"idle,omitempty"`
	// Tasks are no items, and their sessions are not in WaitingJobs and
	// Leases (ADR 0006). A dispatcher of an older release sends none.
	Tasks []ReadTask `json:"tasks,omitzero"`
	// Releases are, of each repository, the open release and the last ended
	// one (ADR 0008). A dispatcher of an older release sends none.
	Releases []ReadRelease `json:"releases,omitzero"`
	// Rhythms are those of the reader's repositories. A dispatcher of an older
	// release sends none, and none without a rhythm.
	Rhythms []ReadRhythm `json:"rhythms,omitzero"`
	// RedBases are the reader's repositories whose base branch is red. A
	// dispatcher of an older release sends none.
	RedBases []ReadRedBase `json:"red_bases,omitzero"`
	// SecretAlerts count the open secret scanning alerts of the reader's
	// repositories; absent without one.
	SecretAlerts []ReadSecretAlerts `json:"secret_alerts,omitzero"`
	// Backup says how old the last good backup is. A dispatcher of an older
	// release sends none.
	Backup *ReadBackup `json:"backup,omitempty"`
}

// ReadRedBase is the base branch of a repository that is red.
type ReadRedBase struct {
	Repo   string `json:"repo"`
	Branch string `json:"branch"`
	// Commit is the head of the base when it was seen red.
	Commit string    `json:"commit"`
	Since  time.Time `json:"since"`
	// URL is that of the first failed check, absent when it has none.
	URL string `json:"url,omitempty"`
}

// ReadSecretAlerts is how many secret scanning alerts of a repository are
// open. It says nothing of any of them.
type ReadSecretAlerts struct {
	Repo string `json:"repo"`
	Open int    `json:"open"`
}

// ReadBackup is the last good backup of the store.
type ReadBackup struct {
	// At is when it ended; absent when none is recorded.
	At *time.Time `json:"at,omitempty"`
	// TooOld says that it is older than backup.warn_after; false without that
	// key and without a backup.
	TooOld bool `json:"too_old"`
}

// Why no task of a rhythm starts.
const (
	RhythmPaused     = "paused"
	RhythmOpen       = "task_open"
	RhythmDailyLimit = "daily_cost_limit"
	RhythmCostLimit  = "cost_limit"
	RhythmWaiting    = "waiting"
	RhythmUnread     = "github_unread"
	RhythmRefused    = "refused"
	// RhythmProposals: too many proposals are open for an observation.
	RhythmProposals = "open_proposals"
)

// ReadRhythm is the rhythm of a kind of task in a repository.
type ReadRhythm struct {
	Repo string `json:"repo"`
	Kind string `json:"kind"`
	// One of EveryDays and EveryWeeks is set; a project review has weeks.
	EveryDays  int    `json:"every_days,omitempty"`
	EveryWeeks int    `json:"every_weeks,omitempty"`
	At         string `json:"at"`
	TimeZone   string `json:"time_zone"`
	// NextDue is when the next task is due; in the past while it does not
	// start.
	NextDue time.Time `json:"next_due"`
	// Code, one of the Rhythm codes, and Reason say why none starts.
	Code   string `json:"code,omitempty"`
	Reason string `json:"reason,omitempty"`
	// Skipped says why the last due start was left out.
	Skipped string `json:"skipped,omitempty"`
}

// ReadMilestone is the milestone of a release.
type ReadMilestone struct {
	Number int    `json:"number"`
	Title  string `json:"title"`
}

// ReadRelease is a release of the state.
type ReadRelease struct {
	// Milestone is the one that started the release; absent for a start by a
	// person. Left are its issues that are not in the candidate.
	Milestone *ReadMilestone `json:"milestone,omitempty"`
	Left      []string       `json:"left,omitempty"`
	Repo      string         `json:"repo"`
	Number    int            `json:"number"`
	User      string         `json:"user"`
	Step      string         `json:"step"`
	// Open says that the release has not ended.
	Open bool `json:"open"`
	// Commit is the one the release took, Items are the issues it holds.
	Commit string `json:"commit,omitempty"`
	Items  []int  `json:"items"`
	// Candidate is absent before there is one.
	Candidate *ReadCandidate `json:"candidate,omitempty"`
	// RunURL links the run that builds or built the candidate and, after the
	// merge, the release run once one is seen.
	RunURL string `json:"run_url,omitempty"`
	// Waiting says what an open release waits for; NeedsPerson that only a
	// person brings it on.
	Waiting     string `json:"waiting,omitempty"`
	NeedsPerson bool   `json:"needs_person,omitempty"`
	// Reason says why an ended release ended.
	Reason string `json:"reason,omitempty"`
	// EndedAt is when an ended release ended.
	EndedAt *time.Time `json:"ended_at,omitempty"`
	// ReleasedVersion is the version the release run of a released release
	// published, where it is known; that of the candidate can be another one.
	ReleasedVersion string `json:"released_version,omitempty"`
	// Commands are the names of the commands of partition release that apply
	// to an open release now: approve, continue and stop.
	Commands []string `json:"commands,omitempty"`
}

// ReadCandidate is what a release tries and releases.
type ReadCandidate struct {
	Commit  string `json:"commit"`
	Version string `json:"version,omitempty"`
	URL     string `json:"url,omitempty"`
}

// The states of a ReadCostLimit.
const (
	CostBelow   = "below"
	CostNear    = "near"
	CostReached = "reached"
)

// ReadCostLimit is the cost of the current day against its limit.
type ReadCostLimit struct {
	// Day is YYYY-MM-DD in TimeZone.
	Day      string  `json:"day"`
	TimeZone string  `json:"time_zone"`
	LimitUSD float64 `json:"limit_usd"`
	// SpentUSD is the sum of the known costs, so a lower bound.
	SpentUSD float64 `json:"spent_usd"`
	// State is below, near from 80 % of the limit on, or reached.
	State string `json:"state"`
	// SessionsWithoutCost counts the ended sessions of the day whose cost is
	// not known; WithoutCost names those of the reader's repositories.
	SessionsWithoutCost int      `json:"sessions_without_cost"`
	WithoutCost         []string `json:"without_cost"`
}

// ReadPause is a pause: no new work starts in its scope.
type ReadPause struct {
	// Repo is the paused repository, empty for the instance.
	Repo string `json:"repo,omitempty"`
	// Kind is PauseNewItems, or empty for a pause of everything, which is all a
	// dispatcher of an older release has.
	Kind   string    `json:"kind,omitempty"`
	Reason string    `json:"reason,omitempty"`
	By     string    `json:"by"`
	Since  time.Time `json:"since"`
}

// ReadTask is a task of the state.
type ReadTask struct {
	Repo   string `json:"repo"`
	Number int    `json:"number"`
	// Kind is the kind of the task, the name of its flow.
	Kind string `json:"kind"`
	User string `json:"user"`
	Step string `json:"step"`
	// Reason says why the task failed.
	Reason       string   `json:"reason,omitempty"`
	SessionsUsed int      `json:"sessions_used"`
	Budget       int      `json:"budget,omitempty"`
	Flow         ReadFlow `json:"flow"`
	// Waiting and Lease are its session that waits or runs.
	Waiting *ReadWaitingJob `json:"waiting,omitempty"`
	Lease   *ReadLease      `json:"lease,omitempty"`
	// RequestedAt is when the task was requested and EndedAt when it ended,
	// only for one that has. A dispatcher of an older release sends neither.
	RequestedAt *time.Time `json:"requested_at,omitempty"`
	EndedAt     *time.Time `json:"ended_at,omitempty"`
	// Wrote are the issues and pull requests of the task's repository that the
	// log names as written by it; absent without one, which also holds for the
	// kinds the log names none for. A dispatcher of an older release sends none.
	Wrote []ReadWritten `json:"wrote,omitempty"`
	// OvertakenBy, DismissedBy and Settled are of a failed task only; with any
	// of them it asks nothing of a person anymore. OvertakenBy is the newest
	// newer task for the same work, DismissedBy the person who dismissed it,
	// and Settled, of a sync task, what became of its release pull request.
	OvertakenBy int    `json:"overtaken_by,omitempty"`
	DismissedBy string `json:"dismissed_by,omitempty"`
	Settled     string `json:"settled,omitempty"`
}

// AsksPerson reports whether a failed task still asks something of a person
// (docs/flow.md, "Failed tasks").
func (t ReadTask) AsksPerson() bool {
	return t.Step == "failed" && t.OvertakenBy == 0 && t.DismissedBy == "" && t.Settled == ""
}

// The values of ReadTask.Settled: the release pull request of the task is
// merged or closed, or no longer conflicts.
const (
	SettledPullMerged = "pull_merged"
	SettledPullClosed = "pull_closed"
	SettledPullClean  = "pull_clean"
)

// The types of a ReadWritten.
const (
	WrittenIssue = "issue"
	WrittenPull  = "pull"
)

// ReadWritten is an issue or pull request a task wrote.
type ReadWritten struct {
	Type   string `json:"type"`
	Number int    `json:"number"`
}

// ReadBlockedIssue is an issue with the accept label that only open blockers
// hold back, as the last read of GitHub found it.
type ReadBlockedIssue struct {
	Repo   string `json:"repo"`
	Number int    `json:"number"`
	Title  string `json:"title"`
	User   string `json:"user"`
	// Blockers are the open ones, each as owner/repo#n.
	Blockers []string  `json:"blockers"`
	ReadAt   time.Time `json:"read_at"`
	// Priority and RaisedBy are those of a ReadItem.
	Priority string `json:"priority,omitempty"`
	RaisedBy string `json:"raised_by,omitempty"`
}

// Why a number of slots holds.
const (
	SlotsByMaximum  = "maximum"
	SlotsBySchedule = "schedule"
	SlotsByHand     = "by_hand"
)

// ReadWorker is a worker of the state.
type ReadWorker struct {
	User string `json:"user"`
	Name string `json:"name"`
	// UserDisabled marks a worker of a user who is switched off; a dispatcher
	// of an older release does not send it.
	UserDisabled bool `json:"user_disabled,omitempty"`
	// Version is empty when the worker named none: it is unknown.
	Version string `json:"version,omitempty"`
	// VersionDiffers is set when the versions of the worker and of the
	// dispatcher are both known and are not the same.
	VersionDiffers bool `json:"version_differs,omitempty"`
	// FollowsSettings says that the worker names the revision of the settings
	// it applies; one of an older release does not. The four fields after it
	// are only of a worker that does, and a dispatcher of an older release
	// sends none of the five.
	FollowsSettings  bool   `json:"follows_settings"`
	SettingsRevision *int64 `json:"settings_revision,omitempty"`
	// SettingsCurrent says whether the applied revision is the one that holds.
	SettingsCurrent *bool            `json:"settings_current,omitempty"`
	MaxSlots        int              `json:"max_slots,omitempty"`
	RefusedSettings []RefusedSetting `json:"refused_settings,omitempty"`
	Tags            []string         `json:"tags"`
	Slots           int              `json:"slots"`
	Used            int              `json:"used"`
	// Free is what the worker may still take, under its limit if it has one.
	Free int `json:"free"`
	// Limit is the number of its slots it may use, absent where its maximum
	// counts; LimitUntil is when that ends by itself.
	Limit      *int       `json:"limit,omitempty"`
	LimitUntil *time.Time `json:"limit_until,omitempty"`
	// SlotsBy says why that holds, one of the SlotsBy codes, and SlotsUntil
	// when it changes by itself. A dispatcher of an older release sends
	// neither.
	SlotsBy    string     `json:"slots_by,omitempty"`
	SlotsUntil *time.Time `json:"slots_until,omitempty"`
	// KeptWorktrees is the number of the kept worktrees on the machine of the
	// worker and KeptBytes their size, as of its last registration. Both are
	// absent when it did not report.
	KeptWorktrees *int   `json:"kept_worktrees,omitempty"`
	KeptBytes     *int64 `json:"kept_bytes,omitempty"`
	// Kept are the kept worktrees the last registration named; absent for a
	// worker that names none.
	Kept            []ReadKept     `json:"kept,omitempty"`
	LastSeen        *time.Time     `json:"last_seen,omitempty"`
	AccountsAtLimit []LimitAccount `json:"accounts_at_limit"`
}

// Why the commits of a kept worktree are of no use any more.
const (
	// EndedMerged: its item is merged.
	EndedMerged = "merged"
	// EndedClosed: its item ended with its issue closed.
	EndedClosed = "closed"
)

// ReadKept is a kept worktree of a worker and the item of its session.
type ReadKept struct {
	Job   string `json:"job"`
	Lease string `json:"lease"`
	// Repo and Number name the item; both are absent when the dispatcher does
	// not know the lease or the reader may not see the item. Kind is that of
	// an item that is no issue, "task" or "release".
	Repo   string `json:"repo,omitempty"`
	Number int    `json:"number,omitempty"`
	Kind   string `json:"kind,omitempty"`
	Title  string `json:"title,omitempty"`
	// Ended is EndedMerged or EndedClosed, absent for every other item.
	Ended string `json:"ended,omitempty"`
}

// LimitAccount is an account at its limit.
type LimitAccount struct {
	Harness  string     `json:"harness"`
	Account  string     `json:"account"`
	ResetsAt *time.Time `json:"resets_at,omitempty"`
}

// Why an item is inactive.
const (
	// InactiveWithdrawn: its issue was closed or taken back, and nothing of it
	// goes on: it is closed, handed over with a closed issue or never started.
	InactiveWithdrawn = "withdrawn"
	// InactiveRepo: its repository is not in partition.yaml any more.
	InactiveRepo = "repo_not_configured"
)

// ReadItem is an item of the state.
type ReadItem struct {
	Repo           string `json:"repo"`
	Number         int    `json:"number"`
	Title          string `json:"title,omitempty"`
	User           string `json:"user"`
	Step           string `json:"step"`
	HandoverReason string `json:"handover_reason,omitempty"`
	// HandoverCode is the kind of that reason (docs/handover.md); absent for a
	// handover recorded before there were codes. A dispatcher of an older
	// release does not send it.
	HandoverCode string `json:"handover_code,omitempty"`
	// HandoverSince is when the item was handed over, only for an item in the
	// step handover. A dispatcher of an older release does not send it.
	HandoverSince *time.Time `json:"handover_since,omitempty"`
	// Inactive says why nobody has to do anything for an item that is not
	// merged, one of the Inactive codes; absent for every other item.
	Inactive     string `json:"inactive,omitempty"`
	SessionsUsed int    `json:"sessions_used"`
	// Budget is the number of sessions the item may use; absent before it has
	// a policy.
	Budget int      `json:"budget,omitempty"`
	Pull   int      `json:"pull,omitempty"`
	Flow   ReadFlow `json:"flow"`
	// CanTakeOver says that the flow of the item knows the take-over, and
	// CanGiveBack that it goes on when a handed-over item is given back. Both
	// say nothing about the step of the item or the rights of the reader. A
	// dispatcher of an older release sends neither.
	CanTakeOver bool `json:"can_take_over"`
	CanGiveBack bool `json:"can_give_back"`
	// Priority is high or low, absent for normal; a blocker of a high issue
	// is high and RaisedBy names that issue as owner/repo#n. A dispatcher of
	// an older release sends neither.
	Priority string `json:"priority,omitempty"`
	RaisedBy string `json:"raised_by,omitempty"`
	// WaitsForRedBase says that the merge of the item waits for the red base of
	// its repository; absent for every other item. A dispatcher of an older
	// release does not send it.
	WaitsForRedBase bool `json:"waits_for_red_base,omitempty"`
	// WaitsForBlockers are the open blockers, each as owner/repo#n, of a
	// handed-over item whose issue is released again and waits only for them:
	// nobody has to do anything, and blocked_issues lists it too. Absent for
	// every other item, and not sent by a dispatcher of an older release.
	WaitsForBlockers []string `json:"waits_for_blockers,omitempty"`
}

// ReadFlow is the flow an item runs on.
type ReadFlow struct {
	Name    string `json:"name"`
	Version int    `json:"version"`
}

// ReadWaitingJob is a job no worker has taken.
type ReadWaitingJob struct {
	Job    string    `json:"job"`
	Repo   string    `json:"repo"`
	Number int       `json:"number"`
	User   string    `json:"user"`
	Role   string    `json:"role"`
	Since  time.Time `json:"since"`
	// Needs are the tags a worker must have; Reason is one of the Wait codes.
	// A dispatcher of an older release sends neither.
	Needs  []string `json:"needs"`
	Reason string   `json:"reason,omitempty"`
	// Place is the turn of the job among those of its user a worker can take
	// once a slot is free, from 1; a job that waits for another reason has none.
	Place int `json:"place,omitempty"`
	// Overlaps names the item in work, or at an earlier place, whose overlap
	// put a later job before this one, owner/repo#n.
	Overlaps string `json:"overlaps,omitempty"`
}

// ReadLease is a running lease.
type ReadLease struct {
	Job       string    `json:"job"`
	Lease     string    `json:"lease"`
	Repo      string    `json:"repo"`
	Number    int       `json:"number"`
	User      string    `json:"user"`
	Worker    string    `json:"worker"`
	Role      string    `json:"role"`
	Since     time.Time `json:"since"`
	ExpiresAt time.Time `json:"expires_at"`
}

// ReadFindings is the answer of GET /v1/findings: the reviews of one item,
// the oldest first.
type ReadFindings struct {
	Version int          `json:"version"`
	Repo    string       `json:"repo"`
	Number  int          `json:"number"`
	Reviews []ReadReview `json:"reviews"`
}

// ReadReview is the verdict of one review session.
type ReadReview struct {
	Job     string    `json:"job"`
	Time    time.Time `json:"time"`
	Verdict string    `json:"verdict"`
	// Commit is the reviewed commit; the lines of the findings are those of it.
	Commit   string    `json:"commit"`
	Findings []Finding `json:"findings"`
	// Evidence is what the review shows for the acceptance criteria; it is left
	// out when the review has none that can be read.
	Evidence []Evidence `json:"evidence,omitempty"`
}

// ReadItemEvents is the answer of GET /v1/item-events: a part of the events
// of one item, the oldest first.
type ReadItemEvents struct {
	Version int         `json:"version"`
	Repo    string      `json:"repo"`
	Number  int         `json:"number"`
	Events  []ReadEvent `json:"events"`
	// Position is where the next part, and then the stream, goes on; More says
	// that there is a next part.
	Position int64 `json:"position"`
	More     bool  `json:"more"`
}

// ValidateReadItemEvents checks a part of the events of an item against its
// schema.
func ValidateReadItemEvents(data []byte) error {
	if _, err := check("read-item-events.schema.json", data); err != nil {
		return fmt.Errorf("read item events: %w", err)
	}
	return nil
}

// ReadTotals is the answer of GET /v1/totals: the figures of the period since
// until, without until, of the items the reader may see.
type ReadTotals struct {
	Version int       `json:"version"`
	Since   time.Time `json:"since"`
	Until   time.Time `json:"until"`
	Repo    string    `json:"repo,omitempty"`
	// ReadAt is when the figures were worked out.
	ReadAt       time.Time `json:"read_at"`
	Merged       int       `json:"merged"`
	MergedByHand int       `json:"merged_by_hand"`
	Handovers    int       `json:"handovers"`
	// MedianLeadSeconds is null when partition merged no item in the period.
	MedianLeadSeconds *int64 `json:"median_lead_seconds"`
	// MedianWaitedForStartSeconds and MedianStartToMergedSeconds split the
	// lead time at the first session of each item; null when no merged item
	// had one.
	MedianWaitedForStartSeconds *int64 `json:"median_waited_for_start_seconds"`
	MedianStartToMergedSeconds  *int64 `json:"median_start_to_merged_seconds"`
	// P85LeadSeconds, P85WaitedForStartSeconds and P85StartToMergedSeconds are
	// the 85th percentiles of the three times, null when the median is. A
	// dispatcher of an older release sends none.
	P85LeadSeconds           *int64   `json:"p85_lead_seconds"`
	P85WaitedForStartSeconds *int64   `json:"p85_waited_for_start_seconds"`
	P85StartToMergedSeconds  *int64   `json:"p85_start_to_merged_seconds"`
	Cost                     ReadCost `json:"cost"`
}

// ReadReport is the answer of GET /v1/report: the quality and disturbance
// figures of the period since until, without until, the rates derived from
// them, its items and the releases that ended in it, of what the reader may
// see. It has no text of a finding
// and no reason of a handover.
type ReadReport struct {
	Version int       `json:"version"`
	Since   time.Time `json:"since"`
	Until   time.Time `json:"until"`
	Repo    string    `json:"repo,omitempty"`
	// ReadAt is when the figures were worked out.
	ReadAt           time.Time `json:"read_at"`
	Merged           int       `json:"merged"`
	MergedByHand     int       `json:"merged_by_hand"`
	Reverted         int       `json:"reverted"`
	Handovers        int       `json:"handovers"`
	Conflicts        int       `json:"conflicts"`
	RepairSessions   int       `json:"repair_sessions"`
	RepairsGaveBack  int       `json:"repairs_gave_back"`
	StoppedSessions  int       `json:"stopped_sessions"`
	LeaseLosses      int       `json:"lease_losses"`
	FaultsAfterMerge int       `json:"faults_after_merge"`
	ItemsWithFault   int       `json:"items_with_fault"`
	// MedianMergeToReportSeconds is null without a fault.
	MedianMergeToReportSeconds *int64            `json:"median_merge_to_report_seconds"`
	Faults                     []ReadReportBug   `json:"faults"`
	UnknownCauses              []ReadReportBug   `json:"unknown_causes"`
	WithoutCause               []ReadReportBug   `json:"without_cause"`
	Bases                      []ReadReportBase  `json:"bases"`
	FlakyChecks                []ReadReportFlaky `json:"flaky_checks"`
	Rates                      ReadReportRates   `json:"rates"`
	// MedianFirstWaitSeconds is the median wait for the first session of the
	// merged items with parts, null when nothing was recorded of why they waited.
	MedianFirstWaitSeconds *int64 `json:"median_waited_for_first_session_seconds"`
	// WaitReasons split the two waits of these items by reason.
	WaitReasons []ReadReportWait `json:"wait_reasons"`
	Items       []ReadReportItem `json:"items"`
	// ReleaseFigures are of the releases that ended in the period, Releases
	// those releases, the newest first. A dispatcher of an older version sends
	// neither.
	ReleaseFigures ReadReleaseFigures  `json:"release_figures"`
	Releases       []ReadReportRelease `json:"releases"`
	// Targets are the figures that have a target, absent without one.
	Targets []ReadReportTarget `json:"targets,omitempty"`
}

// ReadReportTarget is a figure with its target and result (docs/report.md).
type ReadReportTarget struct {
	// Figure is lead_p85, handover_rate, conflicts_per_merged_item or
	// release_success_rate.
	Figure string `json:"figure"`
	// Target is the most the value may be, for the success rate the least.
	Target float64 `json:"target"`
	// Value is not rounded; null without data.
	Value *float64 `json:"value"`
	// Result is met, missed, no_data or too_few_items.
	Result string `json:"result"`
	// Releases is the number behind the success rate, absent for the others.
	Releases *int `json:"releases,omitempty"`
}

// ReadReportWait is the time the merged items with parts waited for one reason.
type ReadReportWait struct {
	// Part is waited_for_first_session or waited_for_worker.
	Part string `json:"part"`
	// Reason is a protocol.Wait code, or unknown.
	Reason        string `json:"reason"`
	MeanSeconds   int64  `json:"mean_seconds"`
	MedianSeconds int64  `json:"median_seconds"`
	// Share is that of the reason in the waiting time of its part.
	Share float64 `json:"share"`
}

// ReadReleaseFigures count the releases that ended in the period.
type ReadReleaseFigures struct {
	Released int `json:"released"`
	Failed   int `json:"failed"`
	Stopped  int `json:"stopped"`
	Empty    int `json:"empty"`
	// SuccessRate is Released by Released, Failed and Stopped; null without
	// one of these.
	SuccessRate *float64 `json:"success_rate"`
	// MedianLeadSeconds is from the request to the release of the released
	// ones; null without one.
	MedianLeadSeconds *int64 `json:"median_lead_seconds"`
}

// ReadReportRelease is a release that ended in the period.
type ReadReportRelease struct {
	Repo   string `json:"repo"`
	Number int    `json:"number"`
	// Step is how it ended.
	Step string `json:"step"`
	// Version is the one the release run published, empty where none is known.
	Version         string    `json:"version,omitempty"`
	RequestedAt     time.Time `json:"requested_at"`
	EndedAt         time.Time `json:"ended_at"`
	DurationSeconds int64     `json:"duration_seconds"`
	// URL is that of the release on GitHub, absent without one.
	URL string `json:"url,omitempty"`
}

// ReadReportBug is a bug issue that counts, with the issue it names as its
// cause.
type ReadReportBug struct {
	Repo  string `json:"repo"`
	Issue int    `json:"issue"`
	// Item is absent for a bug issue without a cause.
	Item int `json:"item,omitempty"`
	// MergeToReportSeconds is set for a fault only.
	MergeToReportSeconds *int64 `json:"merge_to_report_seconds,omitempty"`
}

// ReadReportBase is the red time of the base of a repository in the period.
type ReadReportBase struct {
	Repo       string `json:"repo"`
	RedTimes   int    `json:"red_times"`
	RedSeconds int64  `json:"red_seconds"`
	RedAtEnd   bool   `json:"red_at_end"`
}

// ReadReportFlaky is a check that failed and later passed on the same commit.
type ReadReportFlaky struct {
	Repo        string   `json:"repo"`
	Check       string   `json:"check"`
	Commits     []string `json:"commits"`
	FixSessions int      `json:"fix_sessions"`
}

// ReadReportRates are the rates of a period; a rate without data is null.
type ReadReportRates struct {
	FirstRoundReviews       int      `json:"first_round_reviews"`
	FirstRoundApprovals     int      `json:"first_round_approvals"`
	FirstRoundApprovalShare *float64 `json:"first_round_approval_share"`
	ReviewRoundsPerItem     *float64 `json:"review_rounds_per_item"`
	// NewFindings is null when no item was merged.
	NewFindings          []ReadReportKind `json:"new_findings_per_merged_item"`
	HandoverRate         *float64         `json:"handover_rate"`
	HandoverCodes        []ReadReportCode `json:"handover_codes"`
	FaultsPerMergedItem  *float64         `json:"faults_per_merged_item"`
	CostPerMergedItemUSD *float64         `json:"cost_usd_per_merged_item"`
	CostSessions         ReadCoverage     `json:"cost_per_merged_item_coverage"`
}

// ReadReportKind is the new findings of one kind per merged item.
type ReadReportKind struct {
	Kind          FindingKind `json:"kind"`
	PerMergedItem float64     `json:"findings_per_merged_item"`
}

// ReadReportCode is how often handovers had a code; "unknown" is that of a
// handover from before there were codes.
type ReadReportCode struct {
	Code  string `json:"code"`
	Count int    `json:"count"`
}

// ReadCoverage is the number of ended sessions a cost is known for, of all of
// them.
type ReadCoverage struct {
	Known    int `json:"known_sessions"`
	Sessions int `json:"sessions"`
}

// ReadReportItem is an item of the period.
type ReadReportItem struct {
	Repo    string `json:"repo"`
	Number  int    `json:"number"`
	Outcome string `json:"outcome"`
	// LeadSeconds is null for an item that was not merged.
	LeadSeconds *int64         `json:"lead_seconds"`
	Sessions    map[string]int `json:"sessions"`
	// CostUSD is the sum of the known costs, null when none is known.
	CostUSD             *float64 `json:"cost_usd"`
	SessionsWithoutCost int      `json:"sessions_without_cost"`
	ReviewRounds        int      `json:"review_rounds"`
	// MergedAt is when the item was merged, by partition or by hand, for a
	// merge the period counts; null otherwise.
	MergedAt *time.Time `json:"merged_at"`
	// HandedOverAt are the times of the handovers in the period.
	HandedOverAt []time.Time `json:"handed_over_at"`
	// Reverted says that a merge of the item was taken back in the period.
	Reverted    bool `json:"reverted"`
	Conflicts   int  `json:"conflicts"`
	LeaseLosses int  `json:"lease_losses"`
}

// ValidateReadReport checks the report of a period against its schema.
func ValidateReadReport(data []byte) error {
	if _, err := check("read-report.schema.json", data); err != nil {
		return fmt.Errorf("read report: %w", err)
	}
	return nil
}

// ReadCost is the cost of the sessions of a period that ended.
type ReadCost struct {
	// USD is the sum of the known costs, null when none is known.
	USD              *float64 `json:"usd"`
	Sessions         int      `json:"sessions"`
	SessionsWithCost int      `json:"sessions_with_cost"`
}

// ReadTrends is the answer of GET /v1/trends: the figures of the period since
// until, without until, per day of TimeZone, per repository and per worker.
type ReadTrends struct {
	Version  int       `json:"version"`
	Since    time.Time `json:"since"`
	Until    time.Time `json:"until"`
	TimeZone string    `json:"time_zone"`
	Repo     string    `json:"repo,omitempty"`
	// ReadAt is when the figures were worked out.
	ReadAt time.Time `json:"read_at"`
	// Days are the days of the period that have begun, the oldest first.
	Days    []ReadTrendDay    `json:"days"`
	Repos   []ReadTrendRepo   `json:"repos"`
	Workers []ReadTrendWorker `json:"workers"`
}

// ReadTrendFigures are the figures of a day or of a repository.
type ReadTrendFigures struct {
	Merged       int `json:"merged"`
	MergedByHand int `json:"merged_by_hand"`
	Handovers    int `json:"handovers"`
	// MedianLeadSeconds is null when partition merged no item.
	MedianLeadSeconds *int64 `json:"median_lead_seconds"`
	// MedianWaitedForStartSeconds and MedianStartToMergedSeconds split the
	// lead time at the first session of each item; null when no merged item
	// had one.
	MedianWaitedForStartSeconds *int64 `json:"median_waited_for_start_seconds"`
	MedianStartToMergedSeconds  *int64 `json:"median_start_to_merged_seconds"`
	// P85LeadSeconds, P85WaitedForStartSeconds and P85StartToMergedSeconds are
	// the 85th percentiles of the three times, null when the median is. A
	// dispatcher of an older release sends none.
	P85LeadSeconds           *int64   `json:"p85_lead_seconds"`
	P85WaitedForStartSeconds *int64   `json:"p85_waited_for_start_seconds"`
	P85StartToMergedSeconds  *int64   `json:"p85_start_to_merged_seconds"`
	Cost                     ReadCost `json:"cost"`
	// WorkingSeconds and WaitingSeconds are null when no item was open.
	WorkingSeconds *int64 `json:"working_seconds"`
	WaitingSeconds *int64 `json:"waiting_seconds"`
}

// ReadTrendDay are the figures of a day, YYYY-MM-DD.
type ReadTrendDay struct {
	Day string `json:"day"`
	ReadTrendFigures
}

// ReadTrendRepo are the figures of a repository over the whole period.
type ReadTrendRepo struct {
	Repo string `json:"repo"`
	ReadTrendFigures
}

// ReadTrendWorker is the use of the slots of a worker.
type ReadTrendWorker struct {
	User string `json:"user"`
	Name string `json:"name"`
	// SlotsLastRegistered are not those of the day: a share of use worked out
	// with them is an estimate for older days.
	SlotsLastRegistered int                  `json:"slots_last_registered"`
	Days                []ReadTrendWorkerDay `json:"days"`
}

// ReadTrendWorkerDay is the use of a worker on a day.
type ReadTrendWorkerDay struct {
	Day string `json:"day"`
	// BusySeconds is the time of all its sessions together, null without one.
	BusySeconds *int64 `json:"busy_seconds"`
}

// ReadIntake is the answer of GET /v1/intake: the open proposals and the
// issues with the accept label that are not accepted, by repository and number.
type ReadIntake struct {
	Version int       `json:"version"`
	ReadAt  time.Time `json:"read_at"`
	// UnreadRepos were not read completely yet, so their issues with the
	// accept label may be missing.
	Issues      []ReadIntakeIssue `json:"issues"`
	UnreadRepos []string          `json:"unread_repos"`
}

// ReadIntakeIssue is an issue of the intake. Code is proposal, skip_label,
// no_mark, mark_outdated, blocked or requires. A proposal that was not read
// since the start has no Title and CreatedAt, and ReadAt is when the log last
// saw it open.
type ReadIntakeIssue struct {
	Repo      string     `json:"repo"`
	Number    int        `json:"number"`
	User      string     `json:"user"`
	Title     string     `json:"title,omitempty"`
	CreatedAt *time.Time `json:"created_at,omitempty"`
	ReadAt    time.Time  `json:"read_at"`
	Code      string     `json:"code"`
}

// ReadFlows is the answer of GET /v1/flows: the registered flows and the
// routes of partition.yaml that lead to them.
type ReadFlows struct {
	Version int             `json:"version"`
	Flows   []ReadFlowEntry `json:"flows"`
	// Routes are those the reader may see, in the order they are tried.
	Routes []ReadRoute `json:"routes"`
}

// ReadFlowEntry is a registered flow with its versions.
type ReadFlowEntry struct {
	Name string `json:"name"`
	// Latest is the highest version, the one a new item starts on unless its
	// route names another.
	Latest int `json:"latest"`
	// Versions are ascending.
	Versions []ReadFlowDescription `json:"versions"`
}

// ReadFlowDescription is the steps of one version of a flow and what leads
// from one to the next.
type ReadFlowDescription struct {
	Version     int                  `json:"version"`
	Steps       []ReadFlowStep       `json:"steps"`
	Transitions []ReadFlowTransition `json:"transitions"`
}

// ReadFlowStep is one step of a flow. Kind is start, session, wait, merge,
// person or end.
type ReadFlowStep struct {
	Name string `json:"name"`
	Kind string `json:"kind"`
	// Role is that of the session of the step; absent for a step without.
	Role string `json:"role,omitempty"`
	// OtherRoles are roles whose session an item may get in this step instead
	// of that of Role.
	OtherRoles []string `json:"other_roles,omitempty"`
	// Optional says that a policy may switch the step off.
	Optional bool `json:"optional,omitempty"`
}

// ReadFlowTransition is one way from a step to another. From "*" is every
// step but the one it leads to and those that end an item.
type ReadFlowTransition struct {
	From  string `json:"from"`
	To    string `json:"to"`
	Cause string `json:"cause"`
	// Disturbance says that this is not the normal way of the flow.
	Disturbance bool `json:"disturbance,omitempty"`
}

// ReadRoute is a route of partition.yaml and what its policy says about the
// flow. It holds no prompt, path or secret.
type ReadRoute struct {
	// Repo and Label are those of the route; both are empty for the default
	// route.
	Repo   string `json:"repo,omitempty"`
	Label  string `json:"label,omitempty"`
	Policy string `json:"policy"`
	Flow   string `json:"flow"`
	// Version is the version new items start on.
	Version int `json:"version"`
	// StepsOff are the steps switched off, Gates the additional gates.
	StepsOff []string `json:"steps_off"`
	Gates    []string `json:"gates"`
}

// ReadEvent is one message of the stream.
type ReadEvent struct {
	Version  int       `json:"version"`
	Position int64     `json:"position"`
	Time     time.Time `json:"time"`
	Type     string    `json:"type"`
	// Item is null for an event of no item.
	Item *ReadItemRef `json:"item"`
	// Release names the release of an event of one; its Item is null.
	Release *ReadItemRef `json:"release,omitempty"`
	// Worker is present for a session event only.
	Worker *ReadWorkerRef  `json:"worker,omitempty"`
	Data   json.RawMessage `json:"data"`
}

// ReadItemRef names an item.
type ReadItemRef struct {
	Repo   string `json:"repo"`
	Number int    `json:"number"`
}

// ReadWorkerRef names a worker.
type ReadWorkerRef struct {
	User string `json:"user"`
	Name string `json:"name"`
}

// ValidateReadState checks a state snapshot against its schema.
func ValidateReadState(data []byte) error {
	if _, err := check("read-state.schema.json", data); err != nil {
		return fmt.Errorf("read state: %w", err)
	}
	return nil
}

// ValidateReadFindings checks the findings of an item against their schema.
func ValidateReadFindings(data []byte) error {
	if _, err := check("read-findings.schema.json", data); err != nil {
		return fmt.Errorf("read findings: %w", err)
	}
	return nil
}

// ValidateReadTotals checks the totals of a period against their schema.
func ValidateReadTotals(data []byte) error {
	if _, err := check("read-totals.schema.json", data); err != nil {
		return fmt.Errorf("read totals: %w", err)
	}
	return nil
}

// ValidateReadTrends checks the trends of a period against their schema.
func ValidateReadTrends(data []byte) error {
	if _, err := check("read-trends.schema.json", data); err != nil {
		return fmt.Errorf("read trends: %w", err)
	}
	return nil
}

// ValidateReadFlows checks the flows and routes against their schema.
func ValidateReadFlows(data []byte) error {
	if _, err := check("read-flows.schema.json", data); err != nil {
		return fmt.Errorf("read flows: %w", err)
	}
	return nil
}

// ValidateReadIntake checks the intake against its schema.
func ValidateReadIntake(data []byte) error {
	if _, err := check("read-intake.schema.json", data); err != nil {
		return fmt.Errorf("read intake: %w", err)
	}
	return nil
}

// ValidateReadEvent checks a message of the stream against its schema.
func ValidateReadEvent(data []byte) error {
	if _, err := check("read-event.schema.json", data); err != nil {
		return fmt.Errorf("read event: %w", err)
	}
	return nil
}
