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
