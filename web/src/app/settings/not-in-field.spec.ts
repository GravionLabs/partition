import { notInField } from './not-in-field';

describe('what a field of a setting does not show', () => {
  it.each([
    ['accept_label', null, []],
    ['accept_label', 'go', []],
    ['accept_label', 'agent:auto', ['Both names count: partition:auto or agent:auto.']],
    ['skip_labels', null, []],
    ['skip_labels', ['later'], []],
    ['skip_labels', ['later', 'agent:plan'], ['Both names count: partition:plan or agent:plan.']],
    [
      'skip_labels',
      [],
      ['Overridden, instead of interactive, needs-decision, needs-refinement (default).'],
    ],
    ['daily_cost_limit', null, ['No limit, the default.']],
    ['daily_cost_limit', { usd: 0, time_zone: 'UTC' }, []],
  ] as const)('%s %j', (name, value, lines) => {
    expect(notInField({ name, value })).toEqual(lines);
  });
});
