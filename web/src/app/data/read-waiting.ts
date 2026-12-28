/** A job no worker has taken (docs/read.md, "Why a job waits"). */
export interface ReadWaitingJob {
  job: string;
  repo: string;
  number: number;
  user: string;
  role: string;
  since: string;
  needs?: string[];
  reason?: string;
  /** With the reason `open_items_limit`: `places` for the limit, `all` for twice the limit. */
  open_items_bound?: string;
  /** Its turn among the jobs of its user a free slot is all it waits for, from 1. */
  place?: number;
  /** The item whose overlap put a later job before this one, `owner/repo#n`. */
  overlaps?: string;
  /** Its item repairs a red base, which puts it ahead of the other work. */
  repairs_red_base?: boolean;
}
