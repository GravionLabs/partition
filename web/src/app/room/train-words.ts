import type { ReadItemTrain } from '../data/read';
import { number } from './format';

/** Which merge train an item is on, or that it is on none, in words. */
export function trainWords({ base, number: n, state, reason }: ReadItemTrain): string {
  const of = base ? ` of ${base}` : '';
  if (state === 'waiting') {
    return `Waits for the next merge train${of}.`;
  }
  const train = n ? `merge train ${number(n)}${of}` : '';
  if (state) {
    return `On ${train}, which is ${state}.`;
  }
  if (train) {
    return `On no merge train; it was on ${train}.`;
  }
  return reason
    ? 'On no merge train.'
    : 'On no merge train yet: it gets on once a merge of it would be made now.';
}
