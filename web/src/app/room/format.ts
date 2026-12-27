/**
 * Numbers, amounts, days and time zones. The words are US English; the figures are written as the
 * chosen region writes them (region.ts). Only this file and time.ts format (formats.spec.ts).
 */
import { browserLanguages, type Region, region } from './region';

/** The language of every word a format writes: weekdays, months, AM and PM, units. */
const words = 'en-US';

/** The first language of the browser that `Intl` knows, that of the United States without one. */
function browserLocale(): string {
  for (const language of browserLanguages()) {
    try {
      if (Intl.DateTimeFormat.supportedLocalesOf(language).length) {
        return language;
      }
    } catch {
      // Not a language tag.
    }
  }
  return words;
}

/**
 * The locale the figures are taken from, also of what a component of the library writes itself. A
 * region with other digits or another calendar gets Latin digits and the Gregorian calendar.
 */
export function figureLocale(choice: Region = region()): string {
  const locale = choice === 'auto' ? browserLocale() : choice;
  const { numberingSystem, calendar } = new Intl.DateTimeFormat(locale).resolvedOptions();
  return numberingSystem === 'latn' && calendar === 'gregory'
    ? locale
    : new Intl.Locale(locale, { numberingSystem: 'latn', calendar: 'gregory' }).toString();
}

const written = (locale: string, value: number, options?: Intl.NumberFormatOptions) =>
  new Intl.NumberFormat(locale, options).format(value);

export const number = (value: number) => written(figureLocale(), value);

/**
 * The rows of a page of a table: "1 - 50 of 1,234". Helix writes the figures of its own report
 * with String().
 */
export const pageRange = (first: number, size: number, total: number) =>
  `${number(total ? first + 1 : 0)} - ${number(Math.min(total, first + size))} of ${number(total)}`;

const usDollars = { style: 'currency', currency: 'USD' } as const;

/** An amount in US dollars: "$3.56", in Germany "3,56 $". */
export const dollars = (usd: number) => written(figureLocale(), usd, usDollars);

/** A share of one as a percentage with at most `digits` digits after the point: "25%". */
export const percent = (share: number, digits = 0) =>
  written(figureLocale(), share, { style: 'percent', maximumFractionDigits: digits });

/** A number with at most `digits` digits after the point. */
export const decimal = (value: number, digits: number) =>
  written(figureLocale(), value, { maximumFractionDigits: digits });

/** A size in bytes in the unit a person reads it in, as `partition worker kept list` writes it. */
export function bytes(value: number): string {
  const units = ['byte', 'kilobyte', 'megabyte', 'gigabyte', 'terabyte'];
  let unit = 0;
  while (value >= 1000 && unit < units.length - 1) {
    value /= 1000;
    unit++;
  }
  const digits = { maximumFractionDigits: unit ? 1 : 0 };
  // The unit is a word, so it is the English one: a region only writes the figure.
  const english = new Intl.NumberFormat(words, {
    style: 'unit',
    unit: units[unit],
    unitDisplay: unit ? 'short' : 'long',
    ...digits,
  }).formatToParts(value);
  const figures = english.map((p) => p.type === 'integer' || p.type === 'fraction');
  const suffix = english
    .slice(figures.lastIndexOf(true) + 1)
    .map((p) => p.value)
    .join('');
  return written(figureLocale(), value, digits) + suffix;
}

/** The named parts of an instant in US English, in the zone of the options or of the browser. */
export function dateParts(
  time: number,
  options: Intl.DateTimeFormatOptions,
): (type: Intl.DateTimeFormatPartTypes) => string {
  const parts = new Intl.DateTimeFormat(words, options).formatToParts(time);
  return (type) => parts.find((p) => p.type === type)?.value ?? '';
}

/**
 * The figures of the date of an instant in the order of the region: "25.12.2026", "12/25/2026".
 * A word that a region puts beside them, such as for "year", is left out.
 */
export function numericDate(
  time: number,
  options: Intl.DateTimeFormatOptions = { year: 'numeric' },
  locale = figureLocale(),
): string {
  return new Intl.DateTimeFormat(locale, { month: '2-digit', day: '2-digit', ...options })
    .formatToParts(time)
    .filter((p) => p.type !== 'literal' || !/\p{L}/u.test(p.value))
    .map((p) => p.value)
    .join('')
    .trim();
}

const inUtc = { year: 'numeric', timeZone: 'UTC' } as const;

/** "21.12.2026" of a day written as `YYYY-MM-DD`, whatever the zone of the browser. */
export const fullDay = (day: string) => numericDate(Date.parse(day), inUtc);

/** "21.12." of such a day, without the year. */
export const shortDay = (day: string) => numericDate(Date.parse(day), { timeZone: 'UTC' });

/** A date, a number and an amount as a region writes them. */
export function example(choice: Region): string {
  const locale = figureLocale(choice);
  return [
    numericDate(Date.UTC(2026, 11, 25), inUtc, locale),
    written(locale, 12345.6),
    written(locale, 3.56, usDollars),
  ].join(' · ');
}

export const browserZone = () => Intl.DateTimeFormat().resolvedOptions().timeZone || 'UTC';

/** The time zones the browser knows. */
export const zoneNames = (): string[] => Intl.supportedValuesOf('timeZone');

/** Whether two names mean one time zone, as `Etc/UTC` and `UTC` do. */
export function sameZone(a: string, b: string): boolean {
  const canonical = (timeZone: string) => {
    try {
      return new Intl.DateTimeFormat(words, { timeZone }).resolvedOptions().timeZone;
    } catch {
      // A zone the browser does not know.
      return timeZone;
    }
  };
  return canonical(a) === canonical(b);
}
