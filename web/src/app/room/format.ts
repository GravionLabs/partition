/**
 * Numbers, amounts, days and time zones as the browser writes them: by its languages. The texts
 * around them are US English.
 */

/** The languages of the browser that Intl takes; none leaves its default. */
export function locales(): string[] {
  return navigator.languages.filter((tag) => {
    try {
      return !!Intl.getCanonicalLocales(tag).length;
    } catch {
      return false;
    }
  });
}

export const number = (value: number) => new Intl.NumberFormat(locales()).format(value);

/** An amount in US dollars, with the sign the locale uses for them. */
export const dollars = (usd: number) =>
  new Intl.NumberFormat(locales(), {
    style: 'currency',
    currency: 'USD',
  }).format(usd);

/** A size in bytes in the unit a person reads it in, as `partition worker kept list` writes it. */
export function bytes(value: number): string {
  const units = ['byte', 'kilobyte', 'megabyte', 'gigabyte', 'terabyte'];
  let unit = 0;
  while (value >= 1000 && unit < units.length - 1) {
    value /= 1000;
    unit++;
  }
  return new Intl.NumberFormat(locales(), {
    style: 'unit',
    unit: units[unit],
    unitDisplay: unit ? 'short' : 'long',
    maximumFractionDigits: unit ? 1 : 0,
  }).format(value);
}

/** "Dec 21" of a day written as `YYYY-MM-DD`, whatever the zone of the browser. */
export const shortDay = (day: string) =>
  new Intl.DateTimeFormat(locales(), {
    month: 'short',
    day: 'numeric',
    timeZone: 'UTC',
  }).format(Date.parse(day));

export const browserZone = () => Intl.DateTimeFormat().resolvedOptions().timeZone || 'UTC';

/** Whether two names mean one time zone, as `Etc/UTC` and `UTC` do. */
export function sameZone(a: string, b: string): boolean {
  const canonical = (timeZone: string) => {
    try {
      return new Intl.DateTimeFormat('en-US', { timeZone }).resolvedOptions().timeZone;
    } catch {
      // A zone the browser does not know.
      return timeZone;
    }
  };
  return canonical(a) === canonical(b);
}
