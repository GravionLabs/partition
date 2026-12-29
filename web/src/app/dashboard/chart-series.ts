import type { ReadReportItem, ReadTrends } from '../data/read';
import { counted, type Outcome, periodParams } from '../items/period';
import { number, shortDay } from '../room/format';
import { shares } from './figures';
import { itemsLink } from './items-link';
import type { Figures } from './top-cards';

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

/**
 * The merges and handovers per day, each day with a link to the items it counts; `items` are those
 * of the report, null without one.
 */
export function deliverySeries(
  figures: Pick<Figures, 'trends' | 'range'> | null,
  items: ReadReportItem[] | null,
  repo: string,
) {
  const days = figures?.trends.days ?? [];
  // A count of a day is listed from the whole period, as it was counted there: a merge taken back
  // later in the period counts on no day.
  const series = (label: string, outcome: Outcome, values: number[]) => ({
    label,
    values,
    links: days.map((d, at) =>
      values[at]
        ? itemsLink(
            periodParams(figures!.range, { repo, outcome, day: d.day }),
            items && counted(items, outcome, d.day).length,
            // The figure is all the cell shows, so the name has it too, as in the table per repository.
            `${shortDay(d.day)}: ${number(values[at])} ${label.toLowerCase()},`,
          )
        : null,
    ),
  });
  return [
    series(
      'Merged',
      'merged',
      days.map((d) => d.merged),
    ),
    series(
      'Handed over',
      'handed_over',
      days.map((d) => d.handovers),
    ),
  ];
}
