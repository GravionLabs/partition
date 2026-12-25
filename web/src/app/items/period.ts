import type { ParamMap, Params } from '@angular/router';
import type { ReadReportItem } from '../data/read';

/**
 * The items behind a count of the dashboard: `/items` with a period in its address. Without imports
 * of a page, so that the dashboard and the list count by one rule.
 */

/** What a count of a period counts; `''` is every item of the period. */
export const outcomes = [
  'merged',
  'merged_by_hand',
  'handed_over',
  'reverted',
  'conflicts',
  'lease_losses',
] as const;
export type Outcome = (typeof outcomes)[number] | '';

/** A period as a request names it, without `until`. */
export interface Range {
  since: string;
  until: string;
}

export interface Period extends Range {
  outcome: Outcome;
  /** A day of the browser within the period, `YYYY-MM-DD`; `''` for the whole period. */
  day: string;
}

/** The period of the address; null without one, and then `/items` lists all items. */
export function readPeriod(query: ParamMap): Period | null {
  const since = query.get('since') ?? '';
  const until = query.get('until') ?? '';
  if (!(Date.parse(until) > Date.parse(since))) {
    return null;
  }
  const outcome = query.get('outcome') as Outcome;
  const day = query.get('day') ?? '';
  return {
    since,
    until,
    outcome: (outcomes as readonly string[]).includes(outcome) ? outcome : '',
    day: /^\d{4}-\d{2}-\d{2}$/.test(day) ? day : '',
  };
}

/** A day of the browser, from one midnight to the next. */
export function dayRange(day: string): Range {
  const [year, month, date] = day.split('-').map(Number);
  return {
    since: new Date(year, month - 1, date).toISOString(),
    until: new Date(year, month - 1, date + 1).toISOString(),
  };
}

/**
 * The items of a report that a count counted. `day` leaves those merged or handed over on that day,
 * as the trends count them.
 */
export function counted(items: ReadReportItem[], outcome: Outcome, day = ''): ReadReportItem[] {
  const range = day ? dayRange(day) : null;
  const on = (at: string | null) =>
    at !== null &&
    (!range ||
      (Date.parse(at) >= Date.parse(range.since) && Date.parse(at) < Date.parse(range.until)));
  const merged = (i: ReadReportItem, how: ReadReportItem['outcome']) =>
    i.outcome === how && on(i.merged_at);
  const fits: Record<Outcome, (i: ReadReportItem) => boolean> = {
    '': (i) => !range || on(i.merged_at) || i.handed_over_at.some(on),
    merged: (i) => merged(i, 'merged'),
    merged_by_hand: (i) => merged(i, 'merged by hand'),
    handed_over: (i) => i.handed_over_at.some(on),
    reverted: (i) => i.reverted,
    conflicts: (i) => i.conflicts > 0,
    lease_losses: (i) => i.lease_losses > 0,
  };
  return items.filter(fits[outcome]);
}

/** The address of the items of a period; it replaces that of the page. */
export function periodParams(
  { since, until }: Range,
  { repo = '', outcome = '' as Outcome, day = '' } = {},
): Params {
  return {
    since,
    until,
    ...(outcome && { outcome }),
    ...(day && { day }),
    ...(repo && { repo }),
  };
}
