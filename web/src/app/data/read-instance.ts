/** What the state says about the instance as a whole. */

/** The last good backup of the store. */
export interface ReadBackup {
  /** When it ended; absent when none is recorded. */
  at?: string;
  /** Older than `warn_after` of the setting `backup`; false without that key and without a backup. */
  too_old: boolean;
}

/** The update of the instance a person asked for last. */
export interface ReadUpdate {
  version: string;
  by: string;
  since: string;
  /** No further worker is asked until a person starts the update again. */
  stopped: boolean;
  /** The reader's workers without the version. */
  lacking: ReadLacking[];
}

export interface ReadLacking {
  user: string;
  name: string;
  reason: string;
}
