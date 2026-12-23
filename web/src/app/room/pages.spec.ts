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
      { provide: BROWSER, useValue: { href: () => origin + path, assign: () => undefined } },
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
const columns = () =>
  [...element.querySelectorAll('app-board section')].map((s) => ({
    heading: clean(s.querySelector('h2')!),
    cards: [...s.querySelectorAll('a')].map(clean),
  }));
const link = (label: string) =>
  [...element.querySelectorAll<HTMLAnchorElement>('helix-nav-rail a')].find((a) =>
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
  accounts_at_limit: [] as { harness: string; account: string; resets_at?: string }[],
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
      'implement 1',
      'review 1',
      'merge 1',
      'moon_phase 1',
      'handover 1',
    ]);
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

    expect(columns()).toEqual([{ heading: 'handover 1', cards: ['#1 No title'] }]);
    expect(clean(element.querySelector('app-board')!)).toContain('Closed or taken back: 2');
  });

  it('gives a step it does not know a column under its name', async () => {
    await render(state(1, { items: [{ ...item(3, 'moon_phase'), title: 'T <b>x</b>' }] }), '/board');

    expect(columns()).toEqual([{ heading: 'moon_phase 1', cards: ['#3 T <b>x</b>'] }]);
    expect(element.querySelector('app-board b')).toBeNull();
  });

  it('opens the item from its card, which can be focused', async () => {
    await render(full(), '/board');
    const card = element.querySelector<HTMLAnchorElement>('a[data-key="acme/shop#4"]')!;

    card.focus();
    expect(document.activeElement).toBe(card);
    expect(card.href).toBe('https://github.com/acme/shop/issues/4');

    // The card moves to another column: the focus goes with it.
    dispatcher.stream.send(event(11, 'item.step_changed', { to: 'review' }, 4));
    await settle();
    expect(columns()[0].heading).toBe('review 2');
    expect((document.activeElement as HTMLElement).dataset['key']).toBe('acme/shop#4');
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
    expect(columns().map((c) => c.heading)).toEqual(['review 1']);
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
