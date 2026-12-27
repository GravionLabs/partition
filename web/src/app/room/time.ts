import { dateParts, figureLocale, number, numericDate } from './format';

const units: [number, string][] = [
  [86_400, 'd'],
  [3_600, 'h'],
  [60, 'min'],
  [1, 's'],
];

/** How long `from` lies before or after `now`, in the largest unit: "5 min". */
export function span(from: number, now: number): string {
  const seconds = Math.round(Math.abs(now - from) / 1000);
  const [size, unit] = units.find(([size]) => seconds >= size) ?? units[units.length - 1];
  return `${number(Math.floor(seconds / size))} ${unit}`;
}

const words: Record<string, string> = { d: 'day', h: 'hour', min: 'minute', s: 'second' };

/** The same as `span` in whole words, for a sentence: "2 days", "1 hour". */
export function spanWords(from: number, now: number): string {
  const [figure, unit] = span(from, now).split(' ');
  return `${figure} ${words[unit]}${figure === '1' ? '' : 's'}`;
}

/** "5 min ago", "in 2 h"; a time the clocks put just ahead is "now". */
export function relative(from: number, now: number): string {
  const ahead = from - now;
  if (ahead > -5_000 && ahead < 10_000) {
    return 'now';
  }
  return ahead > 0 ? `in ${span(from, now)}` : `${span(from, now)} ago`;
}

/** `h23`: midnight is 00, not 24. */
const clock = { hour: '2-digit', minute: '2-digit', hourCycle: 'h23' } as const;

/**
 * The time of day as the region has it: of 24 hours, "17:17", or of 12 with the English AM and PM,
 * "05:17 PM".
 */
function timeWords(time: number, seconds = false): string {
  const region = new Intl.DateTimeFormat(figureLocale(), {
    hour: '2-digit',
    minute: '2-digit',
  });
  const twelve = ['h11', 'h12'].includes(region.resolvedOptions().hourCycle ?? '');
  const part = dateParts(time, {
    ...clock,
    hourCycle: twelve ? 'h12' : 'h23',
    second: '2-digit',
  });
  const parts = region.formatToParts(time);
  const between = parts[parts.findIndex((p) => p.type === 'hour') + 1]?.value;
  // A word between them, such as "h", is not English.
  const colon = between && !/\p{L}/u.test(between) ? between : ':';
  const figures = [part('hour'), part('minute'), ...(seconds ? [part('second')] : [])].join(colon);
  return twelve ? `${figures} ${part('dayPeriod')}` : figures;
}

/** The date alone in the time zone of the browser: "25.12.2026". */
export const date = (time: number) => numericDate(time);

/** Date and time in the time zone of the browser: "25.12.2026, 17:17:44". */
export const exact = (time: number) => `${date(time)}, ${timeWords(time, true)}`;

/** The time of day alone: "17:17". */
export const timeOfDay = (time: number) => timeWords(time);

/** The day alone, with its English weekday: "Friday, 25.12.2026". */
export const day = (time: number) =>
  `${dateParts(time, { weekday: 'long' })('weekday')}, ${date(time)}`;

/** The weekday ("mon") and time of day ("17:17") of an instant in a zone, as a schedule writes them. */
export function wallClock(at: number, timeZone: string): { day: string; time: string } | undefined {
  try {
    const part = dateParts(at, { timeZone, weekday: 'short', ...clock });
    return {
      day: part('weekday').toLowerCase(),
      time: `${part('hour')}:${part('minute')}`,
    };
  } catch {
    // A zone the browser does not know.
    return undefined;
  }
}
