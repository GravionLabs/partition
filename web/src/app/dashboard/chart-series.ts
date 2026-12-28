import type { ReadTrends } from '../data/read';
import { shares } from './figures';

const hours = (seconds: number | null) =>
  seconds === null ? null : Math.round(seconds / 360) / 10;

const cents = (usd: number | null) => (usd === null ? null : Math.round(usd * 100) / 100);

/** The known cost per day; the dispatcher sums without rounding, a chart shows whole cents. */
export function costSeries(days: ReadTrends['days']) {
  return [{ label: 'Known cost', values: days.map((d) => cents(d.cost.usd)) }];
}

/** The working and the waiting time per day, in hours with one digit. */
export function timeSeries(days: ReadTrends['days']) {
  return [
    { label: 'Working', values: days.map((d) => hours(d.working_seconds)) },
    { label: 'Waiting', values: days.map((d) => hours(d.waiting_seconds)) },
  ];
}

/** The share of the slots in use per day, one series per worker. */
export function useSeries(trends: ReadTrends | undefined) {
  return (trends?.workers ?? []).map((worker) => ({
    label: `${worker.user} / ${worker.name}`,
    values: shares(worker, trends!.read_at),
  }));
}
