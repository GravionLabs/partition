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
  /** A removal a person asked for waits for the worker. */
  waiting?: boolean;
}
