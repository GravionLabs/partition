import type { ReadTotals, ReadTrends } from '../data/read';

/** The lengths of a period in days; the first one is the default. */
export const periods = [7, 30, 90] as const;
export type Days = (typeof periods)[number];

/** Which way of a figure is good. */
export type Better = 'higher' | 'lower';

/** The direction of a change, which the card draws as an arrow. */
export type Way = 'up' | 'down';

/** A change below this share of the value before is little. */
const littleShare = 0.1;

/**
 * With fewer merged items in one of two periods no change is judged; as in the report, which
 * counts those merged by hand too.
 */
const fewMerged = 10;

/** The color of a change; the word and the arrow say the same without it. */
export type Tone = 'better' | 'worse';

type Merged = Pick<ReadTotals, 'merged' | 'merged_by_hand'>;

/**
 * The sentence of a change between periods of which one says too little to judge, in place of
 * Better, Worse or Changed, and without an arrow; none where both say enough.
 */
export function tooFew(
  merged: Merged,
  mergedBefore: Merged,
  now: string,
  then: string,
  past: string,
): string | undefined {
  const items = (m: Merged) => m.merged + m.merged_by_hand;
  return items(merged) >= fewMerged && items(mergedBefore) >= fewMerged
    ? undefined
    : `Too few items to compare: ${now} now, ${then} in ${past}.`;
}

/** A change from 0 is never little. */
export function little(value: number, then: number): boolean {
  // Exactly the share is not little; the margin is for what binary fractions lose.
  return then !== 0 && Math.abs(value - then) < Math.abs(then) * littleShare * (1 - 1e-9);
}

/** The sentence of a little change, which is neither better nor worse. */
export function littleChange(now: string, then: string, past: string): string {
  return `Little change: ${now} now, ${then} in ${past}.`;
}

/**
 * Which way a value that differs went, and whether that is good; only for periods that say enough
 * (`tooFew`). It has a color only where `colored` says that the figure may be judged by one.
 */
export function judge(value: number, then: number, better: Better, colored = false) {
  const way: Way = value > then ? 'up' : 'down';
  const word = (way === 'up') === (better === 'higher') ? 'Better' : 'Worse';
  const tone: Tone | undefined = colored ? (word === 'Better' ? 'better' : 'worse') : undefined;
  return { way, word, tone };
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
