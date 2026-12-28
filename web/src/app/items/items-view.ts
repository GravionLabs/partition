import type { Choice, SortField } from './choice';

/** One option of a filter; the empty value is the choice of all. */
export interface Option {
  value: string;
  label: string;
}

/**
 * What the filters of the list read and change. The page provides it, and declares the template of
 * the filters, so they find it there.
 */
export abstract class ItemsView {
  abstract choice(): Choice;
  abstract options(name: 'step' | 'user' | 'priority'): Option[];
  abstract selected(name: 'step' | 'user' | 'priority'): string;
  abstract search(name: 'q' | 'number' | 'sessions' | 'pull', value: string): void;
  abstract pickOption(name: string, value: string): void;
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
