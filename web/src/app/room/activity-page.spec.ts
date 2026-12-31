import { TestBed } from '@angular/core/testing';
import { Router } from '@angular/router';
import { Dispatcher, FakeSession, item, origin, state } from '../../testing/dispatcher';
import { App } from '../app';
import { appConfig } from '../app.config';
import { BROWSER } from '../auth/browser';
import { Session } from '../auth/session';
import { FETCH } from '../data/api';
import { readEvery } from './today';

let dispatcher: Dispatcher;
let element: HTMLElement;

async function settle(ms = 20): Promise<void> {
  for (let i = 0; i < 3; i++) {
    await vi.advanceTimersByTimeAsync(ms);
    TestBed.tick();
    ms = 20;
  }
}

async function render(path = '/activity'): Promise<void> {
  // With an item: without one the control room shows the first steps and no time grid.
  dispatcher.snapshot = state(10, { items: [item(1)] });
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
  await settle();
  await settle();
}

const merge = (repo: string, number: number) => ({
  time: '2026-12-22T09:05:00Z',
  repo,
  number,
  title: `Change ${number}`,
});

const trouble = {
  merges: [merge('acme/app', 1), merge('acme/shop', 2), merge('acme/shop', 3)],
  spans: [
    { kind: 'base_red' as const, repo: 'acme/web', from: '2026-12-20T09:00:00Z', to: null },
    {
      kind: 'handover' as const,
      repo: 'acme/app',
      number: 8,
      title: 'Send mails',
      from: '2026-12-22T09:00:00Z',
      to: null,
    },
    { kind: 'idle' as const, from: '2026-12-22T02:00:00Z', to: '2026-12-22T03:00:00Z' },
  ],
};

const page = () => element.querySelector<HTMLElement>('app-activity-page')!;
const clean = (e: Element) => e.textContent!.replace(/\s+/g, ' ').trim();
/** The repository and day of every line. */
const lines = () =>
  [...page().querySelectorAll('[role="rowheader"]')].map((e) => e.getAttribute('aria-label'));
/** The column from 09:00 of today of a repository. */
const nine = (repo: string) =>
  [...page().querySelectorAll<HTMLElement>('[role="row"]')]
    .find((r) => r.querySelector(`[aria-label="${repo}, Tue"]`))!
    .querySelectorAll<HTMLElement>('[role="gridcell"]')[36];
const press = (key: string) =>
  document.activeElement!.dispatchEvent(new KeyboardEvent('keydown', { key, bubbles: true }));
const reads = () => dispatcher.requests.filter((r) => r.url.pathname === '/v1/activity').length;

// Loaded once, so that no test waits for the code of a page.
beforeAll(async () => {
  await Promise.all([import('./activity-page'), import('./control-room')]);
});

beforeEach(() => {
  vi.stubEnv('TZ', 'UTC');
  vi.spyOn(navigator, 'languages', 'get').mockReturnValue(['de-DE']);
  vi.useFakeTimers({ now: new Date('2026-12-22T10:00:00Z') });
  window.matchMedia = (query: string) =>
    ({
      matches: false,
      media: query,
      addEventListener: () => undefined,
      removeEventListener: () => undefined,
    }) as unknown as MediaQueryList;
  dispatcher = new Dispatcher();
  dispatcher.activity.now = trouble;
});

afterEach(() => {
  element?.remove();
  vi.useRealTimers();
  vi.unstubAllEnvs();
  vi.restoreAllMocks();
});

describe('the page of the activity by repository', () => {
  it('has the lines of each repository with merge or trouble, the most merges first', async () => {
    await render();
    expect(clean(page().querySelector('hx-page-header')!)).toContain('Activity by repository');
    expect(lines()).toEqual(
      ['acme/shop', 'acme/app', 'acme/web'].flatMap((r) => [`${r}, Mon`, `${r}, Tue`]),
    );
    // For its whole length: the base is red since two days.
    expect(nine('acme/web').querySelector('.strip.red')).not.toBeNull();
    expect(nine('acme/app').querySelector('.strip.person')).not.toBeNull();
    expect(page().querySelector('.axis')!.textContent).toContain('09');
    expect([...page().querySelectorAll('[aria-label="Legend"] li')].map(clean)).toEqual([
      'Merged',
      'Red base',
      'Needs a person',
    ]);
    // Drawn with the elements and classes of the columns, a line for each trouble.
    expect(
      [...page().querySelectorAll('.legend .swatch')].map((s) => [...s.children].map((c) => c.className)),
    ).toEqual([['bar'], ['strip red'], ['strip person']]);
    for (const mark of ['.area > .bar', '.strip.red', '.strip.person']) {
      expect(page().querySelector(`.cell ${mark}`), mark).not.toBeNull();
    }
  });

  it('shows what happened in a clicked column, with links to the items', async () => {
    await render('/activity?repo=acme%2Fapp');
    nine('acme/app').click();
    await settle();
    const details = page().querySelector('[role="region"]')!;
    expect(clean(details)).toContain('acme/app, Tuesday');
    expect(clean(details)).toContain('Merged acme/app#1 Change 1');
    expect(clean(details)).toContain('Needs a person: acme/app#8 Send mails since');
    expect([...details.querySelectorAll('a')].map((a) => a.getAttribute('href'))).toEqual([
      '/items/acme/app/1?repo=acme%2Fapp',
      '/items/acme/app/8?repo=acme%2Fapp',
    ]);
  });

  it('chooses a column by the arrows and Enter', async () => {
    await render('/activity?repo=acme%2Fshop');
    page().querySelector<HTMLElement>('[role="gridcell"][tabindex="0"]')!.focus();
    for (let i = 0; i < 4; i++) {
      press('ArrowLeft');
    }
    press('Enter');
    await settle();
    expect(clean(page().querySelector('[role="region"]')!)).toContain('09:00 to 09:15');
    expect(clean(page().querySelector('[role="region"]')!)).toContain('acme/shop#3');
  });

  it('narrows to the repository of the address, which link and breadcrumb keep', async () => {
    await render('/?repo=acme%2Fshop');
    const link = element.querySelector<HTMLAnchorElement>('app-activity-grid .bottom a')!;
    expect(link.getAttribute('href')).toBe('/activity?repo=acme%2Fshop');
    link.click();
    await settle();
    expect(TestBed.inject(Router).url).toBe('/activity?repo=acme%2Fshop');
    expect(lines()).toEqual(['acme/shop, Mon', 'acme/shop, Tue']);
    const trail = element.querySelector('app-trail')!;
    expect(clean(trail)).toContain('Control roomActivity by repository');
    const back = [...trail.querySelectorAll('a')].find((a) => clean(a) === 'Control room')!;
    expect(back.getAttribute('href')).toBe('/?repo=acme%2Fshop');
  });

  it('marks the control room in the navigation, which has no entry for it', async () => {
    await render();
    const marked = [...element.querySelectorAll('hx-nav-rail [aria-current]')].map(clean);
    expect(marked).toEqual(['Control room']);
    expect(clean(element.querySelector('hx-nav-rail')!)).not.toContain('Activity');
  });

  it('reads the activity every minute', async () => {
    await render();
    const before = reads();
    await settle(readEvery);
    expect(reads()).toBe(before + 1);
  });

  it('has a placeholder while it reads for the first time', async () => {
    dispatcher.activity.first.push(new Promise<Response>(() => undefined) as never);
    await render();
    expect(page().querySelector('hx-skeleton')).not.toBeNull();
    expect(clean(page())).toContain('Reading the activity …');
  });

  it('says that the activity cannot be read', async () => {
    dispatcher.activity.first.push(new Error('down'));
    await render();
    expect(clean(page().querySelector('[role="alert"]')!)).toContain('could not be read');
    expect(page().querySelector('hx-skeleton, [role="grid"]')).toBeNull();
  });

  it('says that no repository had a merge or trouble', async () => {
    dispatcher.activity.now = { merges: [], spans: [trouble.spans[2]] };
    await render();
    expect(clean(page().querySelector('hx-empty-state')!)).toContain(
      'No repository had a merge or a trouble in this time.',
    );
  });
});
