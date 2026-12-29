import { item, state } from '../../testing/dispatcher';
import type { ReadState, ReadWorker } from '../data/read';
import { kindReasons } from '../room/kind-words';
import {
  judgmentOf,
  judgments,
  nowWords,
  type Source,
  statusOf,
} from './status';
import type { TargetCard } from './targets';

const time = Date.parse('2026-12-22T10:00:00Z');
const at = (seconds: number) => new Date(time - seconds * 1000).toISOString();
const days = (n: number) => at(n * 86_400);

const worker = (name: string, more: Partial<ReadWorker> = {}): ReadWorker => ({
  user: 'alice',
  name,
  tags: ['linux'],
  slots: 2,
  used: 0,
  free: 2,
  last_seen: at(5),
  accounts_at_limit: [],
  ...more,
});

const job = (number: number, more: Record<string, unknown> = {}) => ({
  job: `job-${number}`,
  repo: 'acme/shop',
  number,
  user: 'alice',
  role: 'implement',
  since: at(60),
  needs: ['linux'],
  reason: 'no_worker_seen',
  ...more,
});

const red = (repo: string, since: string) => ({ repo, branch: 'main', commit: 'abcdef012', since });

const missed: TargetCard = {
  id: 'target-handover-rate',
  label: 'Handover rate',
  value: '30%',
  target: 'At most 20%',
  result: 'Missed',
  severity: 'danger',
  icon: 'pi pi-times-circle',
};

const of = (more: Partial<ReadState> | null, source: Partial<Source> = {}) =>
  statusOf({
    state: more && state(1, { items: [item(1)], ...more }),
    connection: 'live',
    stale: false,
    repo: '',
    time,
    targets: [],
    reportFailed: false,
    ...source,
  });

const handedOver = { ...item(2, 'handover'), handover_since: days(1) };
const failedTask = {
  repo: 'acme/shop',
  number: 3,
  kind: 'observe',
  user: 'alice',
  step: 'failed',
  sessions_used: 1,
  flow: { name: 'observe', version: 1 },
};
const untold = {
  repo: 'acme/shop',
  pull: 90,
  text: 'A person has to resolve it.',
  code: 'forbidden' as const,
  reason: 'GitHub refuses the comment',
  since: days(1),
};
const reached = {
  day: '2026-12-22',
  time_zone: 'UTC',
  limit_usd: 20,
  spent_usd: 21,
  state: 'reached' as const,
  sessions_without_cost: 0,
  without_cost: [],
};

describe('the status', () => {
  it.each<[string, Partial<ReadState>]>([
    ['a red base', { red_bases: [red('acme/shop', days(1))] }],
    [
      'an unreadable repository',
      { unreadable_repos: [{ repo: 'acme/web', code: 'base_branch_missing', reason: 'gone', since: days(1) }] },
    ],
    [
      'a silent worker',
      { workers: [worker('mac', { last_seen: at(600) })], waiting_jobs: [job(1)] },
    ],
    ['the cost limit', { cost_limit: reached }],
  ])('is disturbed with %s', (_, more) => {
    expect(of(more).judgment).toBe('disturbed');
  });

  it.each<[string, Partial<ReadState>, TargetCard[]]>([
    ['a handover', { items: [handedOver] }, []],
    ['a failed task', { tasks: [failedTask] }, []],
    ['a release pull request nobody was told about', { untold_releases: [untold] }, []],
    ['a missed target', {}, [missed]],
    ['a pause of the instance', { pauses: [{ by: 'alice', since: days(1) }] }, []],
    ['a pause of new items', { pauses: [{ kind: 'new_items', by: 'alice', since: days(1) }] }, []],
    ['an idle instance', { idle: { since: days(1), holders: [] } }, []],
  ])('needs attention with %s', (_, more, targets) => {
    expect(of(more, { targets }).judgment).toBe('attention');
  });

  it('runs well without a reason, also with a pause of one repository', () => {
    const status = of({ pauses: [{ repo: 'acme/shop', by: 'alice', since: days(1) }] });
    expect(status).toMatchObject({ judgment: 'well', reasons: [], unread: [] });
  });

  it.each<[string, Partial<Source>, Partial<ReadState> | null]>([
    ['the state is not there', {}, null],
    ['the connection is lost', { connection: 'lost' }, {}],
    ['the state could not be read', { stale: true }, {}],
    ['a repository is not read yet', {}, { unread_repos: ['acme/web'] }],
    [
      'a repository could not be read',
      {},
      { unreadable_repos: [{ repo: 'acme/web', code: 'read_failed', reason: 'down', since: days(1) }] },
    ],
    ['the report is not there yet', { targets: null }, {}],
    ['the report could not be read', { reportFailed: true }, {}],
  ])('is unknown when %s', (_, source, more) => {
    const status = of(more, source);
    expect(status.judgment).toBe('unknown');
    expect(status.unread.length).toBeGreaterThan(0);
  });

  it('keeps a known reason when the rest could not be read, and says what could not', () => {
    const lost = of({ red_bases: [red('acme/shop', days(1))] }, { connection: 'lost' });
    expect(lost.judgment).toBe('disturbed');
    expect(lost.unread).toEqual(['The connection to the dispatcher is lost.']);
    const unread = of({ items: [handedOver] }, { reportFailed: true, targets: null });
    expect(unread.judgment).toBe('attention');
    expect(unread.unread).toEqual(['The targets could not be read.']);
  });

  it('takes a kind the app gets later as needing attention', () => {
    const rows = [
      { id: 'a', key: 'a', repo: '', number: 0, title: '', line: '', tag: 'Something new' },
    ];
    const reasons = kindReasons(rows, time);
    expect(reasons.map((r) => r.text)).toEqual(['1 of the kind “Something new”']);
    expect(judgmentOf(rows, reasons, [])).toBe('attention');
  });

  it('has a line per kind, disturbances first, with the age of the oldest and the way to it', () => {
    const status = of({
      items: [handedOver],
      red_bases: [red('acme/web', days(1)), red('acme/shop', days(2))],
      cost_limit: reached,
    });
    expect(status.reasons).toEqual([
      { id: 'Red base', text: '2 red bases, the oldest for 2 days', room: true },
      {
        id: 'Cost limit',
        text: 'The cost limit of the day is reached',
        route: ['/settings', 'cost-limit'],
        href: undefined,
      },
      {
        id: 'Handover',
        text: '1 handover, for 1 day',
        route: ['/items', 'acme', 'shop', '2'],
        href: undefined,
      },
    ]);
  });

  it('gives each missed target a line with value and target', () => {
    const met: TargetCard = { ...missed, id: 'target-lead-p85', result: 'Met' };
    expect(of({}, { targets: [met, missed] }).reasons).toEqual([
      {
        id: 'target-handover-rate',
        text: 'Target missed: Handover rate is 30%; target: at most 20%',
        target: 'target-handover-rate',
      },
    ]);
  });

  it('narrows the rows by the repository, and keeps the slots of the instance', () => {
    const more: Partial<ReadState> = {
      red_bases: [red('acme/web', days(1))],
      workers: [worker('mac', { used: 1 }), worker('server', { last_seen: at(600) })],
      waiting_jobs: [job(1, { since: at(300) }), job(2, { repo: 'acme/web', since: at(600) })],
    };
    const shop = of(more, { repo: 'acme/shop' });
    expect(shop.reasons.map((r) => r.id)).toEqual(['Silent worker']);
    expect(shop.now).toMatchObject({ waiting: 1, since: at(300), free: 1 });
    expect(of(more).now).toMatchObject({ waiting: 2, since: at(600), free: 1 });
  });

  it('counts the sessions, the jobs with those of tasks, and the slots that can be used', () => {
    const lease = {
      job: 'j',
      lease: 'l',
      repo: 'acme/shop',
      number: 1,
      user: 'alice',
      worker: 'mac',
      role: 'implement',
      since: at(60),
      expires_at: at(-60),
    };
    const now = of({
      leases: [lease],
      waiting_jobs: [job(1, { since: at(60) })],
      tasks: [
        { ...failedTask, step: 'observe', lease },
        { ...failedTask, number: 4, step: 'observe', waiting: job(4, { since: at(300) }) },
      ],
      workers: [worker('mac', { slots: 4, used: 1, limit: 2 })],
    }).now!;
    expect(nowWords(now, time)).toBe(
      '2 sessions run, 2 jobs wait, the oldest for 5 minutes, 1 slot is free.',
    );
    expect(nowWords({ running: 1, waiting: 0, free: 0 }, time)).toBe(
      '1 session runs, 0 jobs wait, 0 slots are free.',
    );
    expect(nowWords({ running: 0, waiting: 1, since: at(3600), free: 3 }, time)).toBe(
      '0 sessions run, 1 job waits, for 1 hour, 3 slots are free.',
    );
  });

  it('has a tag with a color and an icon of its own for each judgment', () => {
    expect(Object.values(judgments).map((j) => [j.value, j.severity])).toEqual([
      ['Disturbed', 'danger'],
      ['Needs attention', 'warn'],
      ['Runs well', 'success'],
      ['Unknown', 'secondary'],
    ]);
    expect(new Set(Object.values(judgments).map((j) => j.icon)).size).toBe(4);
  });
});
