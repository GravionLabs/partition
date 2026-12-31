import { TestBed } from '@angular/core/testing';
import { Router } from '@angular/router';
import {
  Dispatcher,
  event,
  FakeSession,
  item,
  origin,
  state,
  totals,
} from '../../testing/dispatcher';
import { chosen, pick } from '../../testing/select';
import { App } from '../app';
import { appConfig } from '../app.config';
import { BROWSER } from '../auth/browser';
import { Session } from '../auth/session';
import { FETCH } from '../data/api';
import type { ReadState } from '../data/read';
import { Follower, pollEvery } from '../data/follower';
import { FOLDS_STORAGE, foldsKey } from './folds';
import { day, readEvery } from './today';

let dispatcher: Dispatcher;
let element: HTMLElement;
let stored: Map<string, string>;

/** Lets the answers and the stream arrive, and the page render. */
async function settle(ms = 0): Promise<void> {
  await vi.advanceTimersByTimeAsync(ms);
  TestBed.tick();
  await vi.advanceTimersByTimeAsync(0);
}

async function render(snapshot: ReadState, path = '/'): Promise<void> {
  dispatcher.snapshot = snapshot;
  TestBed.configureTestingModule({
    providers: [
      appConfig.providers,
      { provide: Session, useValue: new FakeSession() },
      { provide: FETCH, useValue: dispatcher.fetch },
      {
        provide: FOLDS_STORAGE,
        useValue: {
          getItem: (key: string) => stored.get(key) ?? null,
          setItem: (key: string, value: string) => void stored.set(key, value),
        },
      },
      {
        provide: BROWSER,
        useValue: { href: () => origin + path, assign: () => undefined },
      },
    ],
  });
  const fixture = TestBed.createComponent(App);
  element = fixture.nativeElement as HTMLElement;
  // Focus needs the element in the page.
  document.body.append(element);
  // The code of the page is loaded before the navigation ends.
  await TestBed.inject(Router).navigateByUrl(path);
  await settle(1);
}

// The state is read at this time, and it is that time.
const at = (seconds: number) =>
  new Date(Date.parse('2026-12-22T10:00:00Z') - seconds * 1000).toISOString();

const worker = (name: string, seen: number) => ({
  user: 'alice',
  name,
  tags: ['linux'],
  slots: 2,
  used: 1,
  free: 1,
  last_seen: at(seen),
  accounts_at_limit: [],
});

const job = (number: number, reason = 'no_free_slot') => ({
  job: `job-${number}`,
  repo: 'acme/shop',
  number,
  user: 'alice',
  role: 'implement',
  since: at(360),
  needs: ['linux'],
  reason,
});

const lease = (number: number) => ({
  job: `job-${number}`,
  lease: `lease-${number}`,
  repo: 'acme/shop',
  number,
  user: 'alice',
  worker: 'mac',
  role: 'review',
  since: at(240),
  expires_at: at(-600),
});

const full = () =>
  state(10, {
    // The silent one takes none of the waiting jobs, which need linux.
    workers: [worker('mac', 5), { ...worker('server', 180), tags: ['gpu'] }],
    items: [
      {
        ...item(1, 'handover'),
        title: 'Needs <img src=x>',
        handover_reason: '<b>Checks</b> red',
      },
      { ...item(2, 'review'), title: 'Runs' },
      { ...item(3), title: 'Waits' },
      { ...item(4), repo: 'acme/app', title: 'Other' },
    ],
    leases: [lease(2)],
    waiting_jobs: [job(3), { ...job(4, 'moon_phase'), repo: 'acme/app' }],
  });

/** What the page says besides the time grid, whose legend names a red base at any time. */
const text = () => {
  const page = element.querySelector('app-control-room')!.cloneNode(true) as HTMLElement;
  page.querySelector('app-activity-grid')?.remove();
  return page.textContent!.replace(/\s+/g, ' ');
};
const row = (number: number) =>
  element.querySelector<HTMLAnchorElement>(`a[data-key="acme/shop#${number}"]`)!;
const section = (name: string) =>
  element.querySelector(`section[aria-labelledby="${name}"]`)!.textContent!.replace(/\s+/g, ' ');

describe('ControlRoom', () => {
  beforeEach(() => {
    vi.useFakeTimers({ now: Date.parse('2026-12-22T10:00:00Z') });
    window.matchMedia = (query: string) =>
      ({
        matches: false,
        media: query,
        addEventListener: () => undefined,
        removeEventListener: () => undefined,
      }) as unknown as MediaQueryList;
    dispatcher = new Dispatcher();
    stored = new Map();
  });

  afterEach(() => {
    TestBed.inject(Follower).stop();
    element.remove();
    vi.useRealTimers();
    vi.unstubAllEnvs();
  });

  // The order of the page is that of the document, at any width.
  it('puts Needs you above the time grid of yesterday and today, and reads that every minute', async () => {
    await render(full());
    const page = element.querySelector('app-control-room')!;
    const grid = page.querySelector('app-activity-grid')!;
    expect(page.querySelector('.needs')!.compareDocumentPosition(grid)).toBe(
      Node.DOCUMENT_POSITION_FOLLOWING,
    );
    const reads = () => dispatcher.requests.filter((r) => r.url.pathname === '/v1/activity');
    const first = reads()[0].url;
    expect([first.searchParams.get('since'), first.searchParams.get('until')]).toEqual([
      day(Date.now() - 24 * 3_600_000).since,
      day(Date.now()).until,
    ]);
    const before = reads().length;
    await settle(readEvery);
    expect(reads().length).toBe(before + 1);
  });

  it('keeps the page usable when the time grid cannot be read', async () => {
    dispatcher.activity.first.push(new Error('no connection'));
    await render(full());
    expect(element.querySelector('app-activity-grid')!.textContent).toContain(
      'The time grid could not be read.',
    );
    expect(row(1)).not.toBeNull();
  });

  it('shows a reason in plain words, with code between backticks and HTML as text', async () => {
    await render(
      state(10, {
        items: [
          {
            ...item(1, 'handover'),
            handover_reason: 'the merge was refused: workflow_files: `ci.yml` <b>x</b>',
          },
          {
            ...item(2, 'handover'),
            handover_reason: 'the merge was refused: moon_phase',
          },
        ],
      }),
    );

    expect(section('needs')).toContain(
      'only a person may merge a change to workflow files: ci.yml <b>x</b>',
    );
    expect(section('needs')).toContain('the merge was refused: moon_phase');
    expect(row(1).querySelector('code')!.textContent).toBe('ci.yml');
    expect(row(1).querySelector('b')).toBeNull();
  });

  it('shows the sentence of the code of a handover, with the recorded reason behind "more"', async () => {
    await render(
      state(10, {
        items: [
          {
            ...item(1, 'handover'),
            handover_code: 'checks_timeout',
            handover_reason: 'the checks of `abc` did not finish within 60 minutes <b>x</b>',
          },
          { ...item(2, 'handover'), handover_code: 'moon_phase', handover_reason: 'Unknown one.' },
          { ...item(3, 'handover'), handover_reason: 'Before there were codes.' },
        ],
      }),
    );

    expect(row(1).textContent).toContain('The checks did not finish in time.');
    expect(row(1).textContent).not.toContain('within 60 minutes');
    const more = element.querySelector<HTMLDetailsElement>(
      'app-more[data-key="acme/shop#1 more"] details',
    )!;
    // Not in the link of the row, so that it can be opened by itself.
    expect(more.closest('a')).toBeNull();
    expect(more.open).toBe(false);
    const summary = more.querySelector('summary')!;
    expect(summary.textContent).toBe('more');
    expect(summary.getAttribute('aria-label')).toBe('more about acme/shop #1');
    expect(more.querySelector('p')!.textContent).toContain('within 60 minutes <b>x</b>');
    expect(more.querySelector('code')!.textContent).toBe('abc');
    expect(more.querySelector('b')).toBeNull();
    // A click, which a tap and Enter or Space on the focused summary are, opens it.
    summary.click();
    expect(more.open).toBe(true);
    summary.focus();
    expect(document.activeElement).toBe(summary);

    expect(row(2).textContent).toContain('Unknown one.');
    expect(row(3).textContent).toContain('Before there were codes.');
    expect(element.querySelectorAll('app-more')).toHaveLength(1);
  });

  it('shows since when an item needs you, the oldest first', async () => {
    await render(
      state(10, {
        items: [
          { ...item(1, 'handover'), handover_since: '2026-12-22T09:55:00Z' },
          { ...item(2, 'handover'), handover_since: '2026-12-22T07:00:00Z' },
        ],
      }),
    );

    const rows = element.querySelectorAll(
      'section[aria-labelledby="needs"] li > a[data-key]:not(.poimen)',
    );
    expect([...rows].map((a) => a.getAttribute('data-key'))).toEqual(['acme/shop#2', 'acme/shop#1']);
    const age = row(2).querySelector('app-ago time')!;
    expect(age.getAttribute('datetime')).toBe('2026-12-22T07:00:00Z');
    expect(age.querySelector('[aria-hidden="true"]')!.textContent).toBe('3 h ago');
    expect(age.querySelector('.read')!.textContent).toContain('3 h ago, 12/22/2026');
  });

  it('opens a handed-over item in poimen from its row, without writing anything', async () => {
    const snapshot = full();
    snapshot.items[0] = { ...snapshot.items[0], pull: 7 };
    snapshot.items.push(
      { ...item(5, 'handover'), inactive: 'withdrawn' },
      { ...item(6, 'handover'), title: 'No pull request' },
    );
    await render(snapshot);

    const links = [...element.querySelectorAll<HTMLAnchorElement>('a[href^="poimen:"]')];
    expect(links.map((a) => [a.getAttribute('href'), a.getAttribute('aria-label')])).toEqual([
      ['poimen://task?repo=acme/shop&issue=1&pr=7', 'Open in poimen: acme/shop #1'],
      ['poimen://task?repo=acme/shop&issue=6', 'Open in poimen: acme/shop #6'],
    ]);
    expect(links.every((a) => a.closest('section[aria-labelledby="needs"]'))).toBe(true);
    // A link of its own beside the row, not inside it.
    expect(element.querySelector('a a')).toBeNull();
    links[0].focus();
    expect(document.activeElement).toBe(links[0]);
    const before = dispatcher.requests.length;
    // jsdom cannot follow the link; the browser would hand it to the system.
    links[0].addEventListener('click', (e) => e.preventDefault());
    links[0].click();
    await settle();
    expect(dispatcher.requests.length).toBe(before);
  });

  it('offers in a row of "Needs you" the step of its handover code', async () => {
    dispatcher.me = { user: 'alice', roles: ['operator'] };
    const handed = (number: number, handover_code: string) => ({
      ...item(number, 'handover'),
      handover_code,
      can_give_back: true,
    });
    await render(
      state(10, {
        items: [
          { ...handed(1, 'person_merges'), pull: 7 },
          handed(2, 'checks_timeout'),
          handed(3, 'budget_used'),
          handed(4, 'pull_closed'),
          handed(5, 'taken_over'),
          handed(6, 'no_prompt'),
        ],
      }),
    );

    const of = (number: number) => row(number).closest('li')!;
    const offered = (number: number) => {
      const a = of(number).querySelector('.action a');
      return a && [a.textContent!.trim(), a.getAttribute('href'), a.getAttribute('aria-label')];
    };
    expect(offered(1)).toEqual([
      'Review and merge #7',
      'https://github.com/acme/shop/pull/7',
      'Review and merge #7: acme/shop on GitHub (opens in a new tab)',
    ]);
    expect(offered(2)![1]).toBe('https://github.com/acme/shop/issues/2');
    expect(offered(3)).toEqual([
      'Read the last findings',
      '/items/acme/shop/3#last-review',
      'Read the last findings: acme/shop #3',
    ]);
    expect(offered(4)).toBeNull();
    const giveBack = (number: number) => of(number).querySelector('.give-back button')!;
    expect(giveBack(4).classList).not.toContain('hx-button-secondary');
    expect(giveBack(1).classList).toContain('hx-button-secondary');
    expect(offered(5)![0]).toBe('Open in poimen');
    expect(of(5).querySelectorAll('a[href^="poimen:"]').length).toBe(1);
    expect(offered(6)).toBeNull();
    // The other actions stay beside it.
    for (const number of [1, 3, 6]) {
      expect(of(number).querySelector('a.poimen')).not.toBeNull();
      expect(giveBack(number)).not.toBeNull();
    }
  });

  it('shows needs you, running, next, blocked and workers, in this order', async () => {
    await render(full());

    const headings = [...element.querySelectorAll('app-control-room h2')].map((h) =>
      h.textContent!.replace(/\s+/g, ' ').trim(),
    );
    expect(headings).toEqual(['Needs you 1 1 handover', 'Time grid', 'Running 1', 'Next 2', 'Blocked 0', 'Workers 2', 'Today']);
    expect(section('needs')).toContain('<b>Checks</b> red');
    expect(section('running')).toContain('Review');
    expect(section('running')).toContain('on mac');
    expect(section('running')).not.toContain('review on mac');
    expect(section('running')).toContain('4 min ago');
    expect(section('next')).toContain('No suitable worker has a free slot.');
    expect(section('next')).toContain('moon_phase');
    expect(section('next')).not.toContain('implement:');
    expect(row(2).getAttribute('href')).toBe('/items/acme/shop/2');
  });

  // On the tint of the area the muted color is below 4.5:1 in dark.
  it('writes secondary text in needs you in the text color', async () => {
    await render(full());

    // jsdom resolves no custom property, so the rule itself is read.
    const rule = [...document.querySelectorAll('style')]
      .map((style) => style.textContent ?? '')
      .join('')
      .match(/\.needs\[[^\]]*\]\s*\{[^}]*\}/)?.[0];
    expect(rule).toContain('--h-text-muted-color: var(--h-text-color)');
  });

  it('tags every row under Running and Next with its step, before the priority', async () => {
    const s = full();
    s.items[2] = { ...s.items[2], priority: 'high' } as never;
    s.items.push({ ...item(5, 'merge'), title: 'Merges' });
    await render(s);

    const rows = [
      ...element.querySelectorAll(
        'section[aria-labelledby="running"] li, section[aria-labelledby="next"] li',
      ),
    ];
    expect(rows.map((li) => li.querySelectorAll('hx-tag.step').length)).toEqual([1, 1, 1, 1]);
    const tag = (number: number) => row(number).querySelector('hx-tag.step')!;
    expect(tag(2).textContent!.trim()).toBe('Review');
    // Under Running the tag has the circle and the color info, and the row says that it runs.
    expect(tag(2).querySelector('.hx-tag-icon')!.className.split(' ')).toEqual(expect.arrayContaining(['pi-spinner', 'pi-spin']));
    expect(tag(2).className).toContain('info');
    expect(row(2).querySelector('.told')!.textContent!.trim()).toBe('Running.');
    expect(tag(5).textContent!.trim()).toBe('Merge');
    expect(tag(5).className).toContain('secondary');
    expect(tag(5).querySelector('.hx-tag-icon')!.className).toContain('pi-code-branch');
    // Nothing under Next or Needs you moves or says that it runs.
    const still = element.querySelectorAll(
      'section[aria-labelledby="next"], section[aria-labelledby="needs"]',
    );
    expect([...still].flatMap((s) => [...s.querySelectorAll('.pi-spin, .told')])).toEqual([]);
    // The mark of the priority stands beside the title.
    expect(row(3).querySelector('.main app-priority-mark')).not.toBeNull();
    expect(section('next')).toContain('Waits for the merge.');
    expect(section('next')).toContain('Next 3');
    // What needs a person has no tag of the step.
    expect(element.querySelector('section[aria-labelledby="needs"] hx-tag.step')).toBeNull();
  });

  it('shows the place of a waiting job that has one', async () => {
    const s = full();
    s.waiting_jobs[0].place = 2;
    await render(s);

    expect(row(3).querySelector('.line')!.textContent!.replace(/\s+/g, ' ').trim()).toMatch(
      /^Place 2 · No suitable/,
    );
    expect(section('next')).not.toContain('Place 1');
  });

  it('closes and opens a list, and keeps that for the next visit', async () => {
    stored.set(foldsKey, '["running"]');
    await render(full());
    const button = (name: string) => element.querySelector<HTMLButtonElement>(`#${name} button`)!;
    const hidden = (name: string) => element.querySelector<HTMLElement>(`#${name}-list`)!.hidden;

    expect(['needs', 'running', 'next'].map(hidden)).toEqual([false, true, false]);
    expect(button('running').getAttribute('aria-expanded')).toBe('false');

    button('needs').click();
    button('running').click();
    await settle();
    expect(['needs', 'running', 'next'].map(hidden)).toEqual([true, false, false]);
    // The number stays in view.
    expect(button('needs').textContent).toContain('1');
    expect(stored.get(foldsKey)).toBe('["needs"]');
  });

  const blockedIssue = (number: number, blockers: number[], repo = 'acme/shop') => ({
    repo,
    number,
    title: `Held ${number}`,
    user: 'alice',
    blockers: blockers.map((b) => `acme/shop#${b}`),
    read_at: at(0),
  });

  it('lists the blocked issues below what holds them up, told also to a screen reader', async () => {
    const s = full();
    s.blocked_issues = [blockedIssue(5, [2]), blockedIssue(6, [5, 3])];
    await render(s);

    expect(section('blocked')).toContain('Blocked 2');
    const list = element.querySelector('#blocked-list hx-list[aria-label="Blocked"]')!;
    const rows = [...list.querySelectorAll('li')];
    expect(rows.map((li) => li.getAttribute('aria-level'))).toEqual(['1', '2', '3', '1']);
    expect(rows[0].textContent).toContain('Holds up 2 · running');
    // The head runs, and its tag of the step stays as it is here.
    const tag = rows[0].querySelector('hx-tag.step')!;
    expect(tag.className).toContain('secondary');
    expect(tag.querySelector('.hx-tag-icon')!.classList).toContain('pi-eye');
    expect(list.querySelector('.pi-spin')).toBeNull();
    expect(rows[1].querySelector('.told')!.textContent).toBe('Waits for #2.');
    expect(rows[2].querySelector('.told')!.textContent).toBe('Waits for #5.');
    expect(rows[2].querySelector('app-waits-for')!.textContent!.replace(/\s+/g, ' ').trim()).toBe(
      'also waits for #3.',
    );
    expect(rows[1].querySelector('app-priority')).not.toBeNull();
    expect(rows[0].querySelector('app-priority')).toBeNull();
    // One of them is reached with Tab.
    const links = [...list.querySelectorAll<HTMLAnchorElement>('li > a.hx-list-row')];
    expect(links.map((a) => a.tabIndex)).toEqual([0, -1, -1, -1]);
  });

  it('names the repository of a blocker outside the one of the filter', async () => {
    const s = full();
    s.blocked_issues = [blockedIssue(5, [3], 'acme/app')];
    await render(s, '/?repo=acme%2Fapp');

    expect(section('blocked')).toContain('Blocked 1');
    expect(element.querySelector('#blocked-list app-rows')!.classList).toContain('repos');
  });

  it('names no repository under Blocked while there is one', async () => {
    const s = state(10, { items: [item(1)], blocked_issues: [blockedIssue(5, [1])] });
    await render(s);

    expect(element.querySelector('#blocked-list app-rows')!.classList).not.toContain('repos');
  });

  it('folds Next and Blocked for who had Waiting folded, each on its own', async () => {
    stored.set(foldsKey, '["waiting"]');
    await render(full());
    const hidden = (name: string) => element.querySelector<HTMLElement>(`#${name}-list`)!.hidden;

    expect(['next', 'blocked'].map(hidden)).toEqual([true, true]);

    element.querySelector<HTMLButtonElement>('#blocked button')!.click();
    await settle();
    expect(['next', 'blocked'].map(hidden)).toEqual([true, false]);
    expect(stored.get(foldsKey)).toBe('["next"]');
  });

  it('does not ask for a person when the issue is closed', async () => {
    await render(state(1, { items: [{ ...item(1, 'handover'), inactive: 'withdrawn' }] }));

    expect(section('needs')).toContain('Nothing needs you.');
  });

  it('shows text of others as text, never as markup', async () => {
    await render(full());

    expect(text()).toContain('Needs <img src=x>');
    expect(element.querySelector('app-control-room img')).toBeNull();
    expect(element.querySelector('app-control-room b')).toBeNull();
  });

  it('shows the workers and marks a silent one', async () => {
    const s = full();
    s.workers[1].accounts_at_limit = [
      { harness: 'claude', account: 'main', resets_at: at(-7200) } as never,
    ];
    await render(s);

    const [mac, server] = [...element.querySelectorAll('app-workers li')].map((li) =>
      li.textContent!.replace(/\s+/g, ' '),
    );
    expect(mac).toContain('1 of 2 slots in use');
    // Tags are left out, and a live worker says no heartbeat.
    expect(mac).not.toContain('linux');
    expect(mac).not.toContain('heartbeat');
    const tags = [...element.querySelectorAll('app-workers li hx-tag')];
    expect(tags.map((t) => t.textContent!.trim())).toEqual(['Live', 'Silent']);
    expect(tags.map((t) => t.querySelector('.hx-tag-icon')!.className)).toEqual([
      expect.stringContaining('pi-circle-fill'),
      expect.stringContaining('pi-exclamation-triangle'),
    ]);
    expect(server).toContain('Last heartbeat 3 min ago');
    expect(server).toContain('claude account main , resets in 2 h');
  });

  it('tags the row and the card of a job that waits for the pause', async () => {
    await render(
      state(1, {
        items: [item(3), item(4)],
        waiting_jobs: [job(3, 'paused'), job(4)],
      }),
    );

    const tags = (number: number) => [...row(number).querySelectorAll('hx-tag.paused')];
    expect(tags(3).map((t) => t.textContent!.trim())).toEqual(['Paused']);
    expect(tags(3)[0].querySelector('.hx-tag-icon')!.className).toContain('pi-pause');
    expect(tags(4)).toEqual([]);

    await TestBed.inject(Router).navigateByUrl('/board');
    await settle();
    const card = (number: number) =>
      element.querySelector(`app-board a[data-key="acme/shop#${number}"]`)!;
    expect(card(3).querySelector('hx-tag.state')!.textContent!.trim()).toBe('Paused');
    expect(card(4).querySelector('hx-tag.state')!.textContent!.trim()).toBe('Waiting');
  });

  it('gives the exact time on hover and to screen readers', async () => {
    await render(full());

    const time = row(2).querySelector('time')!;
    expect(time.title).toContain('2026');
    expect(time.querySelector('.read')!.textContent).toContain(time.title);
    expect(time.querySelector('[aria-hidden]')!.textContent).toBe('4 min ago');
  });

  it('says with the empty state that a list is empty', async () => {
    await render(state(1, { items: [item(1, 'merged')] }));

    expect(section('needs')).toContain('Nothing needs you.');
    expect(section('running')).toContain('Nothing is running.');
    expect(section('next')).toContain('Nothing is next.');
    expect(text()).toContain('No worker.');
    const empty = [...element.querySelectorAll('app-control-room hx-empty-state')];
    expect(empty.map((e) => e.textContent!.trim())).toEqual([
      'Nothing needs you.',
      'Nothing is running.',
      'Nothing is next.',
      'Nothing is blocked.',
      'No worker.',
    ]);
    expect(element.querySelector('app-rows ul')).toBeNull();
  });

  it('says the heartbeat of a worker that is not live, and an account at its limit', async () => {
    const limited = { harness: 'claude', account: 'main' } as never;
    await render(
      state(10, {
        items: [item(1, 'merged')],
        workers: [
          { ...worker('full', 5), accounts_at_limit: [limited] },
          { ...worker('twin', 5), user: 'alice' },
          { ...worker('twin', 5), user: 'bob' },
          { ...worker('new', 5), last_seen: undefined },
        ],
      }),
    );

    const of = [...element.querySelectorAll('app-workers li')].map((li) =>
      li.textContent!.replace(/\s+/g, ' '),
    );
    expect(of[0]).toContain('Last heartbeat');
    expect(of[0]).toContain('At its limit: claude account main');
    // Only workers of one name say their user.
    expect(of[0]).not.toContain('User');
    expect(of[1]).toContain('User alice');
    expect(of[2]).toContain('User bob');
    expect(of[1]).not.toContain('heartbeat');
    expect(of[3]).toContain('Never seen');
  });

  it('has a column for the repository only while more than one is shown', async () => {
    await render(full());
    const repos = () => [...element.querySelectorAll('app-rows .repo')].map((r) => r.textContent);
    const host = () => element.querySelector('#next-list app-rows')!;

    expect(repos().length).toBeGreaterThan(0);
    expect(host().classList).toContain('repos');

    await pick('repo', 'acme/shop', settle);
    expect(repos()).toEqual([]);
    expect(host().classList).not.toContain('repos');
  });

  it('names the whole repository in the title and in the text, cut into owner and name', async () => {
    const long = 'GravionLabs/delivery-sandbox';
    const state = full();
    state.items[2] = { ...state.items[2], repo: long };
    await render(state);
    const name = element.querySelector(`a[data-key="${long}#3"] .repo`)!;

    expect(name.getAttribute('title')).toBe(long);
    expect(name.textContent).toBe(long);
    expect(name.querySelector('.owner')!.textContent).toBe('GravionLabs');
    expect(name.querySelector('.name')!.textContent).toBe('/delivery-sandbox');
  });

  it('has lines under Running, Next and Blocked, and the full title for the pointer', async () => {
    await render(full());

    const lines = [...element.querySelectorAll('app-rows.lines')].map((r) =>
      r.closest('section')!.getAttribute('aria-labelledby'),
    );
    expect(lines).toEqual(['running', 'next', 'blocked']);
    // Only the reason an item waits has a line of its own.
    expect(
      [...element.querySelectorAll('app-rows.reason-below')].map((r) =>
        r.closest('section')!.getAttribute('aria-labelledby'),
      ),
    ).toEqual(['next']);
    expect(row(2).querySelector('strong')!.title).toBe('Runs');
    expect(row(2).querySelector('.line')!.getAttribute('title')).toBe('on mac');
  });

  const heading = () => element.querySelector('#needs')!.textContent!.replace(/\s+/g, ' ').trim();

  it('names in the heading of "Needs you" the kinds and since when the oldest waits', async () => {
    await render(
      state(10, {
        items: [
          { ...item(1, 'handover'), handover_since: '2026-12-22T09:00:00Z' },
          { ...item(2, 'handover'), handover_since: '2026-12-22T08:00:00Z' },
        ],
        red_bases: [{ repo: 'acme/shop', branch: 'main', commit: 'abcdef012', since: at(60) }],
      }),
    );
    const words = 'Needs you 3 1 red base, for 1 minute · 2 handovers, the oldest for 2 hours';
    expect(heading()).toBe(words);

    element.querySelector<HTMLButtonElement>('#needs button')!.click();
    await settle();
    expect(element.querySelector<HTMLElement>('#needs-list')!.hidden).toBe(true);
    expect(heading()).toBe(words);
  });

  it('opens a folded "Needs you" for a new row, not for those of the load', async () => {
    stored.set(foldsKey, '["needs"]');
    await render(state(10, { items: [item(1, 'handover'), item(2)] }));
    const hidden = () => element.querySelector<HTMLElement>('#needs-list')!.hidden;
    const next = async (items: ReadState['items']) => {
      dispatcher.snapshot = state(10, { items });
      await settle(pollEvery);
    };
    expect(hidden()).toBe(true);

    await next([item(1, 'handover'), item(2)]);
    expect(hidden()).toBe(true);

    await next([item(1, 'handover'), item(2, 'handover')]);
    expect(hidden()).toBe(false);
    expect(stored.get(foldsKey)).toBe('[]');

    element.querySelector<HTMLButtonElement>('#needs button')!.click();
    await next([item(1, 'handover'), item(2, 'handover')]);
    expect(hidden()).toBe(true);
  });

  it('lists the rows in the list of the library, one of them reached with Tab', async () => {
    await render(full());

    const list = element.querySelector('app-rows hx-list[aria-label="Next"]')!;
    const rows = [...list.querySelectorAll<HTMLAnchorElement>('li > a.hx-list-row')];
    expect(rows).toHaveLength(2);
    expect(rows.map((r) => r.tabIndex)).toEqual([0, -1]);
    rows[0].focus();
    rows[0].dispatchEvent(
      new KeyboardEvent('keydown', { key: 'ArrowDown', keyCode: 40, bubbles: true }),
    );
    await settle();
    expect(document.activeElement).toBe(rows[1]);
  });

  it('filters by repository, and keeps the filter in the address', async () => {
    await render(full(), '/?repo=acme%2Fapp');

    expect(chosen('repo')).toBe('acme/app');
    expect(section('next')).toContain('Other');
    expect(section('next')).not.toContain('Waits');
    expect(section('needs')).toContain('Nothing needs you.');

    await pick('repo', 'acme/shop', settle);
    expect(TestBed.inject(Router).url).toBe('/?repo=acme%2Fshop');
    expect(section('next')).toContain('Waits');

    await pick('repo', 'All repositories', settle);
    expect(TestBed.inject(Router).url).toBe('/');
  });

  it('shows an event at once, and what is no event with the next read', async () => {
    await render(full());

    dispatcher.stream.send(
      event(11, 'job.leased', { job: 3, lease: 9, worker: 'mac', expires_at: at(-600) }, 3),
    );
    await settle();
    expect(section('running')).toContain('Waits');

    // A heartbeat and a changed reason are no events.
    const next = full();
    next.position = 11;
    next.workers = [worker('mac', 5), worker('server', 0)];
    next.waiting_jobs = [job(3, 'no_worker')];
    dispatcher.snapshot = next;
    expect(section('next')).not.toContain('No worker may work');
    await settle(pollEvery);
    expect(section('next')).toContain('No worker may work in this repository.');
    expect(element.querySelector('app-workers')!.textContent).not.toContain('Silent');
  });

  it.each(['merged', 'closed'])(
    'takes a handover out of "Needs you" and its count when it is %s, without a new read',
    async (step) => {
      await render(full());
      expect(row(1)).not.toBeNull();
      expect(section('needs')).toContain('Needs you 1');
      const before = dispatcher.stateReads;

      dispatcher.stream.send(event(11, 'item.step_changed', { from: 'handover', to: step }, 1));
      await settle();

      expect(row(1)).toBeNull();
      expect(section('needs')).toContain('Needs you 0');
      expect(document.title).toBe('Control room');
      expect(dispatcher.stateReads).toBe(before);
    },
  );

  it('keeps the focus on its item among 200 while the lists change', async () => {
    const numbers = Array.from({ length: 200 }, (_, i) => i + 1);
    const many = state(10, {
      workers: [worker('mac', 5)],
      items: numbers.map((n) => ({ ...item(n), title: `Item ${n}` })),
      waiting_jobs: numbers.map((n) => job(n)),
    });
    await render(many);
    expect(element.querySelectorAll('app-rows a').length).toBe(200);

    const focused = row(150);
    focused.focus();
    // Another row leaves the list: the element stays.
    dispatcher.stream.send(event(11, 'job.dropped', { job: 1 }, 1));
    dispatcher.snapshot = {
      ...many,
      position: 11,
      items: many.items.slice(1),
      waiting_jobs: many.waiting_jobs.slice(1),
    };
    await settle(1);
    expect(element.querySelectorAll('app-rows a').length).toBe(199);
    expect(document.activeElement).toBe(focused);

    // The item of the focus moves to another list: the focus goes with it.
    dispatcher.stream.send(
      event(12, 'job.leased', { job: 150, lease: 7, worker: 'mac', expires_at: at(-600) }, 150),
    );
    await settle();
    expect(row(150).closest('section')!.getAttribute('aria-labelledby')).toBe('running');
    expect(document.activeElement).toBe(row(150));
  });

  it('does not take the focus back after the person left the row', async () => {
    await render(full());
    row(3).focus();

    document.body.dispatchEvent(new Event('pointerdown', { bubbles: true }));
    row(3).blur();
    dispatcher.stream.send(event(11, 'job.dropped', { job: 2 }, 2));
    await settle();

    expect(document.activeElement).toBe(document.body);
  });

  const idleSection = () => element.querySelector('section[aria-labelledby="idle"]');

  it('says since when the instance is idle and what holds up the most', async () => {
    await render(
      state(10, {
        items: [item(1, 'handover')],
        idle: {
          since: '2026-12-22T09:00:00Z',
          holders: [
            { repo: 'acme/shop', number: 7, title: 'Pay by card', reason: 'not_released', holds: 3 },
            { repo: 'acme/shop', number: 1, reason: 'handed_over', holds: 1 },
            { repo: 'acme/shop', number: 8, reason: 'merged_open', holds: 0 },
          ],
        },
      }),
    );

    const section = idleSection()!;
    expect(section.querySelector('h2')!.textContent).toContain('since');
    expect(section.querySelector('time')!.getAttribute('datetime')).toBe('2026-12-22T09:00:00Z');
    const rows = [...section.querySelectorAll<HTMLAnchorElement>('li > a')];
    expect(rows.map((a) => a.textContent!.replace(/\s+/g, ' ').trim())).toEqual([
      expect.stringContaining('Not released · holds up 3 issues'),
      expect.stringContaining('Handed over · holds up 1 issue'),
      expect.stringContaining('Merged but still open'),
    ]);
    expect(rows[0].textContent).toContain('Pay by card');
    expect(rows[0].getAttribute('href')).toBe('https://github.com/acme/shop/issues/7');
    expect(rows[1].getAttribute('href')).toBe('/items/acme/shop/1');
  });

  it('says nothing of idle while the instance is not', async () => {
    await render(state(10, { items: [item(1, 'handover')] }));

    expect(idleSection()).toBeNull();
  });

  const needsRows = () => [
    ...element.querySelectorAll<HTMLAnchorElement>('section[aria-labelledby="needs"] li > a:not(.poimen)'),
  ];
  const instance = () => ({
    workers: [
      {
        ...worker('mac', 600),
        refused_settings: [{ key: 'slots', reason: 'above max_slots' }],
      },
    ],
    waiting_jobs: [job(3, 'no_worker_seen')],
    cost_limit: {
      day: '2026-12-22',
      time_zone: 'UTC',
      limit_usd: 20,
      spent_usd: 21,
      state: 'reached' as const,
      sessions_without_cost: 0,
      without_cost: [],
    },
  });

  it('names the kind of each row as text and links to the place that helps', async () => {
    await render(
      state(10, {
        ...instance(),
        items: [item(1, 'handover')],
        releases: [
          {
            repo: 'acme/shop',
            number: 1,
            user: 'alice',
            step: 'approval',
            open: true,
            items: [],
            waiting: 'your approval',
            needs_person: true,
          },
        ],
        tasks: [
          {
            repo: 'acme/shop',
            number: 2,
            kind: 'observe',
            user: 'alice',
            step: 'failed',
            sessions_used: 1,
            flow: { name: 'observe', version: 1 },
          },
        ],
      }),
    );

    expect(
      needsRows().map((a) => [
        a.querySelector('hx-tag')!.textContent!.trim(),
        a.getAttribute('href'),
      ]),
    ).toEqual([
      ['Handover', '/items/acme/shop/1'],
      ['Release', 'https://github.com/acme/shop'],
      ['Failed task', '/tasks/acme/shop/2'],
      ['Silent worker', '/settings/workers/alice/mac/schedule'],
      ['Cost limit', '/settings/cost-limit'],
      ['Refused setting', '/settings/workers/alice/mac/schedule'],
    ]);
    expect(section('needs')).toContain('Needs you 6');
    // A row of the instance has neither a number nor a repository.
    expect(needsRows()[4].querySelector('.number')!.textContent).toBe('');
  });

  it('has a button in the row of every kind under "Needs you"', async () => {
    const since = '2026-12-22T09:00:00Z';
    await render(
      state(10, {
        ...instance(),
        // A handover whose code has no step, which only reads.
        items: [{ ...item(1, 'handover'), handover_code: 'state_unreadable' }],
        releases: [
          {
            repo: 'acme/shop',
            number: 1,
            user: 'alice',
            step: 'approval',
            open: true,
            items: [],
            pull: 5,
            needs_person: true,
          },
        ],
        untold_releases: [
          { repo: 'acme/shop', pull: 6, text: 't', code: 'forbidden', reason: 'r', since },
        ],
        red_bases: [{ repo: 'acme/shop', branch: 'main', commit: 'abc', since }],
        unreadable_repos: [{ repo: 'acme/web', code: 'not_reachable', reason: 'r', since }],
        tasks: [
          {
            repo: 'acme/shop',
            number: 2,
            kind: 'observe',
            user: 'alice',
            step: 'failed',
            sessions_used: 1,
            flow: { name: 'observe', version: 1 },
          },
        ],
      }),
    );

    const found = [...element.querySelectorAll('section[aria-labelledby="needs"] li')];
    const kinds = found.map((li) => li.querySelector('hx-tag.kind')!.textContent!.trim());
    expect(kinds).toEqual([
      'Handover',
      'Release',
      'Release pull request',
      'Red base',
      'Unreadable repository',
      'Failed task',
      'Silent worker',
      'Cost limit',
      'Refused setting',
    ]);
    expect(found.filter((li) => !li.querySelector('.solve [hx-button]'))).toEqual([]);
  });

  it('shows the rows of the instance also when nothing else is there', async () => {
    await render(state(1, { cost_limit: instance().cost_limit }));

    expect(element.querySelector('app-checklist')).not.toBeNull();
    expect(section('needs')).toContain('The cost limit of the day is reached');
  });

  it('has the number of what waits in the title of the tab, as the list shows it', async () => {
    await render(full(), '/?repo=acme%2Fapp');
    expect(document.title).toBe('Control room');

    await pick('repo', 'All repositories', settle);
    expect(document.title).toBe('(1) Control room');

    // On another page too.
    await TestBed.inject(Router).navigateByUrl('/board');
    await settle();
    expect(document.title).toBe('(1) Board');
  });

  it('counts a worker that falls silent without a new state', async () => {
    await render(state(1, { workers: [worker('mac', 100)], waiting_jobs: [job(3)] }));
    expect(document.title).toBe('Control room');

    dispatcher.snapshot = { ...dispatcher.snapshot, read_at: at(-30) };
    await settle(30_000);
    expect(document.title).toBe('(1) Control room');
    expect(section('needs')).toContain('Silent worker');
  });

  it('says which repositories were not read yet', async () => {
    await render(state(1, { items: [item(1)], unread_repos: ['acme/app'] }));

    expect(section('next')).toContain('unknown: acme/app.');
  });

  const today = () => element.querySelector('app-today')!.textContent!.replace(/\s+/g, ' ').trim();
  /** The lines of the figures, each as "name: value". */
  const figures = () =>
    [...element.querySelectorAll('app-today > dl > dt')].map(
      (dt) => `${dt.textContent!.trim()}: ${dt.nextElementSibling!.textContent!.trim()}`,
    );
  const asked = () => dispatcher.requests.filter((r) => r.url.pathname === '/v1/totals');

  it('says for how many sessions the cost is known only when it is not for all', async () => {
    dispatcher.figures = totals({ cost: { usd: 9.1, sessions: 34, sessions_with_cost: 34 } });
    await render(full());

    const figures = element.querySelector('app-today dl')!.textContent!.replace(/\s+/g, ' ');
    expect(figures).toContain('Cost $9.10');
    expect(figures).not.toContain('known for');
    expect(element.querySelector('app-today [aria-label="About known cost"]')).not.toBeNull();
  });

  it('shows the figures of the day of the browser', async () => {
    dispatcher.figures = totals({
      merged: 12,
      merged_by_hand: 2,
      handovers: 1,
      median_lead_seconds: 1200,
      median_waited_for_start_seconds: 300,
      median_start_to_merged_seconds: 840,
      cost: { usd: 9.1, sessions: 34, sessions_with_cost: 30 },
    });
    await render(full());

    expect(figures()).toEqual([
      'Merged: 12',
      'Merged by hand: 2',
      'Handed over: 1',
      'Lead time: 20 min',
      'Wait time: 5 min',
      'Delivery time: 14 min',
      'Cost, known for 30 of 34 sessions: $9.10',
    ]);
    expect(today()).toContain('Figures from now');
    const query = asked()[0].url.searchParams;
    expect(query.get('since')).toBe(new Date(2026, 11, 22).toISOString());
    expect(query.get('until')).toBe(new Date(2026, 11, 23).toISOString());
    expect(query.has('repo')).toBe(false);
    expect(day(Date.now())).toEqual({
      since: query.get('since'),
      until: query.get('until'),
    });
  });

  it('names both time zones when the cost limit counts its day in another one', async () => {
    vi.stubEnv('TZ', 'Europe/Berlin');
    const limit = (time_zone: string) => ({
      ...full(),
      cost_limit: {
        day: '2026-12-22',
        time_zone,
        limit_usd: 10,
        spent_usd: 0,
        state: 'below' as const,
        sessions_without_cost: 0,
        without_cost: [],
      },
    });
    await render(limit('America/New_York'));

    expect(today()).toContain(
      'Today is the day in Europe/Berlin; the cost limit counts its day in America/New_York.',
    );
  });

  it.each([
    ['no cost limit', undefined],
    ['a cost limit in the zone of the browser', 'Europe/Berlin'],
  ])('names no time zone with %s', async (_, time_zone) => {
    vi.stubEnv('TZ', 'Europe/Berlin');
    await render({
      ...full(),
      ...(time_zone && {
        cost_limit: {
          day: '2026-12-22',
          time_zone,
          limit_usd: 10,
          spent_usd: 0,
          state: 'below' as const,
          sessions_without_cost: 0,
          without_cost: [],
        },
      }),
    });

    expect(today()).toContain('Merged');
    expect(today()).not.toContain('the cost limit counts');
  });

  it('shows a figure without data as missing, not as 0', async () => {
    dispatcher.figures = totals({
      cost: { usd: null, sessions: 3, sessions_with_cost: 0 },
    });
    await render(full());

    expect(figures()).toEqual([
      'Merged: 0',
      'Handed over: 0',
      'Lead time: missing',
      'Wait time: missing',
      'Delivery time: missing',
      'Cost, known for 0 of 3 sessions: missing',
    ]);
  });

  it('shows skeletons until the figures of today are read, and not while they are read again', async () => {
    // An answer that never comes.
    dispatcher.totalsAnswers.push(new Promise<Response>(() => {}) as unknown as Response);
    await render(full());

    const loading = element.querySelector('app-today [role="status"]')!;
    expect(loading.querySelectorAll('hx-skeleton').length).toBeGreaterThan(0);
    expect(loading.textContent).toContain('Reading the figures of today');
    TestBed.inject(Follower).stop();
    element.remove();
    TestBed.resetTestingModule();

    await render(full());
    expect(element.querySelector('app-today hx-skeleton')).toBeNull();
    dispatcher.totalsAnswers.push(new Promise<Response>(() => {}) as unknown as Response);
    await settle(readEvery);
    expect(element.querySelector('app-today hx-skeleton')).toBeNull();
    expect(element.querySelector('app-today dl')).not.toBeNull();
  });

  it('shows the present time only with a dispatcher that does not split it', async () => {
    const old = totals({ median_lead_seconds: 1200 });
    delete old.median_waited_for_start_seconds;
    delete old.median_start_to_merged_seconds;
    dispatcher.figures = old;
    await render(full());

    expect(figures()).toContain('Lead time: 20 min');
    expect(today()).not.toContain('Wait time');
    expect(today()).not.toContain('Delivery time');
    expect(element.querySelector('button[aria-label="About wait time"]')).toBeNull();
  });

  it('reads the figures of the repository of the filter, and anew after a while', async () => {
    await render(full(), '/?repo=acme%2Fapp');
    expect(asked().at(-1)!.url.searchParams.get('repo')).toBe('acme/app');

    await pick('repo', 'acme/shop', settle);
    expect(asked().at(-1)!.url.searchParams.get('repo')).toBe('acme/shop');

    dispatcher.figures = totals({ merged: 7 });
    await settle(readEvery);
    expect(figures()).toContain('Merged: 7');
  });

  const costBlock = () =>
    element.querySelector('app-day-cost')?.textContent?.replace(/\s+/g, ' ').trim();
  const limit = (
    state: 'below' | 'near' | 'reached',
    spent_usd: number,
    sessions_without_cost = 0,
  ) => ({
    day: '2026-12-22',
    time_zone: 'Europe/Berlin',
    limit_usd: 10,
    spent_usd,
    state,
    sessions_without_cost,
    without_cost: [],
  });

  it.each([
    ['below', 3.2, 2, 'Below the limit', '2 sessions have no known cost', '32'],
    ['near', 8.5, 1, 'Near the limit', '1 session has no known cost', '85'],
    ['reached', 12, 0, 'Limit reached', '0 sessions have no known cost', '100'],
  ] as const)(
    'shows the cost of the day against its limit when %s it',
    async (word, spent, unknown, words, sessions, share) => {
      await render({ ...full(), cost_limit: limit(word, spent, unknown) });

      expect(costBlock()).toContain(`$${spent.toFixed(2)} of $10.00`);
      expect(costBlock()).toContain(words);
      expect(costBlock()).toContain(sessions);
      expect(costBlock()).toContain('All repositories, 12/22/2026 in Europe/Berlin');
      expect(
        element.querySelector('app-day-cost [role="progressbar"]')!.getAttribute('aria-valuenow'),
      ).toBe(share);
    },
  );

  it('shows the cost of the day without a meter when there is no limit', async () => {
    dispatcher.figures = totals({
      cost: { usd: 9.1, sessions: 34, sessions_with_cost: 30 },
    });
    await render(full());

    expect(figures()).toContain('Cost, known for 30 of 34 sessions: $9.10');
    expect(element.querySelector('app-day-cost')).toBeNull();
    expect(element.querySelector('app-control-room [role="progressbar"]')).toBeNull();
  });

  const statusBar = () => element.querySelector('hx-status-bar')!.textContent!.replace(/\s+/g, ' ');
  const oldMarked = () => element.classList.contains('stale');
  /** The stream ends soon after it began, and no other one is answered. */
  async function lose(): Promise<void> {
    dispatcher.events.push(...Array.from({ length: 20 }, () => new TypeError('offline')));
    dispatcher.stream.drop();
    await settle();
  }

  it('says in the status bar that the state is live, and marks no content', async () => {
    await render(full());

    expect(statusBar()).toContain('partition');
    expect(statusBar()).toContain('Live');
    expect(statusBar()).not.toContain('lost');
    expect(oldMarked()).toBe(false);
  });

  it('says from when the shown state is once the connection is lost', async () => {
    await render(full());
    // The stream is heard long after the state was read: the state is current until then.
    for (let i = 0; i < 4; i++) {
      await vi.advanceTimersByTimeAsync(30_000);
      dispatcher.stream.write(': alive\n\n');
      await settle();
    }
    dispatcher.states.push(...Array.from({ length: 20 }, () => new TypeError('offline')));

    await lose();
    await settle(3 * 60_000);

    expect(statusBar()).toContain('Connection lost, state from 3 min ago');
    expect(element.querySelector('[role="status"].announce')!.textContent).toContain(
      'Connection lost',
    );
  });

  it('says that it reconnects while the next stream is being opened', async () => {
    await render(full());
    await settle(10_000);
    // The next stream is asked for and not answered yet.
    dispatcher.events.push(new Promise<Response>(() => undefined));

    dispatcher.stream.end();
    await settle();

    expect(statusBar()).toContain('Reconnecting');
    expect(oldMarked()).toBe(false);
  });

  it('keeps the age on a page that is opened after the connection was lost', async () => {
    await render(full());
    dispatcher.states.push(...Array.from({ length: 20 }, () => new TypeError('offline')));
    await lose();
    await settle(3 * 60_000);

    await TestBed.inject(Router).navigateByUrl('/workers');
    await settle(1);

    // `server` was seen 3 min before the read, which is 3 min old by now.
    const page = element.querySelector('app-workers-page')!.textContent;
    expect(page).toContain('6 min ago');
    expect(page).not.toContain('5 s ago');
  });

  it('counts the ages by the clock of the dispatcher, not by that of the browser', async () => {
    vi.setSystemTime(Date.parse(at(-3600)));
    await render(full(), '/workers');

    const page = element.querySelector('app-workers-page')!.textContent;
    expect(page).toContain('5 s ago');
    expect(page).toContain('3 min ago');
  });

  it('marks the content as old while the connection is lost, and no longer after it', async () => {
    await render(full());

    await lose();

    expect(oldMarked()).toBe(true);
    expect(element.querySelector('.layout-main')).not.toBeNull();
    const styles = [...document.querySelectorAll('style')].map((s) => s.textContent).join('');
    expect(styles).toMatch(/\.stale[^{]*\.layout-main[^{]*:before\s*\{[^}]*Old data/);
    expect(
      element.querySelector(
        'hx-status-bar .hx-status-bar-danger, hx-status-bar.hx-status-bar-danger',
      ),
    ).not.toBeNull();

    dispatcher.events.length = 0;
    await settle(60_000);

    expect(statusBar()).toContain('Live');
    expect(oldMarked()).toBe(false);
  });

  // jsdom lays nothing out: the rules are read, and the page is looked at in a browser.
  it('gives the status bar two lines on a narrow window', async () => {
    await render(full());

    const styles = [...document.querySelectorAll('style')].map((s) => s.textContent).join('');
    expect(styles).toMatch(/@media \(width < 600px\)[\s\S]*\.hx-status-bar[^}]*flex-wrap: wrap/);
  });

  it('shows the slots in use of all workers and the version of the dispatcher', async () => {
    await render({ ...full(), dispatcher_version: 'v1.4.0' });

    expect(statusBar()).toContain('2 of 4 slots in use');
    expect(statusBar()).toContain('dispatcher: v1.4.0');
    expect(statusBar()).not.toContain('another version');
  });

  it('shows no version of a dispatcher that names none', async () => {
    await render(state(1, { items: [item(1)] }));

    expect(statusBar()).toContain('0 of 0 slots in use');
    expect(statusBar()).not.toContain('dispatcher');
  });

  it('warns and names the worker whose version differs', async () => {
    const workers = [
      { ...worker('mac', 5), version: 'v1.3.0', version_differs: true },
      worker('server', 5),
    ];
    await render({ ...full(), workers });

    expect(statusBar()).toContain('mac runs another version');
    expect(statusBar()).not.toContain('server');
    expect(element.querySelector('hx-status-bar [title="mac: v1.3.0"]')).not.toBeNull();
  });

  it('names the user of a worker whose name another one has too', async () => {
    const differs = { version: 'v1.3.0', version_differs: true };
    await render({
      ...full(),
      workers: [
        { ...worker('mac', 5), ...differs },
        { ...worker('mac', 5), user: 'bob' },
        { ...worker('server', 5), ...differs },
      ],
    });

    expect(statusBar()).toContain('alice/mac, server run another version');
  });

  it('says in the status bar that a base is red, and their number for more than one', async () => {
    const red = { repo: 'acme/shop', branch: 'main', commit: 'abc', since: '2026-12-22T09:00:00Z' };
    await render({ ...full(), red_bases: [red] });

    expect(statusBar()).toContain('The base of acme/shop is red');

    TestBed.resetTestingModule();
    await render({ ...full(), red_bases: [red, { ...red, repo: 'acme/web' }] });

    expect(statusBar()).toContain('2 bases are red');
    expect(statusBar()).not.toContain('The base of');
  });

  it('drops all of a red base without a reload, on the event or with the next read', async () => {
    const red = { repo: 'acme/shop', branch: 'main', commit: 'abc', since: at(60) };
    const items = [{ ...item(1, 'merge'), waits_for_red_base: true }];
    const gone = () => {
      expect(statusBar()).not.toContain('is red');
      expect(text()).not.toContain('Waits for the red base');
      expect(text()).not.toContain('Red base');
    };
    const green = { ...event(12, 'base.green', { repo: 'acme/shop' }), item: null };

    // A reader of everything gets the event.
    await render(state(10, { items, red_bases: [red] }));
    expect(text()).toContain('Waits for the red base of acme/shop.');
    expect(text()).toContain('The base main is red');
    dispatcher.snapshot = state(12, { items: [item(1, 'merge')], red_bases: [] });
    dispatcher.stream.send(green);
    await settle(1);
    gone();

    // Others get no event: the next read of the state brings it.
    TestBed.inject(Follower).stop();
    element.remove();
    TestBed.resetTestingModule();
    dispatcher = new Dispatcher();
    await render(state(10, { items, red_bases: [red] }));
    expect(statusBar()).toContain('is red');
    dispatcher.snapshot = state(10, { items: [item(1, 'merge')], red_bases: [] });
    await settle(pollEvery);
    gone();
  });
});
