/**
 * The kinds of "Needs you" in words: how many there are of each and since when the oldest waits.
 * The heading of "Needs you" and the status of the dashboard say the same.
 */

import { number } from './format';
import { spanWords } from './time';
import type { Row } from './view';

/** The kinds of "Needs you" that disturb. Every other kind, also a new one, asks for attention. */
export const disturbing = new Set(['Red base', 'Unreadable repository', 'Silent worker', 'Cost limit']);

/** How many of a kind there are, in words: for one, and for more. */
const counts: Record<string, [string, string]> = {
  Handover: ['1 handover', 'handovers'],
  Release: ['1 release waits for a person', 'releases wait for a person'],
  'Release pull request': [
    '1 release pull request waits for a person',
    'release pull requests wait for a person',
  ],
  'Red base': ['1 red base', 'red bases'],
  'Unreadable repository': ['1 unreadable repository', 'unreadable repositories'],
  'Failed task': ['1 failed task', 'failed tasks'],
  'Silent worker': ['1 silent worker', 'silent workers'],
  'Cost limit': ['The cost limit of the day is reached', 'cost limits are reached'],
  'Refused setting': ['1 worker refused settings', 'workers refused settings'],
};

export interface Reason {
  /** Tracks the line. */
  id: string;
  text: string;
  /** Where it leads: a page of the app, a place on GitHub, or the card of a target. */
  route?: string[];
  href?: string;
  target?: string;
  /** Leads to the control room, which keeps the repository filter. */
  room?: boolean;
}

/** Since when, after "how many": ", the oldest for 2 days". */
export const waits = (since: string | undefined, time: number, several: boolean) =>
  since ? `${several ? ', the oldest' : ','} for ${spanWords(Date.parse(since), time)}` : '';

/** One line per kind with a row, the disturbances first. */
export function kindReasons(rows: Row[], time: number): Reason[] {
  const kinds = new Map<string, Row[]>();
  for (const row of rows) {
    const tag = row.tag!;
    kinds.set(tag, [...(kinds.get(tag) ?? []), row]);
  }
  const order = [...kinds].sort(
    ([a], [b]) => Number(disturbing.has(b)) - Number(disturbing.has(a)),
  );
  return order.map(([tag, found]) => {
    // The oldest comes first in "Needs you"; what has no time follows.
    const [first] = found;
    const several = found.length > 1;
    const [one, many] = counts[tag] ?? [`1 of the kind “${tag}”`, `of the kind “${tag}”`];
    const count = several ? `${number(found.length)} ${many}` : one;
    return {
      id: tag,
      text: `${count}${waits(first.since, time, several)}`,
      ...(several ? { room: true } : { route: first.route, href: first.href }),
    };
  });
}
