/** Which filter menu of AG Grid each column of the list of items has. */
import type { ColumnFilter } from '../grid/grid-model';
import type { ConditionField, SortField } from './choice';
import { begins, durations, kinds } from './filters';
import type { Selection } from './items-view';
import { ListFilter } from './list-filter';

/** The columns that offer their values, and which values. */
const lists: Partial<Record<SortField, Selection>> = {
  repo: 'repo',
  user: 'user',
  step: 'step',
  level: 'priority',
};

const types = {
  text: 'agTextColumnFilter',
  number: 'agNumberColumnFilter',
  date: 'agDateColumnFilter',
};

const common = ['equals', 'notEqual'];
const blanks = ['blank', 'notBlank'];
const ordered = [
  ...common,
  'greaterThan',
  'greaterThanOrEqual',
  'lessThan',
  'lessThanOrEqual',
  'inRange',
  ...blanks,
];

const beginsWith = {
  displayKey: begins,
  displayName: 'Begins with',
  numberOfInputs: 1,
  // The page filters the rows, not the grid.
  predicate: () => true,
};

export function filterOf(field: SortField): ColumnFilter {
  const list = lists[field];
  if (list) {
    return { component: ListFilter, params: { list } };
  }
  const name = field as ConditionField;
  const kind = kinds[name];
  const starts = name === 'number' || name === 'pull';
  const options = {
    text: ['contains', 'notContains', ...common, 'startsWith', 'endsWith', ...blanks],
    number: starts ? [beginsWith, ...ordered] : ordered,
    date: [...common, 'lessThan', 'greaterThan', 'inRange', ...blanks],
  }[kind];
  return {
    component: types[kind],
    note: durations.includes(name) ? 'In hours' : undefined,
    params: {
      filterOptions: options,
      defaultOption: starts ? begins : options[0],
      // The address holds one condition of a column.
      maxNumConditions: 1,
      debounceMs: 300,
      ...(kind === 'text' ? {} : { inRangeInclusive: true }),
      ...(durations.includes(name) ? { filterPlaceholder: 'Hours' } : {}),
    },
  };
}
