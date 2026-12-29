import { TestBed } from '@angular/core/testing';
import { Router } from '@angular/router';
import { readFileSync } from 'node:fs';
import { resolve } from 'node:path';
import { Dispatcher, FakeSession, item, origin, report, reportItem, state } from '../../testing/dispatcher';
import { App } from '../app';
import { appConfig } from '../app.config';
import { BROWSER } from '../auth/browser';
import { Session } from '../auth/session';
import { FETCH } from '../data/api';
import { Follower } from '../data/follower';
import type { ReadReport } from '../data/read';
import { counted, dayRange, type Outcome, periodParams, readPeriod } from './period';

/** The report of the demo; cmd/partition writes it and holds it to the demo. */
const demo = JSON.parse(
  readFileSync(resolve(process.cwd(), 'src/testing/demo-report.json'), 'utf8'),
) as ReadReport;

let dispatcher: Dispatcher;
let element: HTMLElement;

async function settle(): Promise<void> {
  await vi.advanceTimersByTimeAsync(1);
  TestBed.tick();
  await vi.advanceTimersByTimeAsync(1);
  TestBed.tick();
}

async function render(path: string): Promise<void> {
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
  document.body.append(element);
  TestBed.inject(Router).setUpLocationChangeListener();
  // The code of the page is loaded before the navigation ends.
  await TestBed.inject(Router).navigateByUrl(path);
  await settle();
  await settle();
}

const range = { since: demo.since, until: demo.until };
const path = (more: { repo?: string; outcome?: Outcome; day?: string } = {}) =>
  `/items?${new URLSearchParams(periodParams(range, more))}`;

const clean = (e: Element) => e.textContent!.replace(/\s+/g, ' ').trim();
const page = () => element.querySelector('app-period-items')!;
const rows = () => [...page().querySelectorAll<HTMLElement>('[data-item]')];
const shown = () => rows().map((r) => r.getAttribute('data-item')!);
const count = () => clean(page().querySelector('[role="status"]')!);
const address = () => TestBed.inject(Router).url;
const header = (title: string) =>
  [...page().querySelectorAll<HTMLElement>('button[data-sort]')].find((b) =>
    clean(b).startsWith(title),
  )!;
const rowOf = (marker: Element) => marker.closest<HTMLElement>('.ag-row')!;

describe('the items of a period', () => {
  beforeEach(() => {
    vi.useFakeTimers({ now: new Date('2026-12-22T19:00:00Z') });
    dispatcher = new Dispatcher();
    dispatcher.report = demo;
    dispatcher.snapshot = state(10, {
      items: [{ ...item(101, 'merged'), title: 'Show the delivery date in the cart' }],
    });
  });

  afterEach(() => {
    TestBed.inject(Follower).stop();
    element.remove();
    vi.useRealTimers();
  });

  const cases: [Outcome, number, string[]][] = [
    ['merged', demo.merged, ['acme/field-service-mobile-app#41', 'acme/shop#101', 'acme/shop#102', 'acme/shop#104']],
    ['merged_by_hand', demo.merged_by_hand, ['acme/shop#103']],
    // 3 handovers of 3 items.
    ['handed_over', demo.handovers, ['acme/field-service-mobile-app#44', 'acme/shop#103', 'acme/shop#110']],
    ['reverted', demo.reverted, []],
    ['conflicts', demo.conflicts, []],
    ['lease_losses', demo.lease_losses, []],
  ];
  it.each(cases)('lists exactly the items that %s of the demo counted', async (outcome, n, keys) => {
    expect(keys).toHaveLength(n);
    await render(path({ outcome }));
    expect(shown().sort()).toEqual(keys);
    expect(count()).toBe(`${n} ${n === 1 ? 'item' : 'items'}`);
    const asked = dispatcher.requests.find((r) => r.url.pathname === '/v1/report')!.url.searchParams;
    expect([asked.get('since'), asked.get('until')]).toEqual([demo.since, demo.until]);
  });

  it('lists every item of the period without an outcome, for one repository when filtered', async () => {
    dispatcher.report = report({
      items: demo.items.filter((i) => i.repo === 'acme/field-service-mobile-app'),
    });
    await render(path({ repo: 'acme/field-service-mobile-app' }));
    expect(shown()).toHaveLength(4);
    const asked = dispatcher.requests.find((r) => r.url.pathname === '/v1/report')!.url.searchParams;
    expect(asked.get('repo')).toBe('acme/field-service-mobile-app');
    expect(clean(page().querySelector('hx-page-header')!)).toContain('All items, 12/21/2026 to 12/22/2026');
  });

  it('names lead time, sessions, cost and rounds, and what else happened', async () => {
    dispatcher.report = report({
      items: [
        reportItem({
          number: 101,
          outcome: 'merged',
          merged_at: '2026-12-22T10:00:00Z',
          lead_seconds: 3600,
          sessions: { implement: 1, review: 2 },
          cost_usd: 1.5,
          sessions_without_cost: 1,
          review_rounds: 2,
          handed_over_at: ['2026-12-22T09:00:00Z'],
          conflicts: 2,
          lease_losses: 1,
          reverted: true,
        }),
      ],
    });
    await render(path());
    const row = clean(rowOf(rows()[0]));
    for (const text of [
      'Show the delivery date in the cart',
      '1 h',
      '3',
      '$1.50',
      '1 without a cost',
      '2',
      'Merge taken back, 1 handover, 2 conflicts, 1 lost lease',
    ]) {
      expect(row).toContain(text);
    }
  });

  it.each(['Lead time', 'Sessions', 'Known cost', 'Review rounds'])(
    'sorts by %s, both ways, with what is missing last',
    async (title) => {
      const figures = (number: number, value: number | null) =>
        reportItem({
          number,
          lead_seconds: value,
          sessions: { implement: value ?? 0 },
          cost_usd: value,
          review_rounds: value ?? 0,
        });
      dispatcher.report = report({
        items: [figures(1, 2), figures(2, null), figures(3, 1), figures(4, 3)],
      });
      await render(path());
      const numbers = () => shown().map((key) => Number(key.split('#')[1]));
      // Sessions and rounds have no missing value: an item without any has 0.
      const missing = title === 'Lead time' || title === 'Known cost';

      header(title).click();
      await settle();
      expect(address()).toContain('sort=');
      expect(numbers()).toEqual(missing ? [3, 1, 4, 2] : [2, 3, 1, 4]);
      header(title).click();
      await settle();
      expect(address()).toContain('dir=desc');
      expect(numbers()).toEqual([4, 1, 3, 2]);
    },
  );

  it('has the columns of an item, and the title as a link to it', async () => {
    dispatcher.report = report({
      items: [reportItem({ number: 101, outcome: 'merged', lead_seconds: null, cost_usd: null })],
    });
    await render(path());
    expect([...page().querySelectorAll('button[data-sort]')].map(clean)).toEqual([
      'Number',
      'Title',
      'Repository',
      'Outcome',
      'Lead time',
      'Sessions',
      'Known cost',
      'Review rounds',
    ]);
    const row = rowOf(rows()[0]);
    expect(clean(row.querySelector('[col-id="lead"]')!)).toBe('None');
    expect(clean(row.querySelector('[col-id="cost"]')!)).toBe('missing');
    expect(row.querySelector('a.title')!.getAttribute('href')).toContain('/items/acme/shop/101');
  });

  it('has the items without a title last, both ways', async () => {
    dispatcher.report = report({
      items: [101, 102].map((number) => reportItem({ number })),
    });
    await render(path());
    const numbers = () => shown().map((key) => Number(key.split('#')[1]));
    header('Title').click();
    await settle();
    expect(numbers()).toEqual([101, 102]);
    header('Title').click();
    await settle();
    expect(numbers()).toEqual([101, 102]);
  });

  it('has all items in one grid without pages, also from the address of a page', async () => {
    dispatcher.report = report({
      items: Array.from({ length: 1234 }, (_, i) => reportItem({ number: i + 1 })),
    });
    await render(`${path()}&page=3`);

    expect(count()).toBe('1,234 items');
    expect(page().querySelector('app-grid')!.classList).toContain('fill');
    expect(page().querySelector('hx-paginator, .hx-paginator')).toBeNull();
  });

  it('opens the item of a row', async () => {
    await render(path({ outcome: 'merged' }));
    rowOf(rows().find((r) => r.getAttribute('data-item') === 'acme/shop#101')!).click();
    // The code of the page of an item is loaded first.
    await vi.dynamicImportSettled();
    await settle();
    expect(address()).toBe('/items/acme/shop/101');
  });

  it('goes back to all items, keeping the repository', async () => {
    await render(path({ repo: 'acme/shop', outcome: 'merged' }));
    page().querySelector<HTMLAnchorElement>('a[href^="/items"]')!.click();
    await settle();
    expect(address()).toBe('/items?repo=acme%2Fshop');
    expect(element.querySelector('app-period-items')).toBeNull();
  });

  it('says when the items cannot be read, and when none fits', async () => {
    dispatcher.reportAnswers.push(new Error('down'));
    await render(path());
    expect(clean(page().querySelector('[role="alert"]')!)).toContain('could not be read');
  });

  it('shows the empty state for a count without an item', async () => {
    await render(path({ outcome: 'reverted' }));
    expect(clean(page().querySelector('hx-empty-state')!)).toContain('No item of the period fits.');
  });
});

describe('the rule of a count', () => {
  const day = '2026-12-22';
  const { since, until } = dayRange(day);
  const before = new Date(Date.parse(since) - 1).toISOString();
  const items = [
    reportItem({ number: 1, outcome: 'merged', merged_at: since }),
    reportItem({ number: 2, outcome: 'merged', merged_at: before }),
    // Merged before the period: in the report, but not counted.
    reportItem({ number: 3, outcome: 'merged' }),
    reportItem({ number: 4, outcome: 'handed over', handed_over_at: [before, since] }),
    reportItem({ number: 5, outcome: 'merged by hand', merged_at: until }),
    reportItem({ number: 6, reverted: true, conflicts: 1 }),
    reportItem({ number: 7, lease_losses: 2 }),
  ];
  const of = (outcome: Outcome, on = '') => counted(items, outcome, on).map((i) => i.number);

  it('takes a merge of the period only, and of a day from midnight to midnight', () => {
    expect(of('merged')).toEqual([1, 2]);
    expect(of('merged', day)).toEqual([1]);
    expect(of('merged_by_hand', day)).toEqual([]);
    expect(of('handed_over', day)).toEqual([4]);
    expect(of('', day)).toEqual([1, 4]);
    expect(of('reverted')).toEqual([6]);
    expect(of('conflicts')).toEqual([6]);
    expect(of('lease_losses')).toEqual([7]);
    expect(of('')).toHaveLength(items.length);
  });

  it('reads a period from the address only with both ends in order', () => {
    const read = (query: string) =>
      readPeriod(TestBed.inject(Router).parseUrl(`/items?${query}`).queryParamMap);
    expect(read('')).toBeNull();
    expect(read(`since=${since}`)).toBeNull();
    expect(read(`since=${until}&until=${since}`)).toBeNull();
    expect(read(`since=${since}&until=${until}&outcome=nonsense&day=x`)).toEqual({
      since,
      until,
      outcome: '',
      day: '',
    });
  });
});
