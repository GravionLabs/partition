import { locales, number } from './format';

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

/** "5 min ago", "in 2 h"; a time the clocks put just ahead is "now". */
export function relative(from: number, now: number): string {
  const ahead = from - now;
  if (ahead > -5_000 && ahead < 10_000) {
    return 'now';
  }
  return ahead > 0 ? `in ${span(from, now)}` : `${span(from, now)} ago`;
}

/** Date and time by the locale of the browser, with its 12 or 24 hours. */
export const exact = (time: number) =>
  new Intl.DateTimeFormat(locales(), { dateStyle: 'medium', timeStyle: 'medium' }).format(time);

/** The time of day alone, as `exact` writes it. */
export const timeOfDay = (time: number) =>
  new Intl.DateTimeFormat(locales(), { timeStyle: 'short' }).format(time);

/** The day alone, in the time zone of the browser. */
export const day = (time: number) =>
  new Intl.DateTimeFormat(locales(), { dateStyle: 'full' }).format(time);
