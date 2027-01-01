import type { Signal, TemplateRef } from '@angular/core';

/** One column of a grid, as its page says it. */
export interface GridColumn<T = unknown> {
  /** The property of a row the column sorts by, and its name for the templates of the page. */
  field: string;
  header: string;
  /** The width as it starts: a share of the rest, and the least. */
  flex: number;
  minWidth: number;
  /** A column that does not sort has its name alone as heading. */
  sortable?: boolean;
  /** How two values of the column compare, where not as `compare` does. */
  compare?: (a: unknown, b: unknown) => number;
  /** In the block of a narrow page the value stands without the name of its column. */
  bare?: boolean;
  /** A row without a value here leaves the column out of its block. */
  blank?: (row: T) => boolean;
  /** The filter of AG Grid that opens from the heading of the column. */
  filter?: ColumnFilter;
}

export interface ColumnFilter {
  /** A filter of AG Grid by its name, or a component of the page. */
  component: unknown;
  params?: object;
  /** What the menu says above the filter, such as the unit of its values. */
  note?: string;
}

/** What the menu of a column holds now; null once it holds nothing. */
export interface Filtered {
  field: string;
  model: unknown;
}

export interface GridSort {
  field: string;
  dir: 'asc' | 'desc';
}

/** What a template of the page for a cell gets: the row and the field of the value. */
export interface CellContext<T = unknown> {
  $implicit: T;
  field: string;
}

/** The column of a narrow page, which holds the whole row. */
export const blockColumn = 'item';

/** What the cells and headings of a grid read from it. */
export abstract class GridView {
  abstract readonly columns: Signal<GridColumn[]>;
  /** The columns that are not hidden. */
  abstract readonly shown: Signal<GridColumn[]>;
  abstract readonly sort: Signal<GridSort | null>;
  abstract readonly cell: Signal<TemplateRef<CellContext>>;
  abstract readonly filter: Signal<TemplateRef<{ $implicit: string }> | undefined>;
  /** The fields of the columns that are filtered. */
  abstract readonly filtered: Signal<readonly string[]>;
  /** Puts the filter of a column into `host`; answers what takes it away again. */
  abstract mountFilter(field: string, host: HTMLElement): Promise<() => void>;
  abstract toggleSort(field: string): void;
  abstract moveColumn(field: string, by: 1 | -1): void;
  abstract widenColumn(field: string, by: number): void;
}

/** Ascending, then descending, then not sorted. */
export function nextSort(sort: GridSort | null, field: string): GridSort | null {
  if (sort?.field !== field) {
    return { field, dir: 'asc' };
  }
  return sort.dir === 'asc' ? { field, dir: 'desc' } : null;
}

/**
 * The order of two values of a column: numbers by their value, words by the alphabet. A value that
 * is not known is `null` and comes last in both directions. A number left out (`undefined`), such
 * as the pull request of an item without one, comes first ascending.
 */
export function compare(a: unknown, b: unknown, descending = false): number {
  if (a === null || b === null) {
    // The grid turns the answer around for the other direction.
    return (Number(a === null) - Number(b === null)) * (descending ? -1 : 1);
  }
  if (typeof a === 'string') {
    return a.localeCompare(b as string);
  }
  return ((a as number | undefined) ?? -1) - ((b as number | undefined) ?? -1);
}
