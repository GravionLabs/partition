import { TestBed } from '@angular/core/testing';
import { Router } from '@angular/router';
import { Dispatcher, FakeSession, origin, state } from '../../testing/dispatcher';
import { App } from '../app';
import { appConfig } from '../app.config';
import { BROWSER } from '../auth/browser';
import { Session } from '../auth/session';
import { FETCH } from '../data/api';
import { Follower } from '../data/follower';
import type { ReadListedSetting } from '../data/read-key-set';

const set = { by: 'carol', at: '2026-12-20T10:00:00Z' };
const limits = {
  version: 1,
  may_change: false,
  policies: [
    {
      name: 'flow:standard',
      flow: 'default',
      title: 'standard',
      revision: 1,
      value: { budget: 8 },
      keys: [
        { key: 'budget', kind: 'number', default: '5', by: 'bob', at: '2026-09-01T00:00:00Z' },
        { key: 'conflict_budget', kind: 'number', default: '5' },
      ],
    },
  ],
  tasks: [],
  backup: { name: 'backup', title: 'backup', revision: 0, value: null, keys: [] },
};

let dispatcher: Dispatcher;
let element: HTMLElement;

async function settle(ms = 0): Promise<void> {
  await vi.advanceTimersByTimeAsync(ms);
  TestBed.tick();
  await vi.advanceTimersByTimeAsync(0);
  TestBed.tick();
}

async function render(path: string): Promise<void> {
  const fetch: typeof globalThis.fetch = async (input, init) =>
    new URL(String(input), origin).pathname === '/v1/limits'
      ? new Response(JSON.stringify(limits), { status: 200 })
      : dispatcher.fetch(input, init);
  TestBed.configureTestingModule({
    providers: [
      appConfig.providers,
      { provide: Session, useValue: new FakeSession() },
      { provide: FETCH, useValue: fetch },
      { provide: BROWSER, useValue: { href: () => origin, assign: () => undefined } },
    ],
  });
  element = TestBed.createComponent(App).nativeElement as HTMLElement;
  document.body.append(element);
  await TestBed.inject(Router).navigateByUrl(`/settings/${path}`);
  await settle(1);
}

const text = (e: Element) => e.textContent!.replace(/\s+/g, ' ').trim();
/** The parameters of the link below `of`. */
const linked = (of: string) => {
  const link = element.querySelector<HTMLAnchorElement>(`${of} app-compare-link a`)!;
  expect(text(link)).toBe('Compare figures');
  const url = new URL(link.getAttribute('href')!, origin);
  expect(url.pathname).toBe('/dashboard/setting-figures');
  return Object.fromEntries(url.searchParams);
};
const now = { start: '2026-09-23T10:00:00.000Z', end: '2026-12-22T10:00:00.000Z' };
const leanField = () =>
  [...element.querySelectorAll('app-worker-settings hx-field')].find((f) =>
    text(f).includes('Lean sessions'),
  )!;

beforeEach(() => {
  Element.prototype.scrollIntoView = () => undefined;
  vi.useFakeTimers({ now: Date.parse('2026-12-22T10:00:00Z') });
  window.matchMedia = (query: string) =>
    ({
      matches: false,
      media: query,
      addEventListener: () => undefined,
      removeEventListener: () => undefined,
    }) as unknown as MediaQueryList;
  dispatcher = new Dispatcher();
  dispatcher.me = { user: 'alice', roles: ['admin', 'operator'] };
  dispatcher.snapshot = state(10, {
    workers: [
      {
        user: 'alice',
        name: 'mac',
        tags: [],
        slots: 2,
        used: 1,
        free: 1,
        accounts_at_limit: [],
        follows_settings: true,
        settings_current: true,
        last_seen: '2026-12-22T09:59:50Z',
        harnesses: [],
      },
    ],
  });
});

afterEach(() => {
  TestBed.inject(Follower).stop();
  element.remove();
  document.querySelectorAll('.cdk-overlay-container').forEach((e) => e.remove());
  vi.useRealTimers();
});

describe('the way from a setting to its figures', () => {
  it.each([
    ['workers/alice/mac/settings', { name: 'worker', user: 'alice', worker: 'mac' }],
    ['all-workers', { name: 'worker_defaults' }],
  ] as const)('says on %s who set lean sessions, and links to the figures', async (path, at) => {
    const setting: ReadListedSetting = {
      ...at,
      revision: 1,
      value: { lean_sessions: true },
      lean_sessions_set: set,
    };
    dispatcher.settings = [setting];
    await render(path);

    expect(text(leanField())).toContain('Set by carol, 2 d ago');
    expect(linked('app-worker-settings')).toEqual({ setting: 'lean_sessions', ...now });
  });

  it('links lean sessions that have their default, also for a reader', async () => {
    dispatcher.me = { user: 'bob', roles: ['operator'] };
    await render('workers/alice/mac/settings');

    expect(text(leanField())).not.toContain('Set by');
    expect(linked('app-worker-settings')).toEqual({ setting: 'lean_sessions', ...now });

    await TestBed.inject(Router).navigateByUrl('/settings/all-workers');
    await settle(1);
    expect(linked('app-no-defaults')).toEqual({ setting: 'lean_sessions', ...now });
  });

  it('links each limit of a flow without the right to change it, set or not', async () => {
    await render('flows');

    // 45 days after the change of September.
    expect(linked('[data-key="budget"]')).toEqual({
      setting: 'budget',
      start: '2026-07-18T00:00:00.000Z',
      end: '2026-10-16T00:00:00.000Z',
    });
    expect(linked('[data-key="conflict_budget"]')).toEqual({ setting: 'conflict_budget', ...now });
    expect(
      element.querySelector('[data-key="budget"] app-compare-link a')!.getAttribute('aria-label'),
    ).toBe('Compare figures: Sessions per item');
  });
});
