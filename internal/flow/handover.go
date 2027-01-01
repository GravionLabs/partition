package flow

// The codes of a handover (Action.Code): the kind of its reason, for a reader
// that words or links it. docs/handover.md has a section for each. A code is
// recorded in the log, so none is renamed.
const (
	// CodeWorkflowFiles: the merge was refused, as the pull request changes a workflow file.
	CodeWorkflowFiles = RefusedWorkflowFiles
	// CodeProtectedPath: the merge was refused, as the pull request changes a
	// protected path the accepted text does not cover.
	CodeProtectedPath = RefusedProtectedPath
	// CodeMergeRefused: the merge was refused for another cause.
	CodeMergeRefused = "merge_refused"
	// CodeMergeFailed: the merge call failed too often.
	CodeMergeFailed = "merge_failed"
	// CodeBudgetUsed: the budget of worker sessions is used.
	CodeBudgetUsed = "budget_used"
	// CodeConflictBudgetUsed: the sessions that solve conflicts are used.
	CodeConflictBudgetUsed = "conflict_budget_used"
	// CodeSessionFailed: a session failed, on default twice in a row.
	CodeSessionFailed = "session_failed"
	// CodeSessionsCancelled: too many sessions in a row were cancelled.
	CodeSessionsCancelled = "sessions_cancelled"
	// CodeResultUnusable: the result of a session cannot be read or lacks what the flow needs.
	CodeResultUnusable = "result_unusable"
	// CodeBlocked: an implement session says that it cannot deliver, and why.
	CodeBlocked = "blocked"
	// CodeCriteriaUnproven: two approvals did not show that every criterion is met.
	CodeCriteriaUnproven = "criteria_unproven"
	// CodeNothingFixed: two fix sessions in a row left the head a review asked
	// to change.
	CodeNothingFixed = "nothing_fixed"
	// CodeRepairEscalated: a repair session says that a person has to decide.
	CodeRepairEscalated = "repair_escalated"
	// CodeNeedsPerson: a session asked to solve the handover says that only a
	// person can, and with which step.
	CodeNeedsPerson = "needs_person"
	// CodeChecksTimeout: the checks did not finish in time.
	CodeChecksTimeout = "checks_timeout"
	// CodeChecksNotStarted: GitHub did not start a check of the head.
	CodeChecksNotStarted = "checks_not_started"
	// CodeBaseRed: the checks of the head and of the base are red.
	CodeBaseRed = "base_red"
	// CodePullClosed: the pull request was closed without a merge.
	CodePullClosed = "pull_closed"
	// CodeWithdrawn: the issue was taken back.
	CodeWithdrawn = "withdrawn"
	// CodeTakenOver: a person took the item over.
	CodeTakenOver = "taken_over"
	// CodePersonMerges: the flow leaves the merge to a person.
	CodePersonMerges = "person_merges"
	// CodeStateUnreadable: the state of the item cannot be read.
	CodeStateUnreadable = "state_unreadable"
	// CodeNoPrompt: the policy has no prompt for a session.
	CodeNoPrompt = "no_prompt"
	// CodeNoVerdict: a review gave no verdict.
	CodeNoVerdict = "no_verdict"
	// CodeUnknownSession: a result of a session the flow does not know.
	CodeUnknownSession = "unknown_session"
	// CodeHeadUnknown: a new head the merge did not name.
	CodeHeadUnknown = "head_unknown"
	// CodeRepairUnexpected: a repair session that answers no disturbance.
	CodeRepairUnexpected = "repair_unexpected"
	// CodeReportWithheld: a report that names a security flaw of a public repository.
	CodeReportWithheld = "report_withheld"
	// CodeCostLimit: the known cost of the sessions reached the limit of the issue.
	CodeCostLimit = "cost_limit"
	// CodeWaitTooLong: a cause ends later than an item waits.
	CodeWaitTooLong = "wait_too_long"
	// CodeCauseRemains: a cause that ends by itself is still there after a wait.
	CodeCauseRemains = "cause_remains"
)

// HandoverCodes is the closed list of the codes; Check refuses a handover with
// another one.
var HandoverCodes = []string{
	CodeWorkflowFiles,
	CodeProtectedPath,
	CodeMergeRefused,
	CodeMergeFailed,
	CodeBudgetUsed,
	CodeConflictBudgetUsed,
	CodeSessionFailed,
	CodeSessionsCancelled,
	CodeResultUnusable,
	CodeBlocked,
	CodeCriteriaUnproven,
	CodeNothingFixed,
	CodeRepairEscalated,
	CodeNeedsPerson,
	CodeChecksTimeout,
	CodeChecksNotStarted,
	CodeBaseRed,
	CodePullClosed,
	CodeWithdrawn,
	CodeTakenOver,
	CodePersonMerges,
	CodeStateUnreadable,
	CodeNoPrompt,
	CodeNoVerdict,
	CodeUnknownSession,
	CodeHeadUnknown,
	CodeRepairUnexpected,
	CodeReportWithheld,
	CodeCostLimit,
	CodeWaitTooLong,
	CodeCauseRemains,
}
