/**
 * Numbers, amounts, days and time zones. Every browser gets them as US English writes them, days as
 * `dd.mm.yyyy` and times with 24 hours, whatever its language. Only this file and time.ts format
 * (formats.spec.ts).
 */

/** The language of every format, also of what a component of the library writes itself. */
export const locale = 'en-US';

export const number = (value: number) => new Intl.NumberFormat(locale).format(value);

/**
 * The rows of a page of a table: "1 - 50 of 1,234". Helix writes the figures of its own report
 * with String().
 */
export const pageRange = (first: number, size: number, total: number) =>
  `${number(total ? first + 1 : 0)} - ${number(Math.min(total, first + size))} of ${number(total)}`;

/** An amount in US dollars: "$3.56". */
export const dollars = (usd: number) =>
  new Intl.NumberFormat(locale, { style: 'currency', currency: 'USD' }).format(usd);

/** A share of one as a whole percentage: "25%". */
export const percent = (share: number) =>
  new Intl.NumberFormat(locale, {
    style: 'percent',
    maximumFractionDigits: 0,
  }).format(share);

/** A number with at most `digits` digits after the point. */
export const decimal = (value: number, digits: number) =>
  new Intl.NumberFormat(locale, { maximumFractionDigits: digits }).format(value);

/** A size in bytes in the unit a person reads it in, as `partition worker kept list` writes it. */
export function bytes(value: number): string {
  const units = ['byte', 'kilobyte', 'megabyte', 'gigabyte', 'terabyte'];
  let unit = 0;
  while (value >= 1000 && unit < units.length - 1) {
    value /= 1000;
    unit++;
  }
  return new Intl.NumberFormat(locale, {
    style: 'unit',
    unit: units[unit],
    unitDisplay: unit ? 'short' : 'long',
    maximumFractionDigits: unit ? 1 : 0,
  }).format(value);
}

/** The named parts of an instant in US English, in the zone of the options or of the browser. */
export function dateParts(
  time: number,
  options: Intl.DateTimeFormatOptions,
): (type: Intl.DateTimeFormatPartTypes) => string {
  const parts = new Intl.DateTimeFormat(locale, options).formatToParts(time);
  return (type) => parts.find((p) => p.type === type)?.value ?? '';
}

/** "21.12.2026" of a day written as `YYYY-MM-DD`, whatever the zone of the browser. */
export function fullDay(day: string): string {
  const part = dateParts(Date.parse(day), {
    year: 'numeric',
    month: '2-digit',
    day: '2-digit',
    timeZone: 'UTC',
  });
  return `${part('day')}.${part('month')}.${part('year')}`;
}

/** "21.12." of such a day, without the year. */
export const shortDay = (day: string) => fullDay(day).slice(0, -4);

export const browserZone = () => Intl.DateTimeFormat().resolvedOptions().timeZone || 'UTC';

/** Whether two names mean one time zone, as `Etc/UTC` and `UTC` do. */
export function sameZone(a: string, b: string): boolean {
  const canonical = (timeZone: string) => {
    try {
      return new Intl.DateTimeFormat(locale, { timeZone }).resolvedOptions().timeZone;
    } catch {
      // A zone the browser does not know.
      return timeZone;
    }
  };
  return canonical(a) === canonical(b);
}
