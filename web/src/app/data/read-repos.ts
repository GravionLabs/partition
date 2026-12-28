// What the state says of a repository beside its items.

export interface ReadRedBase {
  repo: string;
  branch: string;
  /** The head of the base when it was seen red. */
  commit: string;
  since: string;
  /** The link of the first failed check, if it has one. */
  url?: string;
}

/** An open release pull request that needs a person; the comment that says so cannot be written. */
export interface ReadUntoldRelease {
  repo: string;
  pull: number;
  /** What the comment would have said. */
  text: string;
  code: 'forbidden' | 'not_found';
  /** The sentence of the code. */
  reason: string;
  since: string;
}

export interface ReadRefusedBreakdown {
  repo: string;
  number: number;
  reason: string;
}

/** How many secret scanning alerts of a repository are open. */
export interface ReadSecretAlerts {
  repo: string;
  open: number;
}
