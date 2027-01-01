import { item, state } from '../../testing/dispatcher';
import type { ReadRelease, ReadState, ReadTask, ReadWorker } from '../data/read';
import { needsYou } from './needs';
import { repositories } from './view';

const now = Date.parse('2026-12-22T10:00:00Z');
const at = (seconds: number) => new Date(now - seconds * 1000).toISOString();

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

const release = (number: number, more: Partial<ReadRelease> = {}): ReadRelease => ({
  repo: 'acme/shop',
  number,
  user: 'alice',
  step: 'approval',
  open: true,
  items: [],
  waiting: 'your approval',
  needs_person: true,
  ...more,
});

const task = (number: number, more: Partial<ReadTask> = {}): ReadTask => ({
  repo: 'acme/shop',
  number,
  kind: 'observe',
  user: 'alice',
  step: 'failed',
  reason: 'the session failed',
  sessions_used: 1,
  flow: { name: 'observe', version: 1 },
  ...more,
});

const limit = (stateOf: 'below' | 'near' | 'reached') => ({
  day: '2026-12-22',
  time_zone: 'Europe/Berlin',
  limit_usd: 20,
  spent_usd: 20.5,
  state: stateOf,
  sessions_without_cost: 0,
  without_cost: [],
});

const rows = (more: Partial<ReadState>, repo = '') => needsYou(state(1, more), repo, now);
const tags = (more: Partial<ReadState>, repo = '') => rows(more, repo).map((r) => r.tag);

describe('needsYou', () => {
  it('lists a handover, with the page of its item', () => {
    const [row, ...rest] = rows({
      items: [
        { ...item(1, 'handover'), handover_reason: 'Checks are red.', pull: 7 },
        { ...item(2, 'handover'), inactive: 'withdrawn' },
        item(3),
      ],
    });

    expect(rest).toEqual([]);
    expect([row.tag, row.number, row.line, row.since]).toEqual([
      'Handover',
      1,
      'Checks are red.',
      undefined,
    ]);
    expect(row.route).toEqual(['/items', 'acme', 'shop', '1']);
    expect(row.poimen).toBe('poimen://task?repo=acme/shop&issue=1&pr=7');
  });

  it('gives a release that waits for approval a button to its pull request', () => {
    const [row] = rows({ releases: [release(1, { pull: 231, run_url: 'https://run' })] });

    const url = 'https://github.com/acme/shop/pull/231';
    expect(row.href).toBe(url);
    expect(row.action).toEqual({
      kind: 'link',
      label: 'Review pull request #231',
      name: 'Review pull request #231: acme/shop on GitHub (opens in a new tab)',
      href: url,
    });
  });

  it.each([
    ['approval', 'a person: approve with partition release approve alice acme/shop 1.4.0, or merge https://github.com/acme/shop/pull/231. Items: #1.', 'The candidate waits for your approval.'],
    ['asking', 'a person: the test failed 3 times, the last one: no port; test again with partition release continue acme/shop, or end the release with partition release stop acme/shop', 'The test failed 3 times, the last one: no port.'],
    ['asking', 'a person: GitHub refuses the branch r at abc: rule; create it with git fetch origin && git push origin abc:refs/heads/r and partition opens the pull request', 'GitHub refuses the branch r at abc: rule.'],
    ['asking', 'a person: the checks of https://github.com/acme/shop/pull/9 failed; run them again on GitHub or end the release with partition release stop acme/shop', 'The checks of the release pull request failed.'],
    ['asking', 'a person: partition release continue acme/shop', 'Waits for a person.'],
    ['fixing', 'the fault issues to be merged or closed: acme/shop#4', 'Waits for the fault issues to be merged or closed: acme/shop#4.'],
    ['approval', 'a read of the pull request that works; the last one failed: timeout', 'Waits for a read of the pull request that works; the last one failed: timeout.'],
    ['asking', '', 'Waits for a person.'],
  ])('says in a sentence what a release in %s waits for: %s', (step, waiting, line) => {
    expect(rows({ releases: [release(1, { step, waiting })] })[0].line).toBe(line);
  });

  it('lists a release that needs a person, with the place on GitHub that helps', () => {
    const found = rows({
      releases: [
        release(1, { candidate: { commit: 'abc', version: '1.4.0', url: 'https://c' } }),
        release(8, { step: 'asking', pull: 12 }),
        release(2, { step: 'fixing' }),
        release(3, { step: 'asking', run_url: 'https://run' }),
        release(4, { step: 'asking', candidate: { commit: 'abc', url: 'https://c' } }),
        release(5, { step: 'asking', waiting: undefined }),
        release(6, { needs_person: undefined }),
        release(7, { open: false }),
      ],
    });

    const line = 'Waits for your approval.';
    const shop = 'https://github.com/acme/shop';
    expect(found.map((r) => [r.tag, r.title, r.line, r.href, r.action?.label])).toEqual([
      ['Release', 'Release 1.4.0', line, 'https://c', 'Open the candidate'],
      ['Release', 'Release', line, `${shop}/pull/12`, 'Open pull request #12'],
      ['Release', 'Release', line, `${shop}/issues`, 'Open the fault issues'],
      ['Release', 'Release', line, 'https://run', 'Open the run'],
      ['Release', 'Release', line, 'https://c', 'Open the candidate'],
      ['Release', 'Release', 'Waits for a person.', shop, 'Open the repository'],
    ]);
  });

  it('lists a failed deployment of an ended release, and no other one', () => {
    const releases = (['failed', 'succeeded'] as const).map((s, i) =>
      release(i + 1, {
        open: false,
        step: 'released',
        needs_person: false,
        deployment: { state: s, version: 'v1.4.0', reason: 'the command failed' },
      }),
    );
    expect(rows({ releases }).map((r) => [r.tag, r.title])).toEqual([
      ['Deployment', 'Deployment of v1.4.0'],
    ]);
  });

  it('leaves out a failed task that is overtaken, dismissed or settled', () => {
    const found = rows({
      tasks: [
        task(1, { overtaken_by: 4 }),
        task(2, { dismissed_by: 'alice' }),
        task(3, { settled: 'pull_clean' }),
        task(4),
      ],
    });

    expect(found.map((r) => r.title)).toEqual(['Task 4: observe']);
  });

  it('lists a failed task, and no other one', () => {
    const found = rows({
      tasks: [
        task(1),
        task(2, { step: 'running' }),
        task(3, { step: 'done' }),
        task(4, { step: 'dropped' }),
        task(5, { reason: undefined }),
      ],
    });

    expect(found.map((r) => [r.tag, r.title, r.number])).toEqual([
      ['Failed task', 'Task 1: observe', 0],
      ['Failed task', 'Task 5: observe', 0],
    ]);
    expect(found[0].line).toBe('the session failed');
    expect(found[1].line).toBe('No reason was recorded.');
    expect(found[0].route).toEqual(['/tasks', 'acme', 'shop', '1']);
  });

  it('lists a silent worker while a job waits that it could take', () => {
    const silentWorker = worker('mac', { last_seen: at(600) });
    const [row, ...rest] = rows({
      workers: [silentWorker, worker('server')],
      waiting_jobs: [job(1), job(2, { reason: 'no_free_slot' })],
    });

    expect(rest).toEqual([]);
    expect([row.tag, row.title, row.repo, row.since]).toEqual([
      'Silent worker',
      'alice / mac',
      '',
      at(600),
    ]);
    expect(row.line).toBe('No heartbeat, while 2 jobs wait that it could take.');
    expect(row.route).toEqual(['/settings', 'workers', 'alice', 'mac', 'schedule']);
  });

  it('counts the sessions of tasks among the jobs that wait', () => {
    const [row] = rows({
      workers: [worker('mac', { last_seen: undefined })],
      tasks: [task(1, { step: 'running', waiting: job(1) })],
    });

    expect(row.line).toBe('Never seen, while 1 job waits that it could take.');
  });

  it.each([
    ['no job waits', {}, []],
    ['the job needs a tag it lacks', {}, [job(1, { needs: ['linux', 'gpu'] })]],
    ['the job is of another user', {}, [job(1, { user: 'bob' })]],
    ['new work is paused', {}, [job(1, { reason: 'paused' })]],
    ['the cost limit is reached', {}, [job(1, { reason: 'daily_cost_limit' })]],
    ['no worker may work in the repository', {}, [job(1, { reason: 'no_worker' })]],
    ['its limit is no slot', { limit: 0 }, [job(1)]],
    ['it was seen lately', { last_seen: at(5) }, [job(1)]],
  ])('lists no silent worker when %s', (_, more, jobs) => {
    expect(
      rows({ workers: [worker('mac', { last_seen: at(600), ...more })], waiting_jobs: jobs }),
    ).toEqual([]);
  });

  it('lists a reached cost limit, with the page of the limit', () => {
    const [row] = rows({ cost_limit: limit('reached') });

    expect([row.tag, row.repo, row.route]).toEqual(['Cost limit', '', ['/settings', 'cost-limit']]);
    expect(row.line).toBe(
      'At least $20.50 of $20.00 on 12/22/2026 (Europe/Berlin). No new session starts.',
    );
    expect(rows({ cost_limit: limit('near') })).toEqual([]);
    expect(rows({ cost_limit: limit('below') })).toEqual([]);
  });

  it('lists the refused settings of a worker, with its settings', () => {
    const [row, ...rest] = rows({
      workers: [
        worker('mac', {
          refused_settings: [
            { key: 'slots', reason: 'above max_slots' },
            { key: 'root', reason: 'not set' },
          ],
        }),
        worker('server', { refused_settings: [] }),
      ],
    });

    expect(rest).toEqual([]);
    expect([row.tag, row.title, row.line]).toEqual([
      'Refused setting',
      'alice / mac',
      '`slots`: above max_slots; `root`: not set',
    ]);
    expect(row.route).toEqual(['/settings', 'workers', 'alice', 'mac', 'schedule']);
  });

  /** One of each kind, the repositories' rows in acme/app. */
  const everything: Partial<ReadState> = {
    cost_limit: limit('reached'),
    workers: [
      worker('late', { last_seen: at(300) }),
      worker('never', { last_seen: undefined }),
      worker('early', { last_seen: at(900), refused_settings: [{ key: 'k', reason: 'r' }] }),
    ],
    waiting_jobs: [job(9)],
    tasks: [task(1, { repo: 'acme/app' })],
    releases: [release(1, { repo: 'acme/app' })],
    items: [{ ...item(1, 'handover'), repo: 'acme/app' }],
  };

  it('puts handovers first, keeps the kinds together and the oldest first in each', () => {
    expect(rows(everything).map((r) => `${r.tag} ${r.title}`.trim())).toEqual([
      'Handover',
      'Release Release',
      'Failed task Task 1: observe',
      'Silent worker alice / early',
      'Silent worker alice / late',
      'Silent worker alice / never',
      'Cost limit The cost limit of the day is reached',
      'Refused setting alice / early',
    ]);
  });

  it('narrows the rows of repositories and keeps those of the instance', () => {
    const instance = [
      'Silent worker',
      'Silent worker',
      'Silent worker',
      'Cost limit',
      'Refused setting',
    ];

    expect(tags(everything, 'acme/app')).toEqual([
      'Handover',
      'Release',
      'Failed task',
      ...instance,
    ]);
    expect(tags(everything, 'acme/shop')).toEqual(instance);
  });

  it('offers the repository of a release and of a failed task to filter by', () => {
    const s = state(1, {
      releases: [release(1, { repo: 'acme/released' })],
      tasks: [task(1, { repo: 'acme/tasked' })],
    });

    expect(repositories(s, '')).toEqual(['acme/released', 'acme/tasked']);
  });

  it('lists a red base with its age, which opens the failed check, else the commit', () => {
    const red = { repo: 'acme/shop', branch: 'main', commit: 'abcdef0123456789', since: at(300) };
    const found = rows({
      red_bases: [
        { ...red, url: 'https://ci/run/1' },
        { ...red, repo: 'acme/web', since: at(60) },
      ],
    });

    expect(found.map((r) => [r.tag, r.repo, r.title, r.line, r.since, r.href])).toEqual([
      [
        'Red base',
        'acme/shop',
        'The base main is red',
        'Its checks failed at abcdef0.',
        at(300),
        'https://ci/run/1',
      ],
      [
        'Red base',
        'acme/web',
        'The base main is red',
        'Its checks failed at abcdef0.',
        at(60),
        'https://github.com/acme/web/commit/abcdef0123456789',
      ],
    ]);
    expect(found.map((r) => [r.action?.label, r.action?.kind === 'link' && r.action.href])).toEqual([
      ['Open the failed checks', 'https://ci/run/1'],
      ['Open the failed checks', 'https://github.com/acme/web/commit/abcdef0123456789'],
    ]);
    expect(tags({ red_bases: [red] }, 'acme/web')).toEqual([]);
    expect(repositories(state(1, { red_bases: [red] }), '')).toEqual(['acme/shop']);
  });

  it('lists a release pull request nobody was told about, with what the comment would have said', () => {
    const untold = {
      repo: 'acme/shop',
      pull: 90,
      text: 'A person has to resolve it.',
      code: 'forbidden' as const,
      reason: 'GitHub refuses the comment',
      since: at(300),
    };
    const found = rows({ untold_releases: [untold] });

    expect(found.map((r) => [r.tag, r.repo, r.title, r.line, r.since, r.href])).toEqual([
      [
        'Release pull request',
        'acme/shop',
        '#90 needs a person',
        'A person has to resolve it. No comment says so: GitHub refuses the comment.',
        at(300),
        'https://github.com/acme/shop/pull/90',
      ],
    ]);
    expect(tags({ untold_releases: [untold] }, 'acme/web')).toEqual([]);
    expect(repositories(state(1, { untold_releases: [untold] }), '')).toEqual(['acme/shop']);
  });
});
