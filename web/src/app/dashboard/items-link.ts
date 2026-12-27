import type { Params } from '@angular/router';
import { number } from '../room/format';
import type { ItemsLink } from './trend-chart';

/**
 * A link whose text names the items, as a handover counts more than once per item; `figure` is what
 * its name says before that.
 */
export function itemsLink(
  params: Params,
  items: number | null,
  figure: string,
): ItemsLink & { text: string } {
  // No number without the report, or where it was read at another moment and has none.
  const text = !items
    ? 'Show the items'
    : `Show ${number(items)} ${items === 1 ? 'item' : 'items'}`;
  return { params, text, name: `${figure} ${text.toLowerCase()}` };
}
