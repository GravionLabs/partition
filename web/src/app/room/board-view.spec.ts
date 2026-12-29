import { item, state } from '../../testing/dispatcher';
import type { ReadFlows, ReadItem, ReadState } from '../data/read';
import {
  board,
  type Card,
  countWords,
  lanes,
  stepsInOrder,
  type WorkState,
  workTags,
} from './board-view';

const lease = (number: number, since: string) => ({
  job: `job-${number}`,
  lease: `lease-${number}`,
  repo: 'acme/shop',
  number,
  user: 'alice',
  worker: 'mac',
  role: 'implement',
  since,
  expires_at: since,
});

describe('board', () => {
  const job = (number: number, since: string) => ({
    job: `job-${number}`,
    repo: 'acme/shop',
    number,
    user: 'alice',
    role: 'implement',
    since,
    reason: 'paused',
  });
  const numbers = (cards: Card[]) => cards.map((c) => c.row.number);

  it('counts an item as running exactly when a session of it holds a lease', () => {
    for (const step of ['implement', 'checks', 'merge', 'handover']) {
      const items = [item(1, step), item(2, step)];
      const [column] = board(
        state(1, { items, leases: [lease(2, '2026-12-22T09:00:00Z')] }),
        '',
      ).columns;

      expect(numbers(column.cards), step).toEqual([2, 1]);
      expect(column.cards[0].state, step).toBe('running');
      expect(column.cards[1].state, step).not.toBe('running');
    }
  });

  it('keeps a lease of another repository away from an item', () => {
    const items = [{ ...item(2), repo: 'acme/app' }];
    const [column] = board(
      state(1, { items, leases: [lease(2, '2026-12-22T09:00:00Z')] }),
      '',
    ).columns;

    expect(column.cards.map((c) => c.state)).toEqual(['waiting']);
  });

  it('orders the running cards by start and the others by the longest wait', () => {
    const [column] = board(
      state(1, {
        items: [1, 2, 3, 4, 5].map((n) => item(n)),
        leases: [lease(1, '2026-12-22T09:00:00Z'), lease(2, '2026-12-22T08:00:00Z')],
        // Item 3 has no job: the state does not say since when it waits.
        waiting_jobs: [job(4, '2026-12-22T09:00:00Z'), job(5, '2026-12-22T07:00:00Z')],
      }),
      '',
    ).columns;

    // A paused card stands among the waiting ones.
    expect(column.cards.map((c) => [c.row.number, c.state])).toEqual([
      [2, 'running'],
      [1, 'running'],
      [5, 'paused'],
      [4, 'paused'],
      [3, 'waiting'],
    ]);
  });

  it('puts those that need a person between running and waiting, by since when', () => {
    const handedOver = (n: number, since?: string) => ({
      ...item(n, 'handover'),
      handover_since: since,
    });
    const [column] = board(
      state(1, {
        items: [
          // Waits only for blockers: it is waiting, whatever its priority.
          { ...item(1, 'handover'), waits_for_blockers: ['acme/shop#9'], priority: 'high' },
          handedOver(2),
          handedOver(3, '2026-12-22T09:00:00Z'),
          { ...handedOver(4, '2026-12-22T07:00:00Z'), priority: 'low' },
          handedOver(5),
        ],
        leases: [lease(5, '2026-12-22T09:00:00Z')],
      }),
      '',
    ).columns;

    expect(column.cards.map((c) => [c.row.number, c.state])).toEqual([
      [5, 'running'],
      [4, 'needs_you'],
      [3, 'needs_you'],
      [2, 'needs_you'],
      [1, 'waiting'],
    ]);
  });

  it('has the tags of the table of work in the style guide', () => {
    expect(workTags).toEqual({
      running: { severity: 'info', icon: 'pi pi-spinner pi-spin', value: 'Running' },
      needs_you: { severity: 'warn', icon: 'pi pi-user', value: 'Needs you' },
      paused: { severity: 'warn', icon: 'pi pi-pause', value: 'Paused' },
      waiting: { severity: 'secondary', icon: 'pi pi-clock', value: 'Waiting' },
    });
  });

  const first = (more: Partial<ReadItem>, others: Partial<ReadState> = {}) =>
    board(state(1, { items: [{ ...item(1, 'merge'), ...more }], ...others }), '').columns[0]
      .cards[0];

  it.each(['building', 'testing', 'merging'] as const)(
    'runs while its merge train is %s, and says which',
    (train) => {
      const card = first({ train: { base: 'main', number: 3, state: train } });

      expect(card.state).toBe('running');
      expect(card.row.line).toBe(`On merge train 3 of main, which is ${train}.`);
      expect(card.row.since).toBeUndefined();
    },
  );

  it('says that it waits for the next merge train', () => {
    const card = first({ train: { base: 'main', state: 'waiting' } });

    expect(card.state).toBe('waiting');
    expect(card.row.line).toBe('Waits for the next merge train of main.');
  });

  it('says what it said before without a train, and with a red base', () => {
    expect(first({ train: { base: 'main', number: 3, reason: 'Left out.' } }).row.line).toBe(
      'Waits for the merge.',
    );
    expect(first({ waits_for_red_base: true }).row.line).toBe(
      'Waits for the red base of acme/shop.',
    );
    expect(
      first({ waits_for_red_base: true, train: { base: 'main', state: 'waiting' } }).row.line,
    ).toBe('Waits for the red base of acme/shop.');
  });

  it('says why a person has to act, in the words of Needs you, and since when', () => {
    const card = first({
      step: 'handover',
      handover_code: 'cost_limit',
      handover_reason: 'Spent $5.',
      handover_since: '2026-12-22T07:00:00Z',
    });

    expect(card).toMatchObject({ state: 'needs_you', since: 'Handed over' });
    expect(card.row.line).toBe('The cost limit of the issue is reached.');
    expect(card.row.since).toBe('2026-12-22T07:00:00Z');
    // An older dispatcher does not say since when.
    expect(first({ step: 'handover' }).row).toMatchObject({
      line: 'No reason was recorded.',
      since: undefined,
    });
  });

  it('names in a header each number that is not 0', () => {
    const cards = (...states: WorkState[]) =>
      states.map((s) => ({ state: s }) as Card);

    expect(countWords(cards('running', 'running', 'waiting', 'paused'))).toBe(
      '2 running, 2 waiting',
    );
    expect(countWords(cards('paused'))).toBe('1 waiting');
    expect(countWords(cards('needs_you'))).toBe('1 needs you');
    expect(countWords(cards('needs_you', 'needs_you', 'needs_you'))).toBe('3 need you');
    expect(countWords(cards('waiting', 'needs_you', 'running'))).toBe(
      '1 running, 1 needs you, 1 waiting',
    );
  });

  it('has a lane per group with the states and the order of the columns, and none without', () => {
    const { columns } = board(
      state(1, {
        items: [item(1), { ...item(2), user: 'bob' }, item(3)],
        leases: [lease(3, '2026-12-22T09:00:00Z')],
      }),
      '',
    );

    expect(lanes(columns, '')).toEqual([]);
    expect(
      lanes(columns, 'user').map((l) => [
        l.name,
        l.count,
        l.cells[0].cards.map((c) => [c.row.number, c.state]),
      ]),
    ).toEqual([
      ['alice', 2, [[3, 'running'], [1, 'waiting']]],
      ['bob', 1, [[2, 'waiting']]],
    ]);
  });

  it('gives an answered report no card', () => {
    const shown = board(state(1, { items: [item(1, 'done')] }), '');

    expect(shown.columns).toEqual([]);
    expect(shown.inactive).toBe(1);
  });

  it('does not count a handover of a replay run as closed or taken back', () => {
    const items = [{ ...item(1, 'handover'), inactive: 'replay_run' }];
    const shown = board(state(1, { items }), '');

    expect(shown.columns).toEqual([]);
    expect(shown.inactive).toBe(0);
  });

  it('narrows the cards to a repository', () => {
    const items = [item(1), { ...item(2), repo: 'acme/app' }, { ...item(3), repo: 'acme/app' }];
    const leases = [{ ...lease(2, '2026-12-22T09:00:00Z'), repo: 'acme/app' }];
    const [column] = board(state(1, { items, leases }), 'acme/app').columns;

    expect(numbers(column.cards)).toEqual([2, 3]);
  });
});

describe('stepsInOrder', () => {
  const flows = (named: Record<string, string[][]>): ReadFlows => ({
    version: 1,
    flows: Object.entries(named).map(([name, versions]) => ({
      name,
      latest: versions.length,
      versions: versions.map((steps, i) => ({
        version: i + 1,
        steps: steps.map((step) => ({ name: step, kind: 'wait' as const })),
        transitions: [],
      })),
    })),
    routes: [],
  });
  const all = flows({
    default: [
      ['implement', 'checks', 'merge'],
      ['implement', 'repair', 'checks', 'merge'],
    ],
    report: [['triage', 'implement', 'publish']],
  });
  const v = (name: string, version: number) => ({ name, version });

  it('merges the flows of the items, the latest version first', () => {
    const steps = ['merge', 'publish', 'checks', 'triage', 'repair', 'implement'];
    const used = [v('report', 1), v('default', 1), v('default', 2), v('default', 2)];

    expect(stepsInOrder(steps, all, used)).toEqual([
      'triage',
      'implement',
      'publish',
      'repair',
      'checks',
      'merge',
    ]);
  });

  it('takes the version the items follow', () => {
    expect(stepsInOrder(['checks', 'repair'], all, [v('default', 1)])).toEqual([
      'checks',
      'repair',
    ]);
    expect(stepsInOrder(['checks', 'repair'], all, [v('default', 2)])).toEqual([
      'repair',
      'checks',
    ]);
  });

  it('puts an unnamed handover after a step a flow names for a person', () => {
    const named = flows({ default: [['implement', 'approval']] });
    named.flows[0].versions[0].steps[1].kind = 'person';

    expect(stepsInOrder(['handover', 'approval'], named, [v('default', 1)])).toEqual([
      'approval',
      'handover',
    ]);
  });

  it('keeps the order of today for what no flow names, handover last', () => {
    const used = [v('unknown', 1)];

    expect(stepsInOrder(['handover', 'zebra', 'merge', 'fix'], all, used)).toEqual([
      'fix',
      'merge',
      'zebra',
      'handover',
    ]);
  });
});
