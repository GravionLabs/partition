/** What a person reads in the columns of the list of items, and what the search finds in it. */
import { dollars, number } from '../room/format';
import { date, span, timeOfDay } from '../room/time';
import type { SortField } from './choice';
import type { ItemEntry } from './list';

/** A time of the item; without one it is still to come, if the figures are read at all. */
export function at(item: ItemEntry, time: number | null): string {
  if (time === null) {
    return item.figures ? 'Not yet' : 'unknown';
  }
  return `${date(time)}, ${timeOfDay(time)}`;
}

export const length = (seconds: number | null) =>
  seconds === null ? 'unknown' : span(0, seconds * 1000);

/** The words of one column of an item, as the grid shows them. */
export function textOf(item: ItemEntry, field: SortField): string {
  switch (field) {
    case 'number':
      return `#${item.number}`;
    case 'title':
      return item.title || 'No title';
    case 'repo':
      return item.repo;
    case 'user':
      return item.user;
    case 'step':
      return `${item.step} ${item.note}`;
    case 'level':
      if (item.priority === 'normal') {
        return 'Normal';
      }
      return `${item.priority === 'high' ? 'High' : 'Low'} priority${
        item.raisedBy ? ` raised by ${item.raisedBy}` : ''
      }`;
    case 'sessions':
      return number(item.sessions);
    case 'pull':
      return item.pull ? `#${item.pull}` : 'None';
    case 'started':
    case 'finished':
      return at(item, item[field]);
    case 'wait':
    case 'worked':
    case 'later':
      return length(item[field]);
    case 'rounds':
      return item.rounds === null ? 'unknown' : number(item.rounds);
    case 'cost': {
      const cost = item.cost === null ? 'unknown' : dollars(item.cost);
      return item.unpriced ? `${cost} ${number(item.unpriced)} without a cost` : cost;
    }
  }
}

/** Whether every word of the search stands in some of the columns. */
export function found(item: ItemEntry, search: string, columns: readonly SortField[]): boolean {
  const words = search.toLowerCase().split(/\s+/).filter(Boolean);
  if (!words.length) {
    return true;
  }
  const texts = columns.map((field) => textOf(item, field).toLowerCase());
  return words.every((word) => texts.some((text) => text.includes(word)));
}
