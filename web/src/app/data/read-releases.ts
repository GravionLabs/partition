// What the state says of a release.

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
  /** The pull request of an open release, while it is not merged. */
  pull?: number;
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
  /** The deployment of a released release by a worker; a failed one asks a person. */
  deployment?: {
    state: 'waiting' | 'running' | 'succeeded' | 'failed' | 'superseded';
    version?: string;
    worker?: string;
    reason?: string;
  };
}
