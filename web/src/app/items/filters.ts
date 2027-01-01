/**
 * The filters of the columns of the list of items: how the address holds one, what AG Grid calls
 * it, and which values fit it. The address is the only place a filter is held.
 */
import type { ConditionField } from './choice';

export type Kind = 'text' | 'number' | 'date';

export const kinds: Record<ConditionField, Kind> = {
  title: 'text',
  number: 'number',
  sessions: 'number',
  pull: 'number',
  started: 'date',
  finished: 'date',
  wait: 'number',
  worked: 'number',
  later: 'number',
  rounds: 'number',
  cost: 'number',
};

/** The durations are filtered in hours. */
export const durations: readonly ConditionField[] = ['wait', 'worked', 'later'];

/** "Begins with" of a number of an item or a pull request: what an address of before means. */
export const begins = 'begins';

/** The names in the address of the conditions of each kind, and those of AG Grid. */
const operators: Record<Kind, Record<string, string>> = {
  text: {
    has: 'contains',
    nc: 'notContains',
    eq: 'equals',
    ne: 'notEqual',
    sw: 'startsWith',
    ew: 'endsWith',
  },
  number: {
    begins,
    eq: 'equals',
    ne: 'notEqual',
    lt: 'lessThan',
    le: 'lessThanOrEqual',
    gt: 'greaterThan',
    ge: 'greaterThanOrEqual',
    range: 'inRange',
  },
  date: {
    on: 'equals',
    ne: 'notEqual',
    before: 'lessThan',
    after: 'greaterThan',
    range: 'inRange',
  },
};

/** The condition a value alone in the address stands for. */
const plain = (field: ConditionField) =>
  field === 'number' || field === 'pull'
    ? begins
    : { text: 'contains', number: 'equals', date: 'equals' }[kinds[field]];

export interface Condition {
  /** As AG Grid names it. */
  type: string;
  /** Empty for `blank` and `notBlank`. */
  from: string;
  to: string;
}

/** The condition the address holds for a column, null for none. */
export function condition(field: ConditionField, raw: string): Condition | null {
  const kind = kinds[field];
  // `#` and spaces around a number do not count.
  const text = kind === 'text' ? raw : raw.trim().replace(/^#/, '');
  if (!text) {
    return null;
  }
  if (text === 'blank' || text === 'notBlank') {
    return { type: text, from: '', to: '' };
  }
  const [, name, rest] = /^([a-zA-Z]+):(.*)$/s.exec(text) ?? [];
  const type = name && operators[kind][name];
  if (!type) {
    return { type: plain(field), from: text, to: '' };
  }
  if (type === 'inRange') {
    const [from, to = ''] = rest.split('..');
    return from && to ? { type, from, to } : null;
  }
  return rest ? { type, from: rest, to: '' } : null;
}

/** The model AG Grid shows in the menu of a column. */
export type Model = {
  filterType: Kind;
  type: string;
  filter?: string | number;
  filterTo?: number;
  dateFrom?: string | null;
  dateTo?: string | null;
};

/** The model of what the address holds; null too for a value the menu cannot show. */
export function modelOf(field: ConditionField, raw: string): Model | null {
  const found = condition(field, raw);
  if (!found) {
    return null;
  }
  const { type, from, to } = found;
  const filterType = kinds[field];
  if (!from) {
    return { filterType, type };
  }
  if (filterType === 'text') {
    return { filterType, type, filter: from };
  }
  if (filterType === 'date') {
    return {
      filterType,
      type,
      dateFrom: `${from} 00:00:00`,
      dateTo: to ? `${to} 00:00:00` : null,
    };
  }
  if (!Number.isFinite(Number(from)) || !Number.isFinite(Number(to))) {
    return null;
  }
  return { filterType, type, filter: Number(from), ...(to ? { filterTo: Number(to) } : {}) };
}

/** The value of the address for what the menu of a column holds; empty for no filter. */
export function rawOf(field: ConditionField, model: Model | null): string {
  if (!model) {
    return '';
  }
  const { type } = model;
  if (type === 'blank' || type === 'notBlank') {
    return type;
  }
  const kind = kinds[field];
  const day = (value: string | null | undefined) => value?.slice(0, 10) ?? '';
  const from = kind === 'date' ? day(model.dateFrom) : String(model.filter ?? '');
  const to = kind === 'date' ? day(model.dateTo) : String(model.filterTo ?? '');
  const name = Object.keys(operators[kind]).find((n) => operators[kind][n] === type);
  if (!from || !name || (type === 'inRange' && !to)) {
    return '';
  }
  if (type === 'inRange') {
    return `${name}:${from}..${to}`;
  }
  // A value alone must not read as another condition.
  const alone = type === plain(field) && !/^([a-zA-Z]+:|(not)?blank$)/i.test(from);
  return alone ? from : `${name}:${from}`;
}

/** The day of a time where the person is, as the date fields have it. */
export function dayOf(time: number): string {
  const date = new Date(time);
  const two = (n: number) => String(n).padStart(2, '0');
  return `${date.getFullYear()}-${two(date.getMonth() + 1)}-${two(date.getDate())}`;
}

/**
 * Whether a value fits a condition. `null` is a value that is not known: it fits `blank` and no
 * other condition of a number or a date.
 */
export function fits(
  kind: Kind,
  value: string | number | null,
  { type, from, to }: Condition,
): boolean {
  const blank = value === null || value === '';
  if (type === 'blank' || type === 'notBlank') {
    return blank === (type === 'blank');
  }
  if (kind === 'text') {
    const text = String(value ?? '').toLowerCase();
    const word = from.toLowerCase();
    switch (type) {
      case 'contains':
        return text.includes(word);
      case 'notContains':
        return !text.includes(word);
      case 'equals':
        return text === word;
      case 'notEqual':
        return text !== word;
      case 'startsWith':
        return text.startsWith(word);
      default:
        return text.endsWith(word);
    }
  }
  if (value === null) {
    return false;
  }
  if (type === begins) {
    return String(value).startsWith(from);
  }
  // Days compare as words, numbers by their value.
  const of = (bound: string) => (kind === 'date' ? bound : Number(bound));
  switch (type) {
    case 'equals':
      return value === of(from);
    case 'notEqual':
      return value !== of(from);
    case 'lessThan':
      return value < of(from);
    case 'lessThanOrEqual':
      return value <= of(from);
    case 'greaterThan':
      return value > of(from);
    case 'greaterThanOrEqual':
      return value >= of(from);
    default:
      return value >= of(from) && value <= of(to);
  }
}
