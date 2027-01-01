import { settingPeriod } from './setting-period';

const now = Date.parse('2026-12-22T10:00:00Z');

describe('the period a setting is compared over', () => {
  it('is 90 days that end now without a known change', () => {
    expect(settingPeriod(now)).toEqual({
      start: '2026-09-23T10:00:00.000Z',
      end: '2026-12-22T10:00:00.000Z',
    });
  });

  it('ends 45 days after the last change when that is earlier', () => {
    expect(settingPeriod(now, '2026-09-01T00:00:00Z').end).toBe('2026-10-16T00:00:00.000Z');
    expect(settingPeriod(now, '2026-12-01T00:00:00Z').end).toBe('2026-12-22T10:00:00.000Z');
  });
});
