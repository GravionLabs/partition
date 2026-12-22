/** The messages of the read side (docs/protocol.md, "Read side"). */
export interface ReadWorker {
  user: string;
  name: string;
  tags: string[];
  slots: number;
  used: number;
  free: number;
  last_seen?: string;
  accounts_at_limit: { harness: string; account: string; resets_at?: string }[];
}

export interface ReadItem {
  repo: string;
  number: number;
  title?: string;
  user: string;
  step: string;
  handover_reason?: string;
  sessions_used: number;
  pull?: number;
  flow: { name: string; version: number };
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
}

/** An issue only open blockers hold back; it is no item. */
export interface ReadBlockedIssue {
  repo: string;
  number: number;
  title: string;
  user: string;
  blockers: string[];
  read_at: string;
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
  cost: { usd: number | null; sessions: number; sessions_with_cost: number };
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
