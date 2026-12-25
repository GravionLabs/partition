import { bytes, decimal, dollars, fullDay, number, percent, sameZone, shortDay } from './format';
import { day, exact, span, timeOfDay, wallClock } from './time';

/** A browser with these languages, in this time zone. */
function browser(languages: string[], zone = 'UTC'): void {
  vi.spyOn(navigator, 'languages', 'get').mockReturnValue(languages);
  vi.spyOn(navigator, 'language', 'get').mockReturnValue(languages[0] ?? '');
  vi.stubEnv('TZ', zone);
}

describe.each([
  ['en-US', ['en-US']],
  ['de-DE', ['de-DE']],
  ['no language', []],
])('the formats in a browser with %s', (_, languages) => {
  const evening = Date.parse('2026-12-25T17:17:44Z');

  beforeEach(() => browser(languages));

  afterEach(() => {
    vi.restoreAllMocks();
    vi.unstubAllEnvs();
  });

  it('writes the heading of a day', () => {
    expect(day(evening)).toBe('Friday, 25.12.2026');
  });

  it('writes a date and time', () => {
    expect(exact(evening)).toBe('25.12.2026, 17:17:44');
  });

  it('writes a time of day', () => {
    expect(timeOfDay(evening)).toBe('17:17');
  });

  it('writes a day with its year', () => {
    expect(fullDay('2026-12-22')).toBe('22.12.2026');
  });

  it('writes a day of a chart', () => {
    expect(shortDay('2026-12-25')).toBe('25.12.');
  });

  it('writes an amount', () => {
    expect(dollars(3.56)).toBe('$3.56');
    expect(dollars(1234.5)).toBe('$1,234.50');
  });

  it('writes numbers, percentages and spans', () => {
    expect(number(12345.6)).toBe('12,345.6');
    expect(decimal(1234.567, 2)).toBe('1,234.57');
    expect(percent(0.254)).toBe('25%');
    expect(span(0, 1500 * 86_400_000)).toBe('1,500 d');
  });

  it.each([
    [0, '0 bytes'],
    [999, '999 bytes'],
    [1000, '1 kB'],
    [1_400_000_000, '1.4 GB'],
    [2_500_000_000_000_000, '2,500 TB'],
  ])('writes %i bytes as %s', (value, text) => {
    expect(bytes(value)).toBe(text);
  });

  it('writes day and month with two digits, and midnight as 00:00', () => {
    const midnight = Date.parse('2027-01-05T00:00:00Z');

    expect(day(midnight)).toBe('Tuesday, 05.01.2027');
    expect(exact(midnight)).toBe('05.01.2027, 00:00:00');
    expect(timeOfDay(midnight)).toBe('00:00');
    expect(shortDay('2027-01-05')).toBe('05.01.');
    expect(wallClock(midnight, 'UTC')).toEqual({ day: 'tue', time: '00:00' });
  });

  it('keeps times in the time zone of the browser, a day of a chart as it is written', () => {
    browser(languages, 'Europe/Berlin');

    expect(exact(evening)).toBe('25.12.2026, 18:17:44');
    expect(timeOfDay(evening)).toBe('18:17');
    expect(day(Date.parse('2026-12-25T23:30:00Z'))).toBe('Saturday, 26.12.2026');

    browser(languages, 'America/New_York');
    expect(shortDay('2026-12-25')).toBe('25.12.');
    expect(fullDay('2027-01-01')).toBe('01.01.2027');
  });
});

it('knows one time zone under two names', () => {
  expect(sameZone('Etc/UTC', 'UTC')).toBe(true);
  expect(sameZone('Europe/Berlin', 'UTC')).toBe(false);
  expect(sameZone('Mars/Base', 'UTC')).toBe(false);
});

it('has no time of a zone the browser does not know', () => {
  expect(wallClock(0, 'Mars/Base')).toBeUndefined();
});
