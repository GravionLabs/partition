/** The messages of the read side (docs/protocol.md, "Read side"). */
export interface ReadWorker {
  user: string;
  name: string;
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

/** The priority of an issue (docs/running.md). */
export type Priority = 'high' | 'normal' | 'low';

export interface ReadItem {
  repo: string;
  number: number;
  title?: string;
  user: string;
  step: string;
  handover_reason?: string;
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
}

/** The answer of GET /v1/me: who the person is to the dispatcher. */
export interface ReadMe {
  user: string;
  /** `admin` and `operator`, whatever the provider calls them. */
  roles: string[];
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
  /** Absent without a limit for the cost of a day. */
  cost_limit?: { limit_usd: number; time_zone: string };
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
  cost: { usd: number | null; sessions: number; sessions_with_cost: number };
}

/** The figures of a day or a repository; a figure without data is null. */
export interface ReadTrendFigures {
  merged: number;
  merged_by_hand: number;
  handovers: number;
  median_lead_seconds: number | null;
  median_waited_for_start_seconds?: number | null;
  median_start_to_merged_seconds?: number | null;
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
  worker?: { user: string; name: string };
  data: Record<string, unknown>;
}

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
