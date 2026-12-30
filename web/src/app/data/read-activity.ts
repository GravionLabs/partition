// The answer of GET /v1/activity: the merges of a period and its times of trouble.

export interface ReadActivity {
  version: number;
  since: string;
  until: string;
  repo?: string;
  read_at: string;
  /** The merges of the period, by partition or by hand, the oldest first. */
  merges: { time: string; repo: string; number: number; title: string }[];
  spans: ReadSpan[];
}

/** A time of trouble. */
export interface ReadSpan {
  kind: 'base_red' | 'handover' | 'release_waiting' | 'idle';
  /** Absent for `idle`, which is of the instance. */
  repo?: string;
  /** Of a handover the item, of a waiting release the release; absent otherwise. */
  number?: number;
  /** Of a handover only. */
  title?: string;
  from: string;
  /** Null while it lasts. */
  to: string | null;
}
