import { condition, fits, type Model, modelOf, rawOf } from './filters';

describe('the condition of a column in the address', () => {
  it.each<[Parameters<typeof modelOf>[0], string, Model | null]>([
    ['number', '#4', { filterType: 'number', type: 'begins', filter: 4 }],
    ['sessions', ' 3 ', { filterType: 'number', type: 'equals', filter: 3 }],
    ['cost', 'range:1.5..2', { filterType: 'number', type: 'inRange', filter: 1.5, filterTo: 2 }],
    ['wait', 'blank', { filterType: 'number', type: 'blank' }],
    ['title', 'le: a', { filterType: 'text', type: 'contains', filter: 'le: a' }],
    ['title', 'nc:old', { filterType: 'text', type: 'notContains', filter: 'old' }],
    [
      'started',
      'before:2026-12-21',
      { filterType: 'date', type: 'lessThan', dateFrom: '2026-12-21 00:00:00', dateTo: null },
    ],
    ['number', 'abc', null],
    ['cost', 'range:1', null],
    ['cost', 'gt:', null],
    ['title', '', null],
  ])('reads %s=%s', (field, raw, model) => {
    expect(modelOf(field, raw)).toEqual(model);
  });

  it.each<[Parameters<typeof rawOf>[0], string]>([
    ['number', '4'],
    ['number', 'eq:4'],
    ['sessions', '3'],
    ['pull', 'notBlank'],
    ['later', 'le:1.5'],
    ['title', 'login'],
    ['title', 'has:eq:x'],
    ['title', 'has:blank'],
    ['title', 'sw:Fix'],
    ['finished', '2026-12-21'],
    ['finished', 'range:2026-12-01..2026-12-21'],
  ])('writes back what it read: %s=%s', (field, raw) => {
    expect(rawOf(field, modelOf(field, raw))).toBe(raw);
  });

  it('writes nothing for a range with one end', () => {
    expect(rawOf('cost', { filterType: 'number', type: 'inRange', filter: 1 })).toBe('');
    expect(rawOf('cost', null)).toBe('');
  });
});

describe('a value that is not known', () => {
  it.each([
    'eq:1',
    'ne:1',
    'lt:1',
    'le:1',
    'gt:1',
    'ge:1',
    'range:0..2',
    'notBlank',
  ])('fits no condition %s', (raw) => {
    expect(fits('number', null, condition('cost', raw)!)).toBe(false);
  });

  it('fits "blank" alone', () => {
    expect(fits('date', null, condition('finished', 'blank')!)).toBe(true);
    expect(fits('date', '2026-12-21', condition('finished', 'blank')!)).toBe(false);
    expect(fits('date', null, condition('finished', 'before:2026-12-21')!)).toBe(false);
  });

  it.each([
    ['eq:Fix', true],
    ['ne:fix', false],
    ['sw:f', true],
    ['ew:x', true],
    ['nc:i', false],
    ['has:I', true],
  ])('is compared as words without case: %s', (raw, fitting) => {
    expect(fits('text', 'fix', condition('title', raw)!)).toBe(fitting);
  });
});
