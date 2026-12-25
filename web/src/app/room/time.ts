import { dateParts, number } from './format';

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

const twoDigits = {
  day: '2-digit',
  month: '2-digit',
  year: 'numeric',
} as const;
/** `h23`: midnight is 00, not 24. */
const clock = { hour: '2-digit', minute: '2-digit', hourCycle: 'h23' } as const;

/** The date alone in the time zone of the browser: "25.12.2026". */
export function date(time: number): string {
  const part = dateParts(time, twoDigits);
  return `${part('day')}.${part('month')}.${part('year')}`;
}

/** Date and time in the time zone of the browser: "25.12.2026, 17:17:44". */
export function exact(time: number): string {
  const part = dateParts(time, { ...twoDigits, ...clock, second: '2-digit' });
  return `${part('day')}.${part('month')}.${part('year')}, ${part('hour')}:${part('minute')}:${part('second')}`;
}

/** The time of day alone: "17:17". */
export function timeOfDay(time: number): string {
  const part = dateParts(time, clock);
  return `${part('hour')}:${part('minute')}`;
}

/** The day alone, with its weekday: "Friday, 25.12.2026". */
export function day(time: number): string {
  const part = dateParts(time, { ...twoDigits, weekday: 'long' });
  return `${part('weekday')}, ${part('day')}.${part('month')}.${part('year')}`;
}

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
