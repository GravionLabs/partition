import { item, state } from '../../testing/dispatcher';
import { blockedList } from './blocked';
import { repositories, room } from './view';

const blocked = (number: number, blockers: (number | string)[], more: object = {}) => ({
  repo: 'acme/shop',
  number,
  title: `Issue ${number}`,
  user: 'alice',
  blockers: blockers.map((b) => (typeof b === 'number' ? `acme/shop#${b}` : b)),
  read_at: '2026-12-22T09:00:00Z',
  ...more,
});

const lease = (number: number) => ({
  job: `job-${number}`,
  lease: `lease-${number}`,
  repo: 'acme/shop',
  number,
  user: 'alice',
  worker: 'mac',
  role: 'implement',
  since: '2026-12-22T09:00:00Z',
  expires_at: '2026-12-22T11:00:00Z',
});

/** Number, depth and what the row says, of each row. */
const told = (rows: ReturnType<typeof blockedList>['rows']) =>
  rows.map((r) => [r.number, r.depth, r.line || (r.blockers ?? []).join(' ')]);

describe('blockedList', () => {
  it('begins a group with what is not blocked, and indents a chain below it', () => {
    const list = blockedList(
      state(1, {
        items: [item(432, 'review')],
        leases: [lease(432)],
        blocked_issues: [blocked(429, [428]), blocked(428, [432]), blocked(430, [432])],
      }),
      '',
    );

    expect(told(list.rows)).toEqual([
      [432, 0, 'Holds up 3 · running'],
      [428, 1, ''],
      [429, 2, ''],
      [430, 1, ''],
    ]);
    expect(list.rows.map((r) => r.under)).toEqual([undefined, '#432', '#428', '#432']);
    expect(list.rows[0].step?.value).toBe('Review');
    // The blockers above are not counted.
    expect(list.count).toBe(3);
  });

  it('says that a blocker needs a person', () => {
    const list = blockedList(
      state(1, { items: [item(1, 'handover')], blocked_issues: [blocked(2, [1])] }),
      '',
    );

    expect(list.rows[0]).toMatchObject({
      line: 'Holds up 1 · needs you',
      route: ['/items', 'acme', 'shop', '1'],
    });
  });

  it('lists an issue with several blockers once, in the first of its groups', () => {
    const list = blockedList(
      state(1, { blocked_issues: [blocked(5, [1, 2]), blocked(6, [2]), blocked(7, [1])] }),
      '',
    );

    // #1 and #2 hold up two each: by number.
    expect(told(list.rows)).toEqual([
      [1, 0, 'Holds up 2'],
      [5, 1, 'acme/shop#2'],
      [7, 1, ''],
      [2, 0, 'Holds up 2'],
      [6, 1, ''],
    ]);
  });

  it('puts below the blocked one an issue that also waits for the head', () => {
    const list = blockedList(
      state(1, { blocked_issues: [blocked(2, [1, 3]), blocked(3, [1])] }),
      '',
    );

    expect(told(list.rows)).toEqual([
      [1, 0, 'Holds up 2'],
      [3, 1, ''],
      [2, 2, 'acme/shop#1'],
    ]);
  });

  it('shows a blocker without an item as its reference, leading to GitHub', () => {
    const [head] = blockedList(
      state(1, { blocked_issues: [blocked(2, ['other/lib#7'])] }),
      '',
    ).rows;

    expect(head).toMatchObject({
      title: 'other/lib#7',
      repo: 'other/lib',
      href: 'https://github.com/other/lib/issues/7',
    });
    expect(head.route).toBeUndefined();
    expect(head.step).toBeUndefined();
  });

  it('lists issues that block each other in a circle once each', () => {
    const list = blockedList(
      state(1, {
        blocked_issues: [
          blocked(1, [3]),
          blocked(2, [1]),
          blocked(3, [2]),
          blocked(4, [3]),
          blocked(9, [9]),
        ],
      }),
      '',
    );

    expect(told(list.rows)).toEqual([
      [1, 0, 'Holds up 3 · waits for #3'],
      [2, 1, ''],
      [3, 2, ''],
      [4, 3, ''],
      [9, 0, 'Holds up 0'],
    ]);
    expect(list.count).toBe(5);
    expect(new Set(list.rows.map((r) => r.id)).size).toBe(5);
  });

  it('lists a circle that a blocker holds up below that blocker', () => {
    const list = blockedList(
      state(1, { blocked_issues: [blocked(2, [1, 3]), blocked(3, [2])] }),
      '',
    );

    expect(told(list.rows)).toEqual([
      [1, 0, 'Holds up 2'],
      [2, 1, 'acme/shop#3'],
      [3, 2, ''],
    ]);
  });

  it('puts the largest groups first, and below a blocker high first and low last', () => {
    const list = blockedList(
      state(1, {
        blocked_issues: [
          blocked(11, [1]),
          blocked(12, [2], { priority: 'low' }),
          blocked(13, [2]),
          blocked(15, [2], { priority: 'high' }),
          blocked(14, [2]),
          blocked(16, ['acme/app#3']),
        ],
      }),
      '',
    );

    expect(list.rows.map((r) => `${r.repo}#${r.number}`)).toEqual([
      'acme/shop#2',
      'acme/shop#15',
      'acme/shop#13',
      'acme/shop#14',
      'acme/shop#12',
      'acme/app#3',
      'acme/shop#16',
      'acme/shop#1',
      'acme/shop#11',
    ]);
  });

  it('has with a repository its blocked issues, and their blockers of another one', () => {
    const s = state(1, {
      blocked_issues: [
        blocked(5, ['acme/lib#4']),
        blocked(4, ['acme/shop#3'], { repo: 'acme/lib' }),
        blocked(8, ['acme/lib#4'], { repo: 'acme/lib' }),
        blocked(1, ['acme/shop#2'], { repo: 'acme/app' }),
      ],
    });
    const list = blockedList(s, 'acme/shop');

    // acme/lib#4 stands between: #5 waits for it. #8 leads to nothing of the repository.
    expect(list.rows.map((r) => [`${r.repo}#${r.number}`, r.depth, r.line])).toEqual([
      ['acme/shop#3', 0, 'Holds up 1'],
      ['acme/lib#4', 1, ''],
      ['acme/shop#5', 2, ''],
    ]);
    expect(list.count).toBe(1);
    expect(repositories(s, '')).toContain('acme/shop');
  });

  it('holds with Next every open item', () => {
    const s = state(1, {
      items: [item(1, 'implement'), { ...item(2, 'handover'), waits_for_blockers: ['acme/shop#1'] }],
      blocked_issues: [blocked(2, [1])],
    });

    expect(room(s, '').next.map((r) => r.number)).toEqual([1]);
    expect(blockedList(s, '').rows.map((r) => r.number)).toEqual([1, 2]);
  });

  it('is empty without blocked issues, also from an older dispatcher', () => {
    expect(blockedList(state(1), '')).toEqual({ rows: [], count: 0 });
    expect(blockedList({ ...state(1), blocked_issues: undefined }, '')).toEqual({
      rows: [],
      count: 0,
    });
  });
});
