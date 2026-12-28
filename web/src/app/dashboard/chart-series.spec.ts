import { trendFigures, trends } from '../../testing/dispatcher';
import { costSeries, timeSeries, useSeries } from './chart-series';

const day = (date: string, more = {}) => ({ day: date, ...trendFigures(more) });

describe('the series of the charts', () => {
  const days = [
    day('2026-12-21', {
      cost: { usd: 1.005001, sessions: 1, sessions_with_cost: 1 },
      working_seconds: 5400,
      waiting_seconds: 100,
    }),
    day('2026-12-22'),
  ];

  it('shows the cost in whole cents, a day without one as a gap', () => {
    expect(costSeries(days)).toEqual([{ label: 'Known cost', values: [1.01, null] }]);
  });

  it('shows the times in hours with one digit', () => {
    expect(timeSeries(days)).toEqual([
      { label: 'Working', values: [1.5, null] },
      { label: 'Waiting', values: [0, null] },
    ]);
  });

  it('has a series per worker, and none before the figures are read', () => {
    const read = trends({
      read_at: '2026-12-30T00:00:00Z',
      workers: [{ user: 'alice', name: 'mac', slots_last_registered: 2, days: [{ day: '2026-12-21', busy_seconds: 86400 }] }],
    });
    expect(useSeries(read)).toEqual([{ label: 'alice / mac', values: [50] }]);
    expect(useSeries(undefined)).toEqual([]);
  });
});
