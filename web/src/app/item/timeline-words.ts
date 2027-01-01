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

const solveOutcomes: Record<string, string> = {
  goes_on: 'the cause is gone, and the item goes on',
  needs_person: 'only a person can solve it',
  failed: 'the session ended without an answer',
  not_started: 'a limit of the item allows no session',
  stopped: 'it was stopped',
};

/** What the events of an attempt to solve a handover say. */
export function solveWords(type: string, data: ReadEventData): string {
  if (type === 'item.solve_requested') {
    const note = typeof data.note === 'string' && data.note;
    const who = typeof data.by === 'string' && data.by ? data.by : 'A person';
    return `${who} asked partition to try to solve it${note ? ` with the note: ${note}` : '.'}`;
  }
  const outcome = typeof data.outcome === 'string' ? data.outcome : '';
  const words = Object.hasOwn(solveOutcomes, outcome)
    ? solveOutcomes[outcome]
    : outcome;
  const step =
    typeof data.step === 'string' && data.step ? `: ${data.step}` : '';
  const by =
    typeof data.by === 'string' && data.by ? ` asked by ${data.by}` : '';
  return `The attempt to solve it${by} ended: ${words}${step}.`;
}

/**
 * The events that can belong to one transition, the most telling first: that one
 * names the entry. An event of another type is an entry of its own.
 */
export const transition = [
  'tracker.write',
  'tracker.write_failed',
  'item.reverted',
  'item.taken_over',
  'item.resumed',
  'item.solve_requested',
  'item.solve_ended',
  'pull_request.merged',
  'item.merge_done',
  'item.merge_refused',
  'item.merge_failed',
  'item.merge_held',
  'item.merge_waits',
  'item.withdrawn',
  'item.closed',
  'pull_request.closed',
  'item.restart_waiting',
  'item.conflict_session',
  'item.repair_session',
  'item.report_published',
  'item.merge_requested',
  'job.dropped',
  'item.accepted',
  'item.step_changed',
];

/** These begin a transition of their own, also right after another one. */
export const begins = new Set([
  'item.accepted',
  'item.resumed',
  'item.solve_requested',
  'item.taken_over',
]);
