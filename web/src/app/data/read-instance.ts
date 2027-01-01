/** What the state says about the instance as a whole. */

/** The last good backup of the store. */
export interface ReadBackup {
  /** When it ended; absent when none is recorded. */
  at?: string;
  /** Older than `warn_after` of the setting `backup`; false without that key and without a backup. */
  too_old: boolean;
}

/** What the state says about versions and updates. */
export interface ReadVersions {
  /** Absent when the dispatcher names none. */
  dispatcher_version?: string;
  /** Absent until the dispatcher asked for it, and for one that is no release. */
  newest_release?: ReadNewestRelease;
  /** Absent before the first update of the instance. */
  update?: ReadUpdate;
  /** Absent when the dispatcher names no version, and from one of an older release. */
  workers_update?: ReadWorkersUpdate;
  /** Absent from a dispatcher that knows no update of itself in the web app. */
  partition_update?: ReadPartitionUpdate;
}

/** The update of partition itself, the dispatcher first. */
export interface ReadPartitionUpdate {
  /** One to the newest release can be started. */
  offered: boolean;
  /** Why the web app starts none, and what a person runs on `server` then; for who sees all. */
  refused?: string;
  command?: string;
  /** Why the dispatcher does not update itself although `update.auto` asks for it; for who sees all. */
  auto_refused?: string;
  /** Absent before the first one that was started. */
  last?: ReadPartitionUpdateRun;
}

export interface ReadPartitionUpdateRun {
  version: string;
  /** The version the dispatcher had. */
  from: string;
  by: string;
  since: string;
  state: 'goes_on' | 'done' | 'failed';
  /** Absent while it goes on. */
  ended?: string;
  /** Why it failed, for who sees all. */
  reason?: string;
}

/** The answer of POST /v1/check-update. */
export interface CheckUpdateResponse {
  version: number;
  newest_release: ReadNewestRelease;
}

export interface ReadNewestRelease {
  /** That of the last read that succeeded. */
  version?: string;
  /** Newer than the dispatcher. */
  newer: boolean;
  /** The last read failed. */
  unread: boolean;
  read_at: string;
}

/** The update of the instance a person asked for last. */
export interface ReadUpdate extends ReadStoppedUpdate {
  /** `held`: the dispatcher has another version, so it asks nobody. */
  state: 'goes_on' | 'stopped' | 'done' | 'held';
  /** No further worker is asked until a person starts the update again. */
  stopped: boolean;
  /** The reader's workers without the version. */
  lacking: ReadLacking[];
  /** The update before this one, when that one stopped. */
  before?: ReadStoppedUpdate;
}

export interface ReadStoppedUpdate {
  version: string;
  by: string;
  since: string;
  /** The worker that is asked now or that the update stopped at, for who may see it. */
  turn?: { user: string; name: string };
  /** Why it stopped, for who may see that worker. */
  reason?: string;
}

export interface ReadLacking {
  user: string;
  name: string;
  reason: string;
}

/** What an update of the workers to the version of the dispatcher would do. */
export interface ReadWorkersUpdate {
  /** One can be started: a worker that follows lacks the version and none goes on. */
  offered: boolean;
  /** Why none can be started, whoever asks. */
  refused?: string;
  /** The reader's workers without the version of the dispatcher. */
  lacking: ReadBehind[];
}

export interface ReadBehind extends ReadLacking {
  /** An update asks it for the version. */
  asked: boolean;
}
