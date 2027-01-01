/** Which columns of the list of items a person shows, kept in this browser. */
import { type SortField, sortFields } from './choice';

export const columnsKey = 'partition.items.columns';

/** The columns that show figures of /v1/item-figures. */
export const figureFields: readonly SortField[] = [
  'started',
  'finished',
  'wait',
  'worked',
  'later',
  'rounds',
  'cost',
];

/** The columns a person may hide: all but the title, which names the row and opens its item. */
export const optionalFields = sortFields.filter((field) => field !== 'title');

const byDefault = optionalFields.filter(
  (field) => field === 'finished' || !figureFields.includes(field),
);

/** The kept choice; the columns of the start without one and without storage. */
export function storedColumns(): SortField[] {
  try {
    const value: unknown = JSON.parse(
      window.localStorage.getItem(columnsKey) ?? 'null',
    );
    return Array.isArray(value)
      ? optionalFields.filter((field) => value.includes(field))
      : byDefault;
  } catch {
    return byDefault;
  }
}

export function keepColumns(fields: readonly SortField[]): void {
  try {
    window.localStorage.setItem(columnsKey, JSON.stringify(fields));
  } catch {
    // Without storage the choice holds until the page is left.
  }
}
