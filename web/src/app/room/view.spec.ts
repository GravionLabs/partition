import { item, state } from '../../testing/dispatcher';
import { needsYou } from './needs';
import { relative } from './time';
import type { ReadFlows } from '../data/read';
import { blockerLinks } from './waits-for';
import {
  board,
  idleRows,
  poimenLink,
  repositories,
  room,
  silent,
  stepsInOrder,
} from './view';
import { waitReason } from './wait-reason';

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

describe('room', () => {
  it('makes a sentence from every code of the read side', () => {
    const codes = [
      'paused',
      'daily_cost_limit',
      'user_disabled',
      'open_items_limit',
      'not_granted',
      'no_worker',
      'no_worker_seen',
      'no_worker_with_tags',
      'no_free_slot',
      'accounts_at_limit',
      'slot_limit',
      'queued',
    ];
    for (const reason of codes) {
      expect(waitReason({ reason, needs: ['macos'] })).toMatch(/^[A-Z].* .*\.$/);
    }
    expect(waitReason({ reason: 'queued', needs: [], repairs_red_base: true })).toBe(
      'Ahead, as it repairs a red base. It is queued: just added, or behind another job of its item.',
    );
    expect(waitReason({ reason: 'open_items_limit', open_items_bound: 'places' })).toBe(
      'Its repository has as many items in work as its limit.',
    );
    expect(waitReason({ reason: 'open_items_limit', open_items_bound: 'all' })).toBe(
      'Its repository has twice as many items in work as its limit, with those that wait for their merge.',
    );
    expect(waitReason({ reason: 'no_worker_with_tags', needs: ['macos', 'gpu'] })).toContain(
      'macos, gpu',
    );
  });

  it('shows an unknown code as it is', () => {
    expect(waitReason({ reason: 'moon_phase' })).toBe('moon_phase');
  });

  it('sorts into running and waiting, the oldest first', () => {
    const lists = room(
      state(1, {
        items: [
          {
            ...item(1, 'handover'),
            title: 'One',
            handover_reason: 'Checks are red.',
          },
          { ...item(2), title: 'Two' },
          item(3),
        ],
        leases: [lease(3, '2026-12-22T09:00:00Z'), lease(2, '2026-12-22T08:00:00Z')],
        blocked_issues: [
          {
            repo: 'acme/shop',
            number: 4,
            title: 'Four',
            user: 'alice',
            blockers: ['acme/shop#3'],
            read_at: '2026-12-22T09:00:00Z',
          },
        ],
      }),
      '',
    );

    expect(lists.running.map((r) => [r.number, r.line])).toEqual([
      [2, 'on mac'],
      [3, 'on mac'],
    ]);
    expect(lists.waiting.map((r) => [r.title, r.line])).toEqual([
      ['Four', ''],
    ]);
    expect(lists.waiting[0].step).toEqual({ value: 'Not started', icon: 'pi pi-circle' });
  });

  it('shows a released handover that waits for blockers as waiting, not as needing a person', () => {
    const snapshot = state(1, {
      items: [
        {
          ...item(4, 'handover'),
          can_give_back: true,
          waits_for_blockers: ['acme/shop#3', 'other/lib#7'],
        },
      ],
      blocked_issues: [
        {
          repo: 'acme/shop',
          number: 4,
          title: 'Four',
          user: 'alice',
          blockers: ['acme/shop#3', 'other/lib#7'],
          read_at: '2026-12-22T09:00:00Z',
        },
      ],
    });

    expect(needsYou(snapshot, '', 0)).toEqual([]);
    const [row, ...rest] = room(snapshot, '').waiting;
    expect(rest).toEqual([]);
    expect(row).toMatchObject({
      blockers: ['acme/shop#3', 'other/lib#7'],
      route: ['/items', 'acme', 'shop', '4'],
    });
    expect(board(snapshot, '').columns[0].waiting[0].line).toBe('Waits for #3, other/lib#7.');
    expect(poimenLink(snapshot.items[0])).toBeUndefined();
    expect(blockerLinks('acme/shop', row.blockers!)).toEqual([
      { text: '#3', href: 'https://github.com/acme/shop/issues/3' },
      { text: 'other/lib#7', href: 'https://github.com/other/lib/issues/7' },
    ]);
  });

  it('puts the oldest handover first, and one without a time last', () => {
    const handedOver = (n: number, since?: string) => ({
      ...item(n, 'handover'),
      handover_since: since,
    });
    const needs = needsYou(
      state(1, {
        items: [
          handedOver(1),
          handedOver(2, '2026-12-22T09:00:00Z'),
          handedOver(3, '2026-12-22T07:00:00Z'),
        ],
      }),
      '',
      0,
    );

    expect(needs.map((r) => [r.number, r.since])).toEqual([
      [3, '2026-12-22T07:00:00Z'],
      [2, '2026-12-22T09:00:00Z'],
      [1, undefined],
    ]);
  });

  it('narrows the lists to a repository, and keeps the selected one to choose', () => {
    const s = state(1, {
      items: [item(1, 'handover'), { ...item(2, 'handover'), repo: 'acme/app' }],
    });

    expect(needsYou(s, 'acme/app', 0).map((r) => r.number)).toEqual([2]);
    expect(repositories(s, 'acme/gone')).toEqual(['acme/app', 'acme/gone', 'acme/shop']);
  });

  it('counts a worker as silent after two minutes without a heartbeat', () => {
    const now = Date.parse('2026-12-22T10:02:00Z');
    const worker = { last_seen: '2026-12-22T10:00:00Z' } as never;

    expect(silent(worker, now)).toBe(false);
    expect(silent(worker, now + 1)).toBe(true);
    expect(silent({} as never, now)).toBe(true);
  });

  it('writes relative times', () => {
    const now = 1_000_000_000;

    expect(relative(now - 1_000, now)).toBe('now');
    expect(relative(now - 42_000, now)).toBe('42 s ago');
    expect(relative(now - 5 * 60_000, now)).toBe('5 min ago');
    expect(relative(now - 3 * 3_600_000, now)).toBe('3 h ago');
    expect(relative(now + 2 * 86_400_000, now)).toBe('in 2 d');
  });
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
  const numbers = (cards: { number: number }[]) => cards.map((c) => c.number);

  it('puts an item in Running exactly when a session of it holds a lease', () => {
    for (const step of ['implement', 'checks', 'merge', 'handover']) {
      const items = [item(1, step), item(2, step)];
      const [column] = board(
        state(1, { items, leases: [lease(2, '2026-12-22T09:00:00Z')] }),
        '',
      ).columns;

      expect(numbers(column.running), step).toEqual([2]);
      expect(numbers(column.waiting), step).toEqual([1]);
    }
  });

  it('keeps a lease of another repository away from an item', () => {
    const items = [{ ...item(2), repo: 'acme/app' }];
    const [column] = board(
      state(1, { items, leases: [lease(2, '2026-12-22T09:00:00Z')] }),
      '',
    ).columns;

    expect(column.running).toEqual([]);
  });

  it('orders Waiting by the longest wait, and Running by the start', () => {
    const [column] = board(
      state(1, {
        items: [1, 2, 3, 4, 5].map((n) => item(n)),
        leases: [lease(1, '2026-12-22T09:00:00Z'), lease(2, '2026-12-22T08:00:00Z')],
        // Item 3 has no job: the state does not say since when it waits.
        waiting_jobs: [job(4, '2026-12-22T09:00:00Z'), job(5, '2026-12-22T07:00:00Z')],
      }),
      '',
    ).columns;

    expect(numbers(column.running)).toEqual([2, 1]);
    expect(numbers(column.waiting)).toEqual([5, 4, 3]);
  });

  it('says for every step without a job what it waits for', () => {
    const words = (step: string) =>
      board(state(1, { items: [item(1, step)] }), '').columns[0].waiting[0].line;

    expect(words('merge')).toBe('Waits for the merge.');
    expect(words('handover')).toBe('Waits for a person.');
    expect(words('constructor')).toBe('Waits in the step constructor.');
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

  it('narrows the cards of both lanes to a repository', () => {
    const items = [item(1), { ...item(2), repo: 'acme/app' }, { ...item(3), repo: 'acme/app' }];
    const leases = [{ ...lease(2, '2026-12-22T09:00:00Z'), repo: 'acme/app' }];
    const [column] = board(state(1, { items, leases }), 'acme/app').columns;

    expect(numbers(column.running)).toEqual([2]);
    expect(numbers(column.waiting)).toEqual([3]);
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

describe('priority in the waiting lists', () => {
  const waiting = () =>
    state(10, {
      items: [1, 2, 3, 4, 5].map((n) => ({
        ...item(n),
        ...(n === 1 ? { priority: 'low' as const } : {}),
        ...(n === 3 ? { priority: 'high' as const, raised_by: 'acme/shop#9' } : {}),
        ...(n === 5 ? { priority: 'high' as const } : {}),
      })),
      waiting_jobs: [1, 2, 3, 4, 5].map((n) => ({
        job: `job-${n}`,
        repo: 'acme/shop',
        number: n,
        user: 'alice',
        role: 'implement',
        since: `2026-12-22T0${n}:00:00Z`,
      })),
      blocked_issues: [
        {
          repo: 'acme/shop',
          number: 6,
          title: 'Blocked',
          user: 'alice',
          blockers: ['acme/shop#1'],
          read_at: '2026-12-22T10:00:00Z',
          priority: 'high',
        },
      ],
    });

  it('puts high first and low last in the control room, in the order of today within a level', () => {
    const rows = room(waiting(), '').waiting;

    expect(rows.map((r) => r.number)).toEqual([3, 5, 6, 2, 4, 1]);
    expect(rows[0]).toMatchObject({ priority: 'high', raisedBy: 'acme/shop#9' });
    expect(rows[5].priority).toBe('low');
  });

  it('does the same in the Waiting lane of the board', () => {
    const cards = board(waiting(), '').columns[0].waiting;

    expect(cards.map((c) => c.number)).toEqual([3, 5, 2, 4, 1]);
    expect(cards[0]).toMatchObject({ priority: 'high', raisedBy: 'acme/shop#9' });
  });
});

describe('the places of the waiting jobs', () => {
  const job = (number: number, since: string, place?: number) => ({
    job: `job-${number}`,
    repo: 'acme/shop',
    number,
    user: 'alice',
    role: 'implement',
    since,
    place,
  });
  const jobs = (places: boolean) =>
    state(1, {
      items: [item(1), item(2), item(3), { ...item(4), priority: 'high' }, item(5)],
      waiting_jobs: [
        job(1, '2026-12-22T01:00:00Z', places ? 2 : undefined),
        job(2, '2026-12-22T02:00:00Z'),
        job(3, '2026-12-22T03:00:00Z', places ? 1 : undefined),
        job(4, '2026-12-22T04:00:00Z'),
        // Another user's, with the same place as job 3 and older.
        job(5, '2026-12-22T00:30:00Z', places ? 1 : undefined),
      ],
    });

  it('sorts Waiting by the place, then by age, and the rest behind in the order of before', () => {
    const rows = room(jobs(true), '').waiting;

    expect(rows.map((r) => [r.number, r.place])).toEqual([
      [5, 1],
      [3, 1],
      [1, 2],
      [4, undefined],
      [2, undefined],
    ]);
  });

  it('keeps the order by priority and age when no place is sent', () => {
    expect(room(jobs(false), '').waiting.map((r) => r.number)).toEqual([4, 5, 1, 2, 3]);
  });
});

describe('poimenLink', () => {
  it.each([
    'group/project/repo',
    'shop',
    'acme/',
    'acme/shop&pr=1',
    'acme/my shop',
    '../shop',
    'acme/..',
  ])('is none for %s, which is not owner/name on GitHub', (repo) => {
    expect(poimenLink({ ...item(1, 'handover'), repo })).toBeUndefined();
  });

  it('takes every character of a GitHub name', () => {
    expect(poimenLink({ ...item(1, 'handover'), repo: 'a-1/.github_x.y' })).toBe(
      'poimen://task?repo=a-1/.github_x.y&issue=1',
    );
  });
});

describe('an item that waits for a red base', () => {
  const waits = () =>
    state(1, {
      items: [{ ...item(1, 'merge'), waits_for_red_base: true }, item(2, 'merge')],
    });

  it('says so in Waiting, with the repository; another item in the step says its wait', () => {
    expect(room(waits(), '').waiting.map((r) => [r.number, r.line])).toEqual([
      [1, 'Waits for the red base of acme/shop.'],
      [2, 'Waits for the merge.'],
    ]);
    expect(board(waits(), '').columns[0].waiting.map((c) => [c.number, c.line])).toEqual([
      [1, 'Waits for the red base of acme/shop.'],
      [2, 'Waits for the merge.'],
    ]);
  });

  it('is listed once when it has a job, and not for another repository', () => {
    const job = {
      job: 'job-1',
      repo: 'acme/shop',
      number: 1,
      user: 'alice',
      role: 'repair',
      since: '2026-12-22T10:00:00Z',
    };

    expect(room({ ...waits(), waiting_jobs: [job] }, '').waiting.map((r) => r.id)).toEqual([
      'job-1',
      'item-acme/shop#2',
    ]);
    expect(room(waits(), 'acme/other').waiting).toEqual([]);
  });
});

describe('the tag of the step', () => {
  const session = (number: number, role: string) => ({
    ...lease(number, '2026-12-22T09:00:00Z'),
    role,
  });
  const job = (number: number, role: string) => ({
    job: `job-${number}`,
    repo: 'acme/shop',
    number,
    user: 'alice',
    role,
    since: '2026-12-22T09:00:00Z',
    reason: 'no_free_slot',
  });
  const blocked = (number: number) => ({
    repo: 'acme/shop',
    number,
    title: 'Blocked',
    user: 'alice',
    blockers: ['acme/shop#1'],
    read_at: '2026-12-22T09:00:00Z',
  });

  it.each([
    ['new', 'New', 'pi pi-plus-circle'],
    ['implement', 'Implement', 'pi pi-code'],
    ['review', 'Review', 'pi pi-eye'],
    ['fix', 'Fix', 'pi pi-wrench'],
    ['repair', 'Repair', 'pi pi-hammer'],
    ['merge', 'Merge', 'pi pi-code-branch'],
    ['triage', 'Triage', 'pi pi-circle'],
    ['constructor', 'Constructor', 'pi pi-circle'],
  ])('names the step %s with its icon', (step, value, icon) => {
    const [row] = room(state(1, { items: [item(1, step)] }), '').waiting;

    expect(row.step).toEqual({ value, icon });
  });

  it('says Handover for a released handover that waits for blockers', () => {
    const items = [{ ...item(1, 'handover'), waits_for_blockers: ['acme/shop#3'] }];
    const handover = { value: 'Handover', icon: 'pi pi-user' };

    const listed = room(state(1, { items, blocked_issues: [blocked(1)] }), '').waiting;
    expect(listed.map((r) => r.step)).toEqual([handover]);
    const unlisted = room(state(1, { items }), '').waiting;
    expect(unlisted.map((r) => [r.step, r.line])).toEqual([[handover, 'Waits for #3.']]);
  });

  it('takes the step of the item, and keeps a role that differs in the line', () => {
    const lists = room(
      state(1, {
        items: [item(1, 'repair'), item(2, 'checks'), item(3, 'review'), item(4, 'checks')],
        leases: [session(1, 'repair'), session(2, 'fix')],
        waiting_jobs: [job(3, 'review'), job(4, 'repair')],
      }),
      '',
    );

    expect(lists.running.map((r) => [r.step?.value, r.line])).toEqual([
      ['Repair', 'on mac'],
      ['Checks', 'fix on mac'],
    ]);
    expect(lists.waiting.map((r) => [r.step?.value, r.line])).toEqual([
      ['Review', 'No suitable worker has a free slot.'],
      ['Checks', 'repair: No suitable worker has a free slot.'],
    ]);
  });

  it('takes the role of a session or job whose item the state does not have', () => {
    const lists = room(
      state(1, { leases: [session(1, 'fix')], waiting_jobs: [job(2, 'onboard')] }),
      '',
    );

    expect([...lists.running, ...lists.waiting].map((r) => [r.step, r.line])).toEqual([
      [{ value: 'Fix', icon: 'pi pi-wrench' }, 'on mac'],
      [{ value: 'Onboard', icon: 'pi pi-circle' }, 'No suitable worker has a free slot.'],
    ]);
  });

  it('is not set on the rows under Needs you and Idle and on the cards of the board', () => {
    const s = state(1, {
      items: [item(1, 'handover'), item(2, 'merge')],
      idle: {
        since: '2026-12-22T09:00:00Z',
        holders: [
          { repo: 'acme/shop', number: 1, title: 'One', reason: 'handed_over', holds: 0 },
        ],
      },
    });
    const rows = [
      ...needsYou(s, '', 0),
      ...idleRows(s, ''),
      ...board(s, '').columns.flatMap((c) => [...c.running, ...c.waiting]),
    ];

    expect(rows.length).toBe(4);
    expect(rows.filter((r) => r.step)).toEqual([]);
  });
});

describe('the items without a job', () => {
  it('lists every open one with the sentence of the board', () => {
    const steps = ['new', 'implement', 'review', 'fix', 'repair', 'merge', 'triage'];
    const s = state(1, { items: steps.map((step, i) => item(i + 1, step)) });
    const lines = (rows: { number: number; line: string }[]) =>
      rows.map((r) => [r.number, r.line]).sort(([a], [b]) => Number(a) - Number(b));

    const listed = room(s, '').waiting;
    expect(lines(listed)).toEqual(lines(board(s, '').columns.flatMap((c) => c.waiting)));
    expect(listed.length).toBe(steps.length);
    expect(listed[5]).toMatchObject({
      line: 'Waits for the merge.',
      route: ['/items', 'acme', 'shop', '6'],
    });
    expect(listed.filter((r) => r.since)).toEqual([]);
  });

  it('leaves out what is not open, needs a person or is listed already', () => {
    const s = state(1, {
      items: [
        item(1, 'merged'),
        item(2, 'closed'),
        item(3, 'done'),
        { ...item(4, 'checks'), inactive: 'withdrawn' },
        item(5, 'handover'),
        item(6, 'implement'),
        item(7, 'implement'),
        { ...item(8, 'handover'), waits_for_blockers: ['acme/shop#1'] },
      ],
      leases: [lease(6, '2026-12-22T09:00:00Z')],
      blocked_issues: [7, 8].map((number) => ({
        repo: 'acme/shop',
        number,
        title: 'Blocked',
        user: 'alice',
        blockers: ['acme/shop#1'],
        read_at: '2026-12-22T09:00:00Z',
      })),
    });

    expect(room(s, '').waiting.map((r) => r.id)).toEqual([
      'blocked-acme/shop#7',
      'blocked-acme/shop#8',
    ]);
  });

  it('orders places, then high and low, and jobs, items and blocked issues within a level', () => {
    const job = (number: number, since: string, place?: number) => ({
      job: `job-${number}`,
      repo: 'acme/shop',
      number,
      user: 'alice',
      role: 'implement',
      since,
      place,
    });
    const s = state(1, {
      items: [
        item(1),
        item(2),
        item(3),
        { ...item(4, 'merge'), repo: 'acme/shop' },
        { ...item(9, 'checks'), repo: 'acme/app' },
        { ...item(5, 'checks'), priority: 'low' as const },
        { ...item(6, 'merge'), priority: 'high' as const },
      ],
      waiting_jobs: [
        job(1, '2026-12-22T03:00:00Z'),
        job(2, '2026-12-22T02:00:00Z'),
        job(3, '2026-12-22T04:00:00Z', 1),
      ],
      blocked_issues: [
        {
          repo: 'acme/app',
          number: 1,
          title: 'Blocked',
          user: 'alice',
          blockers: ['acme/shop#1'],
          read_at: '2026-12-22T09:00:00Z',
        },
      ],
    });

    expect(room(s, '').waiting.map((r) => r.key)).toEqual([
      'acme/shop#3',
      'acme/shop#6',
      'acme/shop#2',
      'acme/shop#1',
      'acme/app#9',
      'acme/shop#4',
      'acme/app#1',
      'acme/shop#5',
    ]);
    expect(room(s, 'acme/app').waiting.map((r) => r.key)).toEqual(['acme/app#9', 'acme/app#1']);
  });
});
