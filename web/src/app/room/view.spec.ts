import { item, state } from '../../testing/dispatcher';
import { relative } from './time';
import { poimenLink, repositories, room, silent, waitReason } from './view';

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
    expect(waitReason({ reason: 'no_worker_with_tags', needs: ['macos', 'gpu'] })).toContain(
      'macos, gpu',
    );
  });

  it('shows an unknown code as it is', () => {
    expect(waitReason({ reason: 'moon_phase' })).toBe('moon_phase');
  });

  it('sorts into needs you, running and waiting, the oldest first', () => {
    const lists = room(
      state(1, {
        items: [
          { ...item(1, 'handover'), title: 'One', handover_reason: 'Checks are red.' },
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

    expect(lists.needs.map((r) => [r.number, r.title, r.line])).toEqual([
      [1, 'One', 'Checks are red.'],
    ]);
    expect(lists.running.map((r) => [r.number, r.line])).toEqual([
      [2, 'implement on mac'],
      [3, 'implement on mac'],
    ]);
    expect(lists.waiting.map((r) => [r.title, r.line])).toEqual([
      ['Four', 'Blocked by acme/shop#3.'],
    ]);
  });

  it('narrows the lists to a repository, and keeps the selected one to choose', () => {
    const s = state(1, {
      items: [item(1, 'handover'), { ...item(2, 'handover'), repo: 'acme/app' }],
    });

    expect(room(s, 'acme/app').needs.map((r) => r.number)).toEqual([2]);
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
