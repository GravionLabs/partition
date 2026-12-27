/** The answer of GET /v1/limits (docs/read.md, "Limits"). */
export interface ReadLimits {
  version: number;
  may_change: boolean;
  policies: ReadLimitSubject[];
  tasks: ReadLimitSubject[];
  backup: ReadLimitSubject;
  /** Absent before a dispatcher said whether it has a `backup.command`. */
  backup_command?: boolean;
}

/** One setting of the limits, as POST /v1/settings takes its name, revision and value. */
export interface ReadLimitSubject {
  name: `flow:${string}` | `task:${string}` | 'backup';
  title: string;
  flow?: string;
  revision: number;
  value: Record<string, unknown> | null;
  keys: ReadLimitKey[];
}

export interface ReadLimitKey {
  /** As `partition settings` names it, such as `roles.review.tier`. */
  key: string;
  kind: 'number' | 'amount' | 'tier' | 'choice' | 'list' | 'time' | 'zone' | 'text';
  /** What holds while the key is not set; empty for nothing. */
  default: string;
  max?: number;
  choice?: string;
  /** The flow of the policy does not know the key. */
  unused?: boolean;
  /** Who set the key; absent for a default. */
  by?: string;
  at?: string;
}
