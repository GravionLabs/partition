import { TestBed } from '@angular/core/testing';
import { Router } from '@angular/router';
import { Dispatcher, FakeSession, origin, report, state } from '../../testing/dispatcher';
import { App } from '../app';
import { appConfig } from '../app.config';
import { BROWSER } from '../auth/browser';
import { Session } from '../auth/session';
import { FETCH } from '../data/api';
import type { ReadReportRelease } from '../data/read';

let dispatcher: Dispatcher;
let element: HTMLElement;

async function settle(): Promise<void> {
  for (let i = 0; i < 3; i++) {
    await vi.advanceTimersByTimeAsync(20);
    TestBed.tick();
  }
}

async function render(path = '/releases/all'): Promise<void> {
  dispatcher.snapshot = state(10);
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
  document.body.append(element);
  void TestBed.inject(Router).navigateByUrl(path);
  await settle();
  await settle();
}

const release = (number: number, more: Partial<ReadReportRelease> = {}): ReadReportRelease => ({
  repo: 'acme/shop',
  number,
  step: 'released',
  requested_at: '2026-12-21T08:00:00Z',
  ended_at: `2026-12-2${number}T09:00:00Z`,
  duration_seconds: 3600,
  ...more,
});

const page = () => element.querySelector('app-all-releases-page')!;
const clean = (e: Element) => e.textContent!.replace(/\s+/g, ' ').trim();
const shown = () =>
  [...page().querySelectorAll('[data-release]')].map((e) => e.getAttribute('data-release'));

// Loaded once, so that no test waits for the code of a page.
beforeAll(async () => {
  await Promise.all([
    import('./all-releases-page'),
    import('./releases-page'),
    import('../items/items-page'),
  ]);
});

beforeEach(() => {
  vi.useFakeTimers({ now: new Date('2026-12-22T10:00:00Z') });
  dispatcher = new Dispatcher();
});

afterEach(() => {
  element?.remove();
  vi.useRealTimers();
});

describe('the page of all releases', () => {
  it('lists the releases of 90 days, the newest ended first, with their versions', async () => {
    dispatcher.report = report({
      releases: [
        release(1, { version: 'v1.0.0', url: 'https://github.example/v1.0.0' }),
        release(2, { step: 'failed' }),
      ],
    });
    await render();
    expect(shown()).toEqual(['acme/shop#2', 'acme/shop#1']);
    const link = page().querySelector<HTMLAnchorElement>('a[target="_blank"]')!;
    expect([clean(link), link.href, link.rel]).toEqual([
      'v1.0.0',
      'https://github.example/v1.0.0',
      'noopener noreferrer',
    ]);
    expect(clean(page())).toContain('No version');
    expect(clean(page())).toContain('Failed');
    const asked = dispatcher.requests
      .map((r) => new URL(r.url, origin))
      .find((url) => url.pathname === '/v1/report')!;
    const days =
      (Date.parse(asked.searchParams.get('until')!) -
        Date.parse(asked.searchParams.get('since')!)) /
      86_400_000;
    expect(Math.round(days)).toBe(90);
  });

  it('shows what the address chooses', async () => {
    dispatcher.report = report({
      releases: [
        release(1, { step: 'failed', repo: 'acme/mobile' }),
        release(2, { step: 'failed' }),
        release(3),
      ],
    });
    await render('/releases/all?days=7&repo=acme%2Fmobile&outcome=failed');
    expect(shown()).toEqual(['acme/mobile#1']);
  });

  it('says that no release ended in the period', async () => {
    await render('/releases/all?days=30');
    expect(clean(page().querySelector('hx-empty-state')!)).toContain(
      'No release ended in these 30 days.',
    );
  });

  it('says that no release fits the outcome', async () => {
    dispatcher.report = report({ releases: [release(1)] });
    await render('/releases/all?outcome=stopped');
    expect(clean(page().querySelector('hx-empty-state')!)).toContain('No release fits the filter.');
  });

  it('says that the releases cannot be read', async () => {
    dispatcher.reportAnswers.push(new Error('down'));
    await render();
    expect(clean(page().querySelector('[role="alert"]')!)).toContain('could not be read');
  });

  it('says that it reads them before the first answer', async () => {
    dispatcher.reportAnswers.push(new Promise<Response>(() => undefined) as never);
    await render();
    expect(clean(page())).toContain('Reading the releases…');
  });

  it('stands below Releases in the breadcrumb, which the page of the releases links', async () => {
    await render('/releases?repo=acme%2Fshop');
    const link = element.querySelector<HTMLAnchorElement>('app-releases-page a.all')!;
    expect(link.getAttribute('href')).toBe('/releases/all?repo=acme%2Fshop');
    link.click();
    await settle();
    expect(clean(element.querySelector('app-trail')!)).toContain('ReleasesAll releases');
  });

  it('keeps its outcome and order, and takes none to the list of items', async () => {
    dispatcher.report = report({ releases: [release(1), release(2)] });
    await render('/releases/all?sort=ended&days=7');
    expect(shown()).toEqual(['acme/shop#1', 'acme/shop#2']);
    const router = TestBed.inject(Router);
    void router.navigateByUrl('/items?sort=ended&dir=desc&outcome=failed&repo=acme%2Fshop', {
      info: 'a link keeps the address',
    });
    await settle();
    expect(router.url).toBe('/items?repo=acme%2Fshop');
  });

  it('orders the versions in the table by their numbers', async () => {
    dispatcher.report = report({
      releases: [release(1, { version: 'v1.10.0' }), release(2, { version: 'v1.9.0' })],
    });
    await render('/releases/all?sort=version');
    expect(shown()).toEqual(['acme/shop#2', 'acme/shop#1']);
  });

  it('writes a picked order into the address', async () => {
    dispatcher.report = report({ releases: [release(1), release(2)] });
    await render();
    page().querySelector<HTMLButtonElement>('button[data-sort="ended"]')!.click();
    await settle();
    expect(TestBed.inject(Router).url).toBe('/releases/all?sort=ended');
    expect(shown()).toEqual(['acme/shop#1', 'acme/shop#2']);
  });
});
