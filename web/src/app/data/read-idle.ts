// What the state says of an idle instance.

export interface ReadIdle {
  since: string;
  /** The items that hold up released issues, those that hold up the most first. */
  holders: ReadIdleHolder[];
}

export interface ReadIdleHolder {
  repo: string;
  number: number;
  /** Absent when the dispatcher does not know it. */
  title?: string;
  reason: 'handed_over' | 'not_released' | 'merged_open';
  /** How many released issues it holds up, over any number of steps. */
  holds: number;
}
