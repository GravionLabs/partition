/** The merge trains of the read side (docs/read.md, "Merge trains"). */
export type TrainState = 'waiting' | 'building' | 'testing' | 'merging';

/** Where an item stands with the merge trains of its base. */
export interface ReadItemTrain {
  base?: string;
  /** The train it is on or left; absent for none. */
  number?: number;
  /** Absent when it is on none. */
  state?: TrainState;
  /** Why it waits, or why it is on none, as the train said it. */
  reason?: string;
  /** The run of CI of the train. */
  ci_url?: string;
}

/** A merge train that runs, or those of a base that wait for the next one. */
export interface ReadTrain {
  repo: string;
  base: string;
  number?: number;
  state: TrainState;
  pulls: number[];
  ci_url?: string;
}
