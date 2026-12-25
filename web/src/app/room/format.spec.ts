import { bytes, dollars, locales, number, sameZone, shortDay } from './format';
import { exact, span } from './time';

/** A browser with these languages, in UTC. */
function browser(...languages: string[]): void {
  vi.spyOn(navigator, 'languages', 'get').mockReturnValue(languages);
  vi.stubEnv('TZ', 'UTC');
}

/** Intl separates with spaces that do not break. */
const plain = (text: string) => text.replace(/\s/g, ' ');

describe('the formats of the browser', () => {
  afterEach(() => {
    vi.restoreAllMocks();
    vi.unstubAllEnvs();
  });

  it.each([
    [0, '0 bytes'],
    [999, '999 bytes'],
    [1000, '1 kB'],
    [1_400_000_000, '1.4 GB'],
    [2_500_000_000_000_000, '2,500 TB'],
  ])('writes %i bytes as %s', (value, text) => {
    browser('en-US');

    expect(plain(bytes(value))).toBe(text);
  });

  const evening = Date.parse('2026-12-24T21:14:44Z');

  it.each([
    ['en-US', 'Dec 24, 2026, 9:14:44 PM', 'Dec 24', '12,345.6', '$1,234.50', '1,500 d'],
    ['de-DE', '24.12.2026, 21:14:44', '24. Dez.', '12.345,6', '1.234,50 $', '1.500 d'],
  ])('writes dates, numbers and dollars as %s does', (tag, date, day, count, usd, days) => {
    browser(tag);

    expect(plain(exact(evening))).toBe(date);
    expect(plain(shortDay('2026-12-24'))).toBe(day);
    expect(number(12345.6)).toBe(count);
    expect(plain(dollars(1234.5))).toBe(usd);
    expect(span(0, 1500 * 86_400_000)).toBe(days);
  });

  it('writes US dollars with the sign the locale uses for them', () => {
    browser('en-CA');

    expect(plain(dollars(2))).toBe('US$2.00');
  });

  it('passes over a language Intl does not take, and keeps to its default without one', () => {
    browser('en-US@posix', 'de-DE');
    expect(locales()).toEqual(['de-DE']);
    expect(number(1.5)).toBe('1,5');

    browser('');
    expect(locales()).toEqual([]);
    expect(number(1.5)).toBe(new Intl.NumberFormat().format(1.5));
  });

  it('knows one time zone under two names', () => {
    expect(sameZone('Etc/UTC', 'UTC')).toBe(true);
    expect(sameZone('Europe/Berlin', 'UTC')).toBe(false);
    expect(sameZone('Mars/Base', 'UTC')).toBe(false);
  });
});
