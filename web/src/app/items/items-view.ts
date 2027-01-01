import { timeNames } from '../room/times';
import type { SortField } from './choice';

/** One option of a filter; the empty value is the choice of all. */
export interface Option {
  value: string;
  label: string;
}

/** The filters that are a choice among options. */
export type Selection = 'repo' | 'step' | 'user' | 'priority';

/** What the lists of values of the columns read and change. The page provides it. */
export abstract class ItemsView {
  abstract options(name: Selection): Option[];
  abstract selected(name: Selection): string;
  abstract pickOption(name: Selection, value: string): void;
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
  started: 'Started',
  finished: 'Finished',
  wait: timeNames.wait,
  worked: 'Time worked',
  later: 'Later waits',
  rounds: 'Review rounds',
  cost: 'Known cost',
};
