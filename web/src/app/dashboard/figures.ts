import type { ReadTotals, ReadTrends } from '../data/read';

/** The lengths of a period in days; the first one is the default. */
export const periods = [7, 30, 90] as const;
export type Days = (typeof periods)[number];

/** Which way of a figure is good. */
export type Better = 'higher' | 'lower';

/** The direction of a change, which the card draws as an arrow. */
export type Way = 'up' | 'down';

/** Which way a value that differs went, and whether that is good. */
export function judge(value: number, then: number, better: Better) {
  const way: Way = value > then ? 'up' : 'down';
  return { way, word: (way === 'up') === (better === 'higher') ? 'Better' : 'Worse' };
}

/**
 * What the small chart of a figure shows, for a screen reader: the first and the last day with a
 * value, the lowest and the highest one, and how many days have none.
 */
export function courseText(
  what: string,
  days: string[],
  values: (number | null)[],
  text: (value: number) => string,
): string {
  const known = values.flatMap((value, at) => (value === null ? [] : [{ value, day: days[at] }]));
  if (!known.length) {
    return `${what}: no value on any day.`;
  }
  const first = known[0];
  const last = known[known.length - 1];
  const all = known.map((k) => k.value);
  const without = values.length - known.length;
  return (
    `${what}, ${days.length} days: ${text(first.value)} on ${first.day}, ` +
    `${text(last.value)} on ${last.day}, lowest ${text(Math.min(...all))}, ` +
    `highest ${text(Math.max(...all))}.` +
    (without ? ` Days without a value: ${without}.` : '')
  );
}

/** The last `days` days of the browser, today included, and as many before them. */
export function ranges(now: number, days: Days) {
  const at = new Date(now);
  const midnight = (add: number) =>
    new Date(at.getFullYear(), at.getMonth(), at.getDate() + add).toISOString();
  return {
    current: { since: midnight(1 - days), until: midnight(1) },
    before: { since: midnight(1 - 2 * days), until: midnight(1 - days) },
  };
}

/** Nothing at all is known of the period. */
export function noData(totals: ReadTotals): boolean {
  return !totals.merged && !totals.merged_by_hand && !totals.handovers && !totals.cost.sessions;
}

/** Why the trends of a period show nothing to compare, if so. */
export function quiet(trends: ReadTrends): 'empty' | 'idle' | null {
  const busy = trends.workers.some((w) => w.days.some((d) => d.busy_seconds));
  if (busy || trends.days.some((d) => d.cost.sessions || d.working_seconds)) {
    return null;
  }
  const happened = trends.days.some(
    (d) => d.merged || d.merged_by_hand || d.handovers || d.waiting_seconds !== null,
  );
  return happened ? 'idle' : 'empty';
}

/**
 * The share of the slots of a worker in use per day, in percent; null without a
 * session. A day lasts from one midnight of the browser to the next, today
 * until the figures were read.
 */
export function shares(worker: ReadTrends['workers'][number], readAt: string): (number | null)[] {
  return worker.days.map(({ day, busy_seconds }) => {
    const [year, month, date] = day.split('-').map(Number);
    const from = new Date(year, month - 1, date).getTime();
    const to = Math.min(new Date(year, month - 1, date + 1).getTime(), Date.parse(readAt));
    const room = ((to - from) / 1000) * worker.slots_last_registered;
    return busy_seconds === null || room <= 0 ? null : Math.round((busy_seconds / room) * 100);
  });
}
