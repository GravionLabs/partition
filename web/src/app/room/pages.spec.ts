import { TestBed } from '@angular/core/testing';
import { Router } from '@angular/router';
import { Dispatcher, event, FakeSession, item, origin, state } from '../../testing/dispatcher';
import { App } from '../app';
import { appConfig } from '../app.config';
import { BROWSER } from '../auth/browser';
import { Session } from '../auth/session';
import { FETCH } from '../data/api';
import type { ReadState } from '../data/read';
import { Follower } from '../data/follower';

let dispatcher: Dispatcher;
let element: HTMLElement;

async function settle(ms = 0): Promise<void> {
  await vi.advanceTimersByTimeAsync(ms);
  TestBed.tick();
  await vi.advanceTimersByTimeAsync(0);
}

async function render(snapshot: ReadState, path: string): Promise<void> {
  dispatcher.snapshot = snapshot;
  TestBed.configureTestingModule({
    providers: [
      appConfig.providers,
      { provide: Session, useValue: new FakeSession() },
      { provide: FETCH, useValue: dispatcher.fetch },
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
  void TestBed.inject(Router).navigateByUrl(path);
  await settle(1);
}

const clean = (e: Element) => e.textContent!.replace(/\s+/g, ' ').trim();
const cell = (lane: string, column: number) =>
  element.querySelectorAll(`app-board section[aria-label="${lane}"] .cell`)[column];
const cardsOf = (lane: string, column: number) =>
  [...cell(lane, column).querySelectorAll('a[data-key]:not([target])')].map(clean);
const columns = () =>
  [...element.querySelectorAll('app-board h2.step')].map((heading, at) => ({
    heading: clean(heading),
    running: cardsOf('Running', at),
    waiting: cardsOf('Waiting', at),
  }));
function expectGitHubLink(within: Element, repo: string, number: number): void {
  const github = within.querySelector<HTMLAnchorElement>(
    `a[href="https://github.com/${repo}/issues/${number}"]`,
  )!;
  expect(github.target).toBe('_blank');
  expect(github.rel).toBe('noopener noreferrer');
  expect(github.getAttribute('aria-label')).toBe(
    `${repo} #${number} on GitHub (opens in a new tab)`,
  );
}
const lanes = () =>
  [...element.querySelectorAll('app-board .lane-name')].map((name) =>
    [...name.querySelectorAll('h2, p')].map(clean).join(' '),
  );
const link = (label: string) =>
  [...element.querySelectorAll<HTMLAnchorElement>('hx-nav-rail a')].find((a) =>
    (a.textContent + (a.getAttribute('title') ?? '')).includes(label),
  )!;

const at = (seconds: number) =>
  new Date(Date.parse('2026-12-22T10:00:00Z') - seconds * 1000).toISOString();

const worker = (name: string) => ({
  user: 'alice',
  name,
  tags: ['linux'],
  slots: 2,
  used: 2,
  free: 0,
  last_seen: at(5),
  accounts_at_limit: [] as {
    harness: string;
    account: string;
    resets_at?: string;
  }[],
});

const lease = (number: number, repo = 'acme/shop') => ({
  job: `job-${number}`,
  lease: `lease-${number}`,
  repo,
  number,
  user: 'alice',
  worker: 'mac',
  role: 'review',
  since: at(240),
  expires_at: at(-600),
});

const full = () =>
  state(10, {
    workers: [worker('mac'), worker('server')],
    items: [
      { ...item(1, 'handover'), title: 'Stuck' },
      { ...item(2, 'merge'), title: 'Merging' },
      { ...item(3, 'moon_phase'), title: 'Unknown <b>step</b>' },
      { ...item(4, 'implement'), title: 'Builds' },
      { ...item(5, 'review'), title: 'Read', repo: 'acme/app' },
      { ...item(6, 'merged'), title: 'Done' },
      { ...item(7, 'merged'), repo: 'acme/app' },
    ],
    leases: [lease(2), lease(5, 'acme/app')],
  });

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
});

afterEach(() => {
  TestBed.inject(Follower).stop();
  element.remove();
  vi.useRealTimers();
});

describe('Board', () => {
  it('has a column per step that occurs, in the order of the flow, handover last', async () => {
    await render(full(), '/board');

    expect(columns().map((c) => c.heading)).toEqual([
      'implement: 0 running, 1 waiting',
      'review: 1 running, 0 waiting',
      'merge: 1 running, 0 waiting',
      'moon_phase: 0 running, 1 waiting',
      'handover: 0 running, 1 waiting',
    ]);
    expect(lanes()).toEqual(['Running 2', 'Waiting 3']);
    expect(element.querySelector('app-board')!.textContent).toContain('Merged items: 2');
    expect(element.querySelector('app-board')!.textContent).not.toContain('Done');
  });

  it('counts an item whose issue is closed, and gives it no card', async () => {
    const items = [
      item(1, 'handover'),
      { ...item(2, 'handover'), inactive: 'withdrawn' },
      item(3, 'closed'),
    ];
    await render(state(1, { items }), '/board');

    expect(columns()).toEqual([
      {
        heading: 'handover: 0 running, 1 waiting',
        running: [],
        waiting: ['#1 No title Waits for a person.'],
      },
    ]);
    expect(clean(element.querySelector('app-board')!)).toContain('Closed or taken back: 2');
  });

  it('gives a step it does not know a column under its name', async () => {
    await render(
      state(1, { items: [{ ...item(3, 'moon_phase'), title: 'T <b>x</b>' }] }),
      '/board',
    );

    expect(columns()).toEqual([
      {
        heading: 'moon_phase: 0 running, 1 waiting',
        running: [],
        waiting: ['#3 T <b>x</b> Waits in the step moon_phase.'],
      },
    ]);
    expect(element.querySelector('app-board b')).toBeNull();
  });

  it('opens the item from its card, which can be focused', async () => {
    await render(full(), '/board');
    const card = element.querySelector<HTMLAnchorElement>('a[data-key="acme/shop#4"]')!;

    card.focus();
    expect(document.activeElement).toBe(card);
    expect(card.getAttribute('href')).toBe('/items/acme/shop/4');
    expect(card.target).toBe('');

    // The card moves to another column: the focus goes with it.
    dispatcher.stream.send(event(11, 'item.step_changed', { to: 'review' }, 4));
    await settle();
    expect(columns()[0].heading).toBe('review: 1 running, 1 waiting');
    expect((document.activeElement as HTMLElement).dataset['key']).toBe('acme/shop#4');
  });

  it('links a card to GitHub apart, named and announced as a new tab', async () => {
    await render(full(), '/board');

    expectGitHubLink(cell('Waiting', 0), 'acme/shop', 4);
  });

  it('opens the page of the item on a click, and keeps the filter', async () => {
    await render(full(), '/board?repo=acme%2Fapp');

    element.querySelector<HTMLAnchorElement>('a[data-key="acme/app#5"]')!.click();
    // The code of the page of an item is loaded first.
    await vi.dynamicImportSettled();
    await settle(1);
    expect(TestBed.inject(Router).url).toBe('/items/acme/app/5?repo=acme%2Fapp');
  });

  it('keeps the focus on the GitHub link of a card that moves', async () => {
    await render(full(), '/board');
    const github = () =>
      element.querySelector<HTMLAnchorElement>('app-board a[data-key="acme/shop#4 github"]')!;
    github().focus();

    dispatcher.stream.send(event(11, 'item.step_changed', { to: 'review' }, 4));
    await settle();
    expect(document.activeElement).toBe(github());
  });

  it('names the worker of a running card, and why a waiting one waits', async () => {
    const waiting = {
      job: 'job-4',
      repo: 'acme/shop',
      number: 4,
      user: 'alice',
      role: 'implement',
      since: at(120),
      reason: 'no_free_slot',
    };
    const items = [item(2, 'review'), item(4), item(6, 'checks'), item(7, 'merge')];
    await render(state(1, { items, leases: [lease(2)], waiting_jobs: [waiting] }), '/board');

    const cards = columns().flatMap((c) => [...c.running, ...c.waiting]);
    expect(cards.map((c) => c.split(' ,')[0])).toEqual([
      expect.stringContaining('#4 No title No suitable worker has a free slot. Queued 2 min ago'),
      '#6 No title Waits for the checks.',
      expect.stringContaining('#2 No title review on mac Started 4 min ago'),
      '#7 No title Waits for the merge.',
    ]);
  });

  it('keeps an empty lane and says so', async () => {
    await render(state(1, { items: [item(1, 'checks')] }), '/board');

    expect(lanes()).toEqual(['Running 0 Nothing is running.', 'Waiting 1']);
  });

  it('names lanes and lists, and keeps the focus on a card that changes its lane', async () => {
    await render(full(), '/board');
    const list = (name: string) => element.querySelector(`app-board ul[aria-label="${name}"]`)!;
    const card = list('review, Running').querySelector('a')!;
    card.focus();

    dispatcher.snapshot = { ...full(), position: 11, leases: [lease(2)] };
    dispatcher.stream.send(event(11, 'item.step_changed', { to: 'review' }, 5));
    await settle(1000);

    const moved = list('review, Waiting').querySelector('a')!;
    expect(moved).not.toBeNull();
    expect(document.activeElement).toBe(moved);
  });

  it('says that there is no open item', async () => {
    await render(state(1, { items: [item(1, 'merged')] }), '/board');

    expect(element.querySelector('app-board')!.textContent).toContain('No open item.');
    expect(element.querySelector('app-board')!.textContent).toContain('Merged items: 1');
  });
});

describe('Workers page', () => {
  const blocks = () => [...element.querySelectorAll('app-workers-page li')].map(clean);

  it('shows slots with sessions, tags, heartbeat and accounts at a limit', async () => {
    const s = full();
    s.workers[1].accounts_at_limit = [{ harness: 'claude', account: 'main', resets_at: at(-7200) }];
    await render(s, '/workers');

    expect(element.querySelectorAll('app-workers-page .slots i').length).toBe(4);
    const [mac, server] = blocks();
    expect(mac).toContain('2 of 2 slots in use');
    expect(mac).toContain('acme/shop#2 review');
    expect(mac).toContain('acme/app#5 review');
    expect(mac).toContain('Tags: linux');
    expect(mac).toContain('Last heartbeat');
    expect(server).toContain('No session.');
    expect(server).toContain('claude account main , resets in 2 h');
  });

  it('links a session to the page of its item, and to GitHub apart', async () => {
    await render(full(), '/workers');
    const mac = element.querySelector('app-workers-page li')!;
    const session = mac.querySelector<HTMLAnchorElement>('a[data-key="acme/shop#2"]')!;

    expect(session.getAttribute('href')).toBe('/items/acme/shop/2');
    expect(session.target).toBe('');
    expectGitHubLink(mac, 'acme/shop', 2);

    session.click();
    await settle();
    expect(TestBed.inject(Router).url).toBe('/items/acme/shop/2');
  });

  it('follows the repository filter, and counts what it hides', async () => {
    await render(full(), '/workers?repo=acme%2Fapp');

    const [mac, server] = blocks();
    expect(mac).toContain('#5 review');
    expect(mac).not.toContain('#2 review');
    expect(mac).toContain('1 session outside this filter');
    expect(server).toContain('No session.');
  });
});

describe('Filter', () => {
  it('holds from the control room to the board and the workers', async () => {
    await render(full(), '/?repo=acme%2Fapp');

    link('Board').click();
    await settle();
    expect(TestBed.inject(Router).url).toBe('/board?repo=acme%2Fapp');
    expect(columns().map((c) => c.heading)).toEqual(['review: 1 running, 0 waiting']);
    expect(lanes()).toEqual(['Running 1', 'Waiting 0 Nothing is waiting.']);
    expect(element.querySelector('app-board')!.textContent).toContain('Merged items: 1');

    link('Workers').click();
    await settle();
    expect(TestBed.inject(Router).url).toBe('/workers?repo=acme%2Fapp');
    expect(element.querySelector('select')!.value).toBe('acme/app');

    const select = element.querySelector('select')!;
    select.value = '';
    select.dispatchEvent(new Event('change'));
    await settle();
    expect(TestBed.inject(Router).url).toBe('/workers');
  });
});
