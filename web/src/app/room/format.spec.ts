import {
  bytes,
  decimal,
  dollars,
  example,
  figureLocale,
  fullDay,
  number,
  pageRange,
  percent,
  sameZone,
  shortDay,
} from './format';
import { chooseRegion, type Region } from './region';
import { day, exact, span, timeOfDay, wallClock } from './time';

/** A browser with these languages, in this time zone. */
function browser(languages: string[], zone = 'UTC'): void {
  vi.spyOn(navigator, 'languages', 'get').mockReturnValue(languages);
  vi.spyOn(navigator, 'language', 'get').mockReturnValue(languages[0] ?? '');
  vi.stubEnv('TZ', zone);
}

/** `Intl` picks the kind of space and apostrophe. */
const plain = (text: string) => text.replace(/[\u00a0\u202f]/g, ' ').replace('’', "'");

const evening = Date.parse('2026-12-25T17:17:00Z');
const midnight = Date.parse('2027-01-05T00:00:00Z');

afterEach(() => {
  chooseRegion('auto');
  vi.restoreAllMocks();
  vi.unstubAllEnvs();
});

describe.each<[Region, string, string, string, string, string]>([
  ['de-DE', '25.12.2026', '17:17', '12.345,6', '3,56 $', '25.12.'],
  ['de-CH', '25.12.2026', '17:17', "12'345.6", '$ 3.56', '25.12.'],
  ['fr-FR', '25/12/2026', '17:17', '12 345,6', '3,56 $US', '25/12'],
  ['en-GB', '25/12/2026', '17:17', '12,345.6', 'US$3.56', '25/12'],
  ['en-US', '12/25/2026', '05:17 PM', '12,345.6', '$3.56', '12/25'],
])('the region %s', (region, date, time, figure, amount, short) => {
  // The language of the browser does not count with a chosen region.
  beforeEach(() => {
    browser(['ja-JP']);
    chooseRegion(region);
  });

  it('writes dates and times, with English words', () => {
    expect(fullDay('2026-12-25')).toBe(date);
    expect(shortDay('2026-12-25')).toBe(short);
    expect(plain(timeOfDay(evening))).toBe(time);
    expect(plain(exact(evening))).toBe(`${date}, ${time.replace(/:\d\d/, '$&:00')}`);
    expect(day(evening)).toBe(`Friday, ${date}`);
    expect(span(0, 300_000)).toBe('5 min');
  });

  it('writes numbers and amounts', () => {
    expect(plain(number(12345.6))).toBe(figure);
    expect(plain(dollars(3.56))).toBe(amount);
  });

  it('shows them as an example', () => {
    expect(plain(example(region))).toBe(`${date} · ${figure} · ${amount}`);
  });
});

it('writes midnight as the region does', () => {
  browser([]);
  chooseRegion('de-DE');
  expect(exact(midnight)).toBe('05.01.2027, 00:00:00');
  expect(day(midnight)).toBe('Tuesday, 05.01.2027');
  chooseRegion('en-US');
  expect(plain(timeOfDay(midnight))).toBe('12:00 AM');
});

it('writes ranges, percentages, decimals and sizes with the figures of the region', () => {
  chooseRegion('de-DE');
  expect(pageRange(0, 50, 1234)).toBe('1 - 50 of 1.234');
  expect(plain(percent(0.254))).toBe('25 %');
  expect(decimal(1234.567, 2)).toBe('1.234,57');
  expect(span(0, 1500 * 86_400_000)).toBe('1.500 d');
  expect(bytes(1_400_000_000)).toBe('1,4 GB');
  // The unit is a word: English, whatever the region calls it.
  chooseRegion('fr-FR');
  expect(bytes(1_400_000_000)).toBe('1,4 GB');
  expect(bytes(5)).toBe('5 bytes');
});

it('keeps times in the time zone of the browser, a day of a chart as it is written', () => {
  chooseRegion('de-DE');
  browser([], 'Europe/Berlin');
  expect(exact(evening)).toBe('25.12.2026, 18:17:00');
  expect(day(Date.parse('2026-12-25T23:30:00Z'))).toBe('Saturday, 26.12.2026');

  browser([], 'America/New_York');
  expect(shortDay('2026-12-25')).toBe('25.12.');
  expect(fullDay('2027-01-01')).toBe('01.01.2027');
});

it('writes the weekday and time of a schedule the same in every region', () => {
  chooseRegion('en-US');
  expect(wallClock(midnight, 'UTC')).toEqual({ day: 'tue', time: '00:00' });
});

describe('Automatic', () => {
  it.each<[string[], string, string]>([
    [['de-DE', 'en-US'], 'de-DE', '25.12.2026'],
    // A language without a region counts as `Intl` resolves it.
    [['de'], 'de', '25.12.2026'],
    [['fr'], 'fr', '25/12/2026'],
    [['en'], 'en', '12/25/2026'],
    // The first that `Intl` knows; a text that is no tag is skipped.
    [['tlh', 'en_US', 'en-GB'], 'en-GB', '25/12/2026'],
    [['tlh'], 'en-US', '12/25/2026'],
    [[], 'en-US', '12/25/2026'],
  ])('takes the format of %j from %s', (languages, locale, date) => {
    browser(languages);

    expect(figureLocale()).toBe(locale);
    expect(fullDay('2026-12-25')).toBe(date);
  });

  it('keeps Latin digits, the Gregorian calendar and English words', () => {
    browser(['th-TH']);
    expect(fullDay('2026-12-25')).toBe('25/12/2026');
    browser(['ar-EG']);
    expect(number(5)).toBe('5');
    browser(['bg-BG']);
    // Without the word for "year".
    expect(fullDay('2026-12-25')).toBe('25.12.2026');
    browser(['ko-KR']);
    expect(plain(timeOfDay(evening))).toBe('05:17 PM');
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
