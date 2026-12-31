import { number } from "../room/format";

/** The session counts of a cost, which the totals name. */
export interface CostCount {
  /** The sessions that ended in the period. */
  sessions: number;
  /** The sessions whose cost is known. */
  sessions_with_cost: number;
}

/**
 * The note under the cards: the cost is a lower bound only where some session
 * has no known cost, and the share of slots in use is an estimate.
 */
export function costNote(cost: CostCount, repoOnly: boolean): string {
  const known = cost.sessions_with_cost;
  const sessions = cost.sessions;
  const only = repoOnly ? ", and counts the sessions of this repository only" : "";
  let sentence = "";
  if (known < sessions) {
    sentence = `The cost is a lower bound: it is known for ${number(known)} of ${number(sessions)} sessions. `;
  } else if (sessions) {
    sentence = `The cost is known for all ${number(sessions)} sessions. `;
  }
  return (
    `${sentence}The share of slots in use is an estimate: ` +
    `it is worked out with the slots of the last registration of each ` +
    `worker${only}. Today counts up to when the figures were read.`
  );
}
