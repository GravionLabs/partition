import type { Choice, SortField } from './choice';

/** One option of a filter; the empty value is the choice of all. */
export interface Option {
  value: string;
  label: string;
}

/**
 * What the headings of the grid read and change. The page provides it; the grid creates the
 * headings below the page, so they find it there.
 */
export abstract class ItemsView {
  abstract choice(): Choice;
  abstract options(name: 'step' | 'user' | 'priority'): Option[];
  abstract selected(name: 'step' | 'user' | 'priority'): string;
  abstract search(name: 'q' | 'number' | 'sessions' | 'pull', value: string): void;
  abstract pickOption(name: string, value: string): void;
  /** A heading: ascending, then descending, then the order of the list. */
  abstract toggleSort(field: SortField): void;
  /** Moves the column of the field by one place, and widens it, for the keyboard. */
  abstract moveColumn(field: SortField, by: 1 | -1): void;
  abstract widenColumn(field: SortField, by: number): void;
}

export const headers: Record<SortField, string> = {
  number: 'Number',
  title: 'Title',
  repo: 'Repository',
  user: 'User',
  step: 'Step',
  level: 'Priority',
  sessions: 'Sessions',
  pull: 'Pull request',
};
