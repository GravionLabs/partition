// What the timeline says about events that it needs no other event for.

import type { ReadEventData } from '../data/read';

/**
 * Bookkeeping of the dispatcher, which says nothing about what happened and is
 * not shown. `tracker.write` is one too, unless it hands the item over.
 */
export const bookkeeping: ReadonlySet<string> = new Set([
  'timer.set',
  'timer.fired',
  'tracker.write_done',
  'item.claimed',
  'item.claim_refused',
  'item.claim_released',
  'item.pull_read_requested',
  'item.pull_read',
  'item.base_moved',
  'item.fault_recorded',
  'partition.quota',
  'github.calls',
  // Of the collecting issue of a refine run, which is no item.
  'refine.commented',
  'refine.answered',
  'refine.answer_given',
  'refine.answer_noted',
]);

/** What an event of the issues of a breakdown says. */
export function breakdownWords(type: string, data: ReadEventData): string {
  if (type === 'breakdown.issues_due') {
    return 'The proposed issues are to be written as sub-issues of the Feature.';
  }
  if (type === 'breakdown.issues_skipped') {
    const reason = typeof data.reason === 'string' && data.reason;
    return `Nothing more is written to GitHub${reason ? `: ${reason}` : '.'}`;
  }
  const issues = Array.isArray(data.issues) ? data.issues : [];
  return issues.length
    ? `Proposed sub-issues written: ${issues.map((n) => `#${n}`).join(', ')}.`
    : 'No issue was proposed.';
}
