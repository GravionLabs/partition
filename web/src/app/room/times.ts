import type { ReadTotals } from '../data/read';

/**
 * The three times of a delivery, as both pages name them
 * (docs/web-app-control-room.md, "The times of a delivery").
 */
export const timeNames = {
  lead: 'Lead time',
  wait: 'Wait time',
  delivery: 'Delivery time',
} as const;

/** Whether the dispatcher splits the lead time; one of an older release does not. */
export function splits(figures: Pick<ReadTotals, 'median_waited_for_start_seconds'>): boolean {
  return figures.median_waited_for_start_seconds !== undefined;
}

