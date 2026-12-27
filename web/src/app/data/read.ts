/**
 * The messages of the read side (docs/protocol.md, "Read side"). read-types.spec.ts holds these
 * types to the schemas in schema/protocol/: a property of a schema without a field here fails it.
 */
export interface ReadWorker {
  user: string;
  name: string;
  /** Set when the user of the worker is switched off. A dispatcher of an older release does not
   * send it. */
  user_disabled?: boolean;
  /** Absent when the worker named none: it is unknown. */
  version?: string;
  /** Set when the versions of worker and dispatcher are both known and are not the same. */
  version_differs?: boolean;
  tags: string[];
  slots: number;
  used: number;
  free: number;
  /** The number of its slots it may use, absent where its maximum counts, and when that ends. */
  limit?: number;
  limit_until?: string;
  /** Why the number holds and when that changes by itself (docs/read.md, "Slot limits"). A
   * dispatcher of an older release sends neither. */
  slots_by?: 'maximum' | 'schedule' | 'by_hand';
  slots_until?: string;
  /** The kept worktrees on the machine of the worker and their size in bytes (docs/read.md,
   * "Kept worktrees"). Absent when it did not report them. */
  kept_worktrees?: number;
  kept_bytes?: number;
  /** Those the last registration named. Absent when it named none. */
  kept?: ReadKept[];
  /** The preconditions for fenced sessions on the machine of the worker (docs/read.md,
   * "Preconditions of fenced sessions"). Absent when it reported none. */
  preconditions?: { check: string; result: 'yes' | 'no' | 'unknown'; reason: string }[];
  /** What the worker says about the settings of the store (docs/read.md, "Settings of the
   * workers"). A dispatcher of an older release sends none of it. */
  follows_settings?: boolean;
  settings_revision?: number;
  settings_current?: boolean;
  max_slots?: number;
  refused_settings?: { key: string; reason: string }[];
  last_seen?: string;
  accounts_at_limit: { harness: string; account: string; resets_at?: string }[];
}

/** A kept worktree of a worker and the item of its session (docs/read.md, "Kept worktrees"). */
export interface ReadKept {
  job: string;
  lease: string;
  /** Absent with `number` when the item is unknown or the reader may not see it. */
  repo?: string;
  number?: number;
  /** Of an item that is no issue. */
  kind?: 'task' | 'release';
  title?: string;
  /** Set when the kept commits are of no use: its item is merged or ended with its issue closed. */
  ended?: 'merged' | 'closed';
}

/** The priority of an issue (docs/queue.md). */
export type Priority = 'high' | 'normal' | 'low';

export interface ReadItem {
  repo: string;
  number: number;
  title?: string;
  user: string;
  step: string;
  handover_reason?: string;
  /** The kind of that reason; absent for a handover without one. */
  handover_code?: string;
  /** Since when it is handed over; only in the step handover, and not from an older dispatcher. */
  handover_since?: string;
  /** Why nobody has to act on it: its issue is closed or taken back, or its repository is gone. */
  inactive?: string;
  sessions_used: number;
  /** Absent before the item has a policy, and from an older dispatcher. */
  budget?: number;
  pull?: number;
  flow: { name: string; version: number };
  /** What the flow of the item knows; a dispatcher of an older release sends neither. */
  can_take_over?: boolean;
  can_give_back?: boolean;
  /** Absent for a normal one, and from an older dispatcher. */
  priority?: 'high' | 'low';
  /** The high issue that makes this one count as high, as `owner/repo#n`. */
  raised_by?: string;
  /** Its merge waits for the red base of its repository. */
  waits_for_red_base?: boolean;
  /**
   * The open blockers of a handed-over item whose issue is released again and
   * waits only for them; `blocked_issues` lists it too.
   */
  waits_for_blockers?: string[];
}

/** The answer of GET /v1/me: who the person is to the dispatcher. */
export interface ReadMe {
  user: string;
  /** `admin` and `operator`, whatever the provider calls them. */
  roles: string[];
  /** The address of the log viewer; absent without one, and from an older dispatcher. */
  log_viewer_url?: string;
}

export interface ReadWaitingJob {
  job: string;
  repo: string;
  number: number;
  user: string;
  role: string;
  since: string;
  needs?: string[];
  reason?: string;
  /** Its turn among the jobs of its user a free slot is all it waits for, from 1. */
  place?: number;
  /** The item whose overlap put a later job before this one, `owner/repo#n`. */
  overlaps?: string;
  /** Its item repairs a red base, which puts it ahead of the other work. */
  repairs_red_base?: boolean;
}

export interface ReadLease {
  job: string;
  lease: string;
  repo: string;
  number: number;
  user: string;
  worker: string;
  role: string;
  since: string;
  expires_at: string;
}

export interface ReadRedBase {
  repo: string;
  branch: string;
  /** The head of the base when it was seen red. */
  commit: string;
  since: string;
  /** The link of the first failed check, if it has one. */
  url?: string;
}

export interface ReadState {
  version: number;
  position: number;
  read_at: string;
  workers: ReadWorker[];
  items: ReadItem[];
  waiting_jobs: ReadWaitingJob[];
  leases: ReadLease[];
  /** A dispatcher of an older release sends neither. */
  blocked_issues?: ReadBlockedIssue[];
  unread_repos?: string[];
  /** The repositories whose last read failed; absent when there is none. */
  unreadable_repos?: ReadUnreadableRepo[];
  /** Absent when the dispatcher names none. */
  dispatcher_version?: string;
  /** The pauses that hold. A dispatcher of an older release sends none, and none of the two after
   * it. */
  pauses?: ReadPause[];
  /** Tasks are no items, and their sessions are not in `waiting_jobs` and `leases`. */
  tasks?: ReadTask[];
  /** Of each repository the open release and the last ended one. */
  releases?: ReadRelease[];
  /** The rhythms of the reader's repositories; absent without one. */
  rhythms?: ReadRhythm[];
  /** Absent without a limit for the cost of a day. */
  cost_limit?: ReadCostLimit;
  /** Absent while the instance is not idle. */
  idle?: ReadIdle;
  /** The bases that are red; a dispatcher of an older release sends none. */
  red_bases?: ReadRedBase[];
  /** The open secret scanning alerts per repository; absent without one. */
  secret_alerts?: ReadSecretAlerts[];
  /** How old the last good backup is. A dispatcher of an older release sends none. */
  backup?: ReadBackup;
}

/** How many secret scanning alerts of a repository are open. */
export interface ReadSecretAlerts {
  repo: string;
  open: number;
}

/** The last good backup of the store. */
export interface ReadBackup {
  /** When it ended; absent when none is recorded. */
  at?: string;
  /** Older than `backup.warn_after`; false without that key and without a backup. */
  too_old: boolean;
}

/** The cost of the current day against its limit. */
export interface ReadIdle {
  since: string;
  /** The items that hold up released issues, those that hold up the most first. */
  holders: ReadIdleHolder[];
}

export interface ReadIdleHolder {
  repo: string;
  number: number;
  /** Absent when the dispatcher does not know it. */
  title?: string;
  reason: 'handed_over' | 'not_released' | 'merged_open';
  /** How many released issues it holds up, over any number of steps. */
  holds: number;
}

export interface ReadCostLimit {
  /** `YYYY-MM-DD` in `time_zone`. */
  day: string;
  time_zone: string;
  limit_usd: number;
  /** The sum of the known costs, so a lower bound. */
  spent_usd: number;
  state: 'below' | 'near' | 'reached';
  sessions_without_cost: number;
  /** Those of the reader's repositories. */
  without_cost: string[];
}

/** No new work starts in its scope. */
export interface ReadRhythm {
  repo: string;
  kind: string;
  /** One of the two is set; a project review has weeks. */
  every_days?: number;
  every_weeks?: number;
  at: string;
  time_zone: string;
  /** In the past while a due start is held back. */
  next_due: string;
  /** Why none starts, as a code and in words. */
  code?: string;
  reason?: string;
  /** Why the last due start was left out. */
  skipped?: string;
}

export interface ReadPause {
  /** Absent for a pause of the instance. */
  repo?: string;
  /** Absent for a pause of everything. */
  kind?: 'new_items';
  reason?: string;
  by: string;
  since: string;
}

export interface ReadTask {
  repo: string;
  number: number;
  /** The name of its flow. */
  kind: string;
  user: string;
  step: string;
  /** Why the task failed. */
  reason?: string;
  sessions_used: number;
  budget?: number;
  flow: { name: string; version: number };
  /** Its session that waits or runs. */
  waiting?: ReadWaitingJob;
  lease?: ReadLease;
  requested_at?: string;
  /** Only for a task that has ended. */
  ended_at?: string;
  /** Issues and pull requests of its repository that the log names as written by it. */
  wrote?: ReadWritten[];
  /**
   * Of a failed task only; with any of these it asks nothing of a person anymore: the newer task for
   * the same work, the person who dismissed it, and of a sync task what became of its release pull
   * request.
   */
  overtaken_by?: number;
  dismissed_by?: string;
  settled?: 'pull_merged' | 'pull_closed' | 'pull_clean';
}

export interface ReadWritten {
  type: 'issue' | 'pull';
  number: number;
}

export interface ReadRelease {
  repo: string;
  number: number;
  user: string;
  step: string;
  open: boolean;
  /** The commit the release took; `items` are the issues it holds. */
  commit?: string;
  items: number[];
  /** The milestone that started it, and its issues that are not in the candidate. */
  milestone?: { number: number; title: string };
  left?: string[];
  candidate?: { commit: string; version?: string; url?: string };
  run_url?: string;
  /** What an open release waits for, and whether only a person brings it on. */
  waiting?: string;
  needs_person?: boolean;
  /** Why an ended release ended. */
  reason?: string;
  /** When it ended. A dispatcher of an older release sends neither this nor `commands`. */
  ended_at?: string;
  /** The version the release run published, where known; the candidate's can be another one. */
  released_version?: string;
  /** The commands of `partition release` that apply to an open release now. */
  commands?: ('approve' | 'continue' | 'stop')[];
}

/** A repository the reader of GitHub cannot read. */
export interface ReadUnreadableRepo {
  repo: string;
  code: 'base_branch_missing' | 'not_reachable' | 'no_permission' | 'read_failed';
  reason: string;
  /** The missing base branch, only of `base_branch_missing`. */
  branch?: string;
  /** The first failure in a row. */
  since: string;
}

/** An issue only open blockers hold back; it is no item. */
export interface ReadBlockedIssue {
  repo: string;
  number: number;
  title: string;
  user: string;
  blockers: string[];
  read_at: string;
  /** As on an item. */
  priority?: 'high' | 'low';
  raised_by?: string;
}

/** The open proposals and the issues with the accept label that are not accepted. */
export interface ReadIntake {
  version: number;
  read_at: string;
  issues: ReadIntakeIssue[];
  /** Not read completely yet: their issues with the accept label may be missing. */
  unread_repos: string[];
}

/** A proposal not read since the start has no title and created_at. */
export interface ReadIntakeIssue {
  repo: string;
  number: number;
  user: string;
  title?: string;
  created_at?: string;
  read_at: string;
  code: 'proposal' | 'skip_label' | 'no_mark' | 'mark_outdated' | 'blocked' | 'requires' | 'kind_refused';
}

/** The open issues of a repository that partition does not have yet. */
export interface ReadOpenIssues {
  version: number;
  repo: string;
  /** When GitHub was read. */
  read_at: string;
  /** Whether the refinement is switched on for the repository. */
  refinement: boolean;
  issues: ReadListedIssue[];
}

export interface ReadListedIssue {
  number: number;
  title: string;
  labels: string[];
  created_at: string;
  /** It has the refine label. */
  refine: boolean;
}

/** The text of one open issue; body_sha256 is the hash of the ready mark. */
export interface ReadOpenIssue {
  version: number;
  repo: string;
  number: number;
  title: string;
  body: string;
  body_sha256: string;
  read_at: string;
  refinement: boolean;
}

/** The figures of a period; a figure without data is null. */
export interface ReadTotals {
  version: number;
  since: string;
  until: string;
  repo?: string;
  read_at: string;
  merged: number;
  merged_by_hand: number;
  handovers: number;
  median_lead_seconds: number | null;
  /** Absent from an older dispatcher. */
  median_waited_for_start_seconds?: number | null;
  median_start_to_merged_seconds?: number | null;
  /** The 85th percentiles of the three times; absent from an older dispatcher. */
  p85_lead_seconds?: number | null;
  p85_waited_for_start_seconds?: number | null;
  p85_start_to_merged_seconds?: number | null;
  cost: { usd: number | null; sessions: number; sessions_with_cost: number };
}

/** A bug issue that counts, with the issue it names as its cause. */
export interface ReadReportBug {
  repo: string;
  issue: number;
  /** Absent for a bug issue without a cause. */
  item?: number;
  /** Set for a fault only. */
  merge_to_report_seconds?: number;
}

/** An item of the period of a report. */
export interface ReadReportItem {
  repo: string;
  number: number;
  outcome: 'merged' | 'merged by hand' | 'handed over' | 'open' | 'closed' | 'reverted';
  lead_seconds: number | null;
  /** The sessions started in the period by role. */
  sessions: Record<string, number>;
  cost_usd: number | null;
  sessions_without_cost: number;
  review_rounds: number;
  /** When the item was merged, by partition or by hand, for a merge the period counts. */
  merged_at: string | null;
  /** The handovers in the period. */
  handed_over_at: string[];
  /** A merge of the item was taken back in the period. */
  reverted: boolean;
  conflicts: number;
  lease_losses: number;
}

/** The rates of a report; a rate without data is null. */
export interface ReadReportRates {
  first_round_reviews: number;
  first_round_approvals: number;
  first_round_approval_share: number | null;
  review_rounds_per_item: number | null;
  new_findings_per_merged_item: { kind: string; findings_per_merged_item: number }[] | null;
  handover_rate: number | null;
  handover_codes: { code: string; count: number }[];
  faults_per_merged_item: number | null;
  cost_usd_per_merged_item: number | null;
  cost_per_merged_item_coverage: { known_sessions: number; sessions: number };
  /** Null without a merged item. A dispatcher of an older version does not send it. */
  conflicts_per_merged_item?: number | null;
}

/** The time merged items waited for one reason (docs/report.md). */
export interface ReadReportWait {
  part: 'waited_for_first_session' | 'waited_for_worker';
  /** A code of why a job waits, or unknown. */
  reason: string;
  mean_seconds: number;
  median_seconds: number;
  share: number;
}

/** The releases that ended in the period of a report. */
export interface ReadReleaseFigures {
  released: number;
  failed: number;
  stopped: number;
  /** Those with nothing to ship; the success rate leaves them out. */
  empty: number;
  /** Null without a released, failed or stopped one. */
  success_rate: number | null;
  /** From the request to the release, of the released ones. */
  median_lead_seconds: number | null;
}

/** A release that ended in the period of a report. */
export interface ReadReportRelease {
  repo: string;
  number: number;
  /** How it ended. */
  step: string;
  /** The one the release run published, where known. */
  version?: string;
  requested_at: string;
  ended_at: string;
  duration_seconds: number;
  /** The release on GitHub, where there is one. */
  url?: string;
}

/** A figure with its target; the value is null without data. */
export interface ReadReportTarget {
  figure: 'lead_p85' | 'handover_rate' | 'conflicts_per_merged_item' | 'release_success_rate';
  target: number;
  value: number | null;
  result: 'met' | 'missed' | 'no_data' | 'too_few_items';
  /** The releases behind the success rate. */
  releases?: number;
}

/** The answer of GET /v1/report. */
export interface ReadReport {
  version: number;
  since: string;
  until: string;
  repo?: string;
  read_at: string;
  merged: number;
  merged_by_hand: number;
  reverted: number;
  handovers: number;
  conflicts: number;
  repair_sessions: number;
  repairs_gave_back: number;
  stopped_sessions: number;
  lease_losses: number;
  faults_after_merge: number;
  items_with_fault: number;
  median_merge_to_report_seconds: number | null;
  faults: ReadReportBug[];
  unknown_causes: ReadReportBug[];
  without_cause: ReadReportBug[];
  bases: {
    repo: string;
    red_times: number;
    red_seconds: number;
    red_at_end: boolean;
  }[];
  flaky_checks: {
    repo: string;
    check: string;
    commits: string[];
    fix_sessions: number;
  }[];
  rates: ReadReportRates;
  /** Null when nothing was recorded of why the items waited; absent from an older dispatcher. */
  median_waited_for_first_session_seconds?: number | null;
  /** The two waits of the merged items by reason, per wait the longest first; absent as above. */
  wait_reasons?: ReadReportWait[];
  items: ReadReportItem[];
  /** Both absent from an older dispatcher. The releases are the newest first. */
  release_figures?: ReadReleaseFigures;
  releases?: ReadReportRelease[];
  /** The figures that have a target; absent without one and from an older dispatcher. */
  targets?: ReadReportTarget[];
}

/** The figures of a day or a repository; a figure without data is null. */
export interface ReadTrendFigures {
  merged: number;
  merged_by_hand: number;
  handovers: number;
  median_lead_seconds: number | null;
  median_waited_for_start_seconds?: number | null;
  median_start_to_merged_seconds?: number | null;
  /** The 85th percentiles of the three times; absent from an older dispatcher. */
  p85_lead_seconds?: number | null;
  p85_waited_for_start_seconds?: number | null;
  p85_start_to_merged_seconds?: number | null;
  cost: ReadTotals['cost'];
  working_seconds: number | null;
  waiting_seconds: number | null;
}

/** The answer of GET /v1/trends. */
export interface ReadTrends {
  version: number;
  since: string;
  until: string;
  time_zone: string;
  repo?: string;
  read_at: string;
  days: (ReadTrendFigures & { day: string })[];
  repos: (ReadTrendFigures & { repo: string })[];
  workers: {
    user: string;
    name: string;
    slots_last_registered: number;
    days: { day: string; busy_seconds: number | null }[];
  }[];
}

export interface ReadEvent {
  version: number;
  position: number;
  time: string;
  type: string;
  item: { repo: string; number: number } | null;
  /** The release of an event of one; its `item` is null. */
  release?: { repo: string; number: number };
  worker?: { user: string; name: string };
  data: ReadEventData;
}

/** A plain value of the data of an event. */
export type ReadValue = string | number | boolean | null | (string | number | boolean | null)[];

/** What the data of an event can hold; which fields it has depends on its type. */
export type ReadEventData = {
  number?: ReadValue;
  role?: ReadValue;
  required_tags?: ReadValue;
  waiting?: ReadValue;
  pull?: ReadValue;
  head?: ReadValue;
  head_ref?: ReadValue;
  base_ref?: ReadValue;
  conclusion?: ReadValue;
  job?: ReadValue;
  lease?: ReadValue;
  worker?: ReadValue;
  expires_at?: ReadValue;
  outcome?: ReadValue;
  summary?: ReadValue;
  from?: ReadValue;
  to?: ReadValue;
  commit?: ReadValue;
  reason?: ReadValue;
  code?: ReadValue;
  conflict?: ReadValue;
  conflicts?: ReadValue;
  repairs?: ReadValue;
  budget?: ReadValue;
  behind?: ReadValue;
  allowed_paths?: ReadValue;
  allowed_by?: ReadValue;
  cause?: ReadValue;
  name?: ReadValue;
  repo?: ReadValue;
  user?: ReadValue;
  by?: ReadValue;
  old?: ReadValue;
  new?: ReadValue;
  until?: ReadValue;
  limit?: number;
  removed?: boolean;
  kind?: ReadValue;
  step?: ReadValue | { name?: ReadValue; n?: ReadValue; total?: ReadValue };
  at?: ReadValue;
  v?: ReadValue;
  seq?: ReadValue;
  ts?: ReadValue;
  run?: ReadValue;
  tone?: ReadValue;
  needsYou?: ReadValue;
  done?: ReadValue;
  total?: ReadValue;
  result?: {
    number?: ReadValue;
    head_commit?: ReadValue;
    branch?: ReadValue;
    commit?: ReadValue;
    verdict?: ReadValue;
  } | null;
  usage?: {
    duration_ms?: ReadValue;
    turns?: ReadValue;
    cost_usd?: ReadValue;
    models?: {
      model?: ReadValue;
      input_tokens?: ReadValue;
      output_tokens?: ReadValue;
      cache_read_tokens?: ReadValue;
      cache_write_tokens?: ReadValue;
      cost_usd?: ReadValue;
    }[];
  };
  agent?: { harness?: ReadValue; model?: ReadValue };
  partition?: { job?: ReadValue; lease?: ReadValue; item?: ReadValue };
};

/** A part of the events of one item, the oldest first. */
export interface ReadItemEvents {
  version: number;
  repo: string;
  number: number;
  events: ReadEvent[];
  /** Where the next part, and then the stream, goes on. */
  position: number;
  more: boolean;
}

export interface ReadFinding {
  text: string;
  path?: string;
  line?: number;
  /** What it is about, absent when the review named no kind. */
  kind?: string;
}

/** What a review shows for one acceptance criterion. */
export interface ReadEvidence {
  criterion: string;
  met: boolean;
  test?: string;
  path?: string;
  symbol?: string;
  note?: string;
  pictures?: string[];
}

/** The reviews of one item. */
export interface ReadFindings {
  version: number;
  repo: string;
  number: number;
  reviews: {
    job: string;
    time: string;
    verdict: string;
    commit: string;
    findings: ReadFinding[];
    /** Absent when the review gave none that can be read. */
    evidence?: ReadEvidence[];
  }[];
}

/** One setting of GET /v1/settings. `revision` names its state; 0 is never set. */
export interface ReadSetting {
  name:
    | 'daily_cost_limit'
    | 'schedule'
    | 'repository'
    | 'accept_label'
    | 'skip_labels'
    | 'worker_defaults'
    | 'worker';
  repo?: string;
  user?: string;
  worker?: string;
  revision: number;
  value: unknown;
  by?: string;
  at?: string;
}

/** One text of a prompt in force. */
export interface ReadPromptText {
  source: 'default' | 'file' | 'stored';
  /** The entries of the configuration that name a file with it. */
  where?: string[];
  text: string;
}

/** A change of a stored prompt; `text` is null for its removal. */
export interface ReadPromptVersion {
  version: number;
  text: string | null;
  by: string;
  at: string;
}

/** The prompt of a role in GET /v1/prompts. */
export interface ReadPrompt {
  role: string;
  placeholders: string[];
  source: 'default' | 'file' | 'stored';
  texts: ReadPromptText[];
  /** What a removal of the stored text brings back. */
  otherwise?: ReadPromptText[];
  revision: number;
  by?: string;
  at?: string;
  /** Only when one role is asked for. */
  versions?: ReadPromptVersion[];
}

/** The answer of GET /v1/prompts. */
export interface ReadPrompts {
  version: number;
  may_change: boolean;
  required_role: string;
  prompts: ReadPrompt[];
}

/** The answer of GET /v1/github/repositories: what the GitHub App of the instance can reach. */
export interface ReadReachable {
  version: number;
  repositories: {
    repo: string;
    default_branch: string;
    archived: boolean;
    /** partition has it already, switched on or off. */
    stored: boolean;
  }[];
  /** Installations whose repositories are not in the list. */
  unread: { account: string; url: string; error: string }[];
  /** Why a repository can be missing, and where that is changed. */
  missing: {
    note: string;
    install_url: string;
    selected: { account: string; url: string }[];
  };
  read_at: string;
}

/** The answer of GET /v1/github/repository-check: what a repository lacks to be delivered. */
export interface ReadRepositoryCheck {
  version: number;
  repo: string;
  /** The branch that was checked; empty when the default branch was not read. */
  base: string;
  /** The required lines first. */
  lines: {
    requirement: string;
    /** Delivery needs it; else the line is advice. */
    required: boolean;
    state: 'yes' | 'no' | 'unknown';
    /** Why the state is not `yes`, what to do and the link; absent on `yes`. */
    reason?: string;
    do?: string;
    doc?: string;
  }[];
  read_at: string;
}

/** The answer of GET /v1/flows: the registered flows and the routes that lead to them. */
export interface ReadFlows {
  version: number;
  flows: { name: string; latest: number; versions: ReadFlowVersion[] }[];
  /** Those the reader may see, in the order they are tried. */
  routes: ReadRoute[];
}

export interface ReadFlowVersion {
  version: number;
  steps: {
    name: string;
    kind: 'start' | 'session' | 'wait' | 'merge' | 'person' | 'end';
    role?: string;
    other_roles?: string[];
    /** A policy may switch the step off. */
    optional?: boolean;
  }[];
  /** `from` is `*` for every step but the one it leads to and those that end an item. */
  transitions: {
    from: string;
    to: string;
    cause: string;
    disturbance?: boolean;
  }[];
}

export interface ReadRoute {
  /** Both absent for the default route. */
  repo?: string;
  label?: string;
  policy: string;
  flow: string;
  version: number;
  steps_off: string[];
  gates: string[];
}

/** The permission of an issue to change protected paths, `GET /v1/allowed-paths`. */
export interface AllowedPaths {
  version: number;
  repo: string;
  number: number;
  /** Whether the person may give the permission or take it back now. */
  may_change: boolean;
  /** The SHA-256 of the accepted text, empty without one. */
  body_sha256: string;
  allowed: boolean;
  by?: string;
  since?: string;
  /** What a person merges also with the permission. */
  never: string[];
  /** The paths the merge changed by the permission of `merged_by`. */
  merged: string[];
  merged_by?: string;
}
