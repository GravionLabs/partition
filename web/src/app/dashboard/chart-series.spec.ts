import { trendFigures, trends } from '../../testing/dispatcher';
import { costSeries, deliverySeries, timeSeries, useSeries } from './chart-series';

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

  it('counts merges and handovers per day, with a link only where there is one', () => {
    const range = { since: '2026-12-21T00:00:00Z', until: '2026-12-23T00:00:00Z' };
    const read = trends({ days: [day('2026-12-21', { merged: 2 }), day('2026-12-22')] });
    const [merged, handedOver] = deliverySeries({ trends: read, range }, null, 'acme/shop');
    expect(merged.values).toEqual([2, 0]);
    expect(merged.links.map((link) => link?.text ?? null)).toEqual(['Show the items', null]);
    expect(merged.links[0]!.params['repo']).toBe('acme/shop');
    expect(handedOver.links).toEqual([null, null]);
  });

  it('has no days before the figures are read', () => {
    expect(deliverySeries(null, null, '').map((s) => s.values)).toEqual([[], []]);
  });
});
