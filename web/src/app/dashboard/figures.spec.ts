import { againstToday, localDay } from './figures';

const text = (value: number) => `${Math.round(value / 60)} min`;
const today = '2026-12-22';

/** Today's median against that of 7 days, both with enough merged items. */
const compared = (
  now: number | null,
  then: number | null,
  merged: { today?: number; period?: number; byHand?: number } = {},
  currentDay = today,
) =>
  againstToday(
    [
      { day: '2026-12-21', value: 60, merged: 50, merged_by_hand: 0 },
      { day: today, value: now, merged: merged.today ?? 10, merged_by_hand: merged.byHand ?? 0 },
    ],
    currentDay,
    { value: then, merged: merged.period ?? 70, merged_by_hand: 0 },
    text,
    '7 days',
  );

describe('a time of today against the period', () => {
  it.each([
    [1260, 4200, 'Better', 'down', 'better', 'Better: down 70% against 7 days.'],
    [5400, 3600, 'Worse', 'up', 'worse', 'Worse: up 50% against 7 days.'],
    [0, 3600, 'Better', 'down', 'better', 'Better: down 100% against 7 days.'],
    // Exactly a tenth is not little.
    [660, 600, 'Worse', 'up', 'worse', 'Worse: up 10% against 7 days.'],
  ])('judges %i s after %i s as %s', (now, then, _word, way, tone, change) => {
    expect(compared(now, then)).toEqual({ value: text(now), way, tone, change });
  });

  it('says of a difference under a tenth that it is little, without arrow and color', () => {
    expect(compared(3400, 3600)).toEqual({ value: '57 min', change: 'Little change against 7 days.' });
  });

  it('says of two values that read the same that they do', () => {
    expect(compared(3601, 3600)).toEqual({
      value: '60 min',
      change: 'Neither better nor worse: the same as over 7 days.',
    });
  });

  it.each([
    { today: 9 },
    { period: 9 },
  ])('judges nothing with too few items: %o', (merged) => {
    expect(compared(1260, 4200, merged)).toEqual({
      value: '21 min',
      change: 'Too few items to compare.',
    });
  });

  it('counts the items merged by hand', () => {
    expect(compared(1260, 4200, { today: 8, byHand: 2 }).way).toBe('down');
  });

  it('has no data without a value for today', () => {
    expect(compared(null, 4200)).toEqual({
      value: 'No data',
      change: 'No change to show: no data for today.',
    });
  });

  it('has nothing to compare without a value for the period', () => {
    expect(compared(1260, null)).toEqual({
      value: '21 min',
      change: 'No change to show: no data for the 7 days.',
    });
  });

  it('gives no percentage against a median of 0', () => {
    expect(compared(1260, 0)).toEqual({
      value: '21 min',
      way: 'up',
      tone: 'worse',
      change: 'Worse: up against 7 days.',
    });
    expect(compared(0, 0).change).toBe(
      'Neither better nor worse: the same as over 7 days.',
    );
  });

  it('does not show the value of a day that has passed as today', () => {
    expect(compared(1260, 4200, {}, '2026-12-23').value).toBe('No data');
  });

  it('names the day of the browser as the trends do', () => {
    expect(localDay(new Date(2026, 0, 5, 23, 59).getTime())).toBe('2026-01-05');
  });
});
