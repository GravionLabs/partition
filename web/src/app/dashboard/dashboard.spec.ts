import { chooseRegion } from '../room/region';
import { type ComponentFixture, TestBed } from '@angular/core/testing';
import { Router } from '@angular/router';
import { HX_CHART_LOADER } from '@gravionlabs/helix-ui/chart';
import {
  Dispatcher,
  FakeSession,
  item,
  origin,
  report,
  reportItem,
  state,
  totals,
  trendFigures,
  trends,
} from '../../testing/dispatcher';
import { chosen, pick } from '../../testing/select';
import { App } from '../app';
import { appConfig } from '../app.config';
import { BROWSER } from '../auth/browser';
import { Session } from '../auth/session';
import { FETCH } from '../data/api';
import { Follower } from '../data/follower';
import type { ReadReleaseFigures } from '../data/read';
import { dayRange } from '../items/period';
import { FOLDS_STORAGE } from '../room/folds';
import { detailsKey } from './details';
import { courseText, judge, little, ranges, shares } from './figures';

interface Config {
  type: string;
  data: { labels: string[]; datasets: Record<string, unknown>[] };
  options: { scales: { y: { title: { color: () => string } } } };
}

let dispatcher: Dispatcher;
let element: HTMLElement;
let fixtureOf: ComponentFixture<App>;
let charts: Config[];
/** What the browser keeps; jsdom has no localStorage here. */
let stored: Map<string, string>;
/** Whether every access to it fails. */
let blocked = false;

async function settle(ms = 0): Promise<void> {
  await vi.advanceTimersByTimeAsync(ms);
  TestBed.tick();
  // A grid draws its cells a moment after it has its rows.
  await vi.advanceTimersByTimeAsync(20);
  TestBed.tick();
}

async function render(path = '/dashboard'): Promise<void> {
  TestBed.configureTestingModule({
    providers: [
      appConfig.providers,
      { provide: Session, useValue: new FakeSession() },
      {
        provide: FOLDS_STORAGE,
        useValue: {
          getItem: (key: string) => {
            if (blocked) throw new Error('blocked');
            return stored.get(key) ?? null;
          },
          setItem: (key: string, value: string) => {
            if (blocked) throw new Error('blocked');
            stored.set(key, value);
          },
        },
      },
      { provide: FETCH, useValue: dispatcher.fetch },
      {
        provide: BROWSER,
        useValue: { href: () => origin + path, assign: () => undefined },
      },
      {
        provide: HX_CHART_LOADER,
        useValue: async () => ({
          default: class {
            data: unknown;
            options: unknown;
            constructor(_: unknown, config: Config) {
              // The instance, not the config: an update of hx-chart assigns to the instance.
              Object.assign(this, config);
              charts.push(this as unknown as Config);
            }
            update() {}
            destroy() {}
          },
        }),
      },
    ],
  });
  const fixture = TestBed.createComponent(App);
  fixtureOf = fixture;
  element = fixture.nativeElement as HTMLElement;
  document.body.append(element);
  // The code of the page is loaded before the navigation ends.
  await TestBed.inject(Router).navigateByUrl(path);
  await settle(1);
  await settle(1);
}

const clean = (e: Element) => e.textContent!.replace(/\s+/g, ' ').trim();
const page = () => element.querySelector('app-dashboard-page')!;
const cards = () =>
  [...page().querySelectorAll('.cards:not(app-figure-section .cards) hx-stat-card')].map((card) =>
    [...card.querySelectorAll('.hx-stat-card-label, .hx-stat-card-value, .period, .change')]
      .map(clean)
      .join(' | '),
  );
/** The change of the period of a time against the days before, under Details. */
const earlier = () => [...page().querySelectorAll('.cards .earlier')].map(clean);
const names = () => [...page().querySelectorAll('app-repo-table [data-repo]')].map(clean);
const header = (title: string) =>
  [...page().querySelectorAll<HTMLButtonElement>('app-repo-table button[data-sort]')].find((b) =>
    clean(b).startsWith(title),
  )!;
const asked = (path: string) =>
  dispatcher.requests.filter((r) => r.url.pathname === path).map((r) => r.url.searchParams);
const select = (id: string, label: string) =>
  pick(id, label, async () => {
    await settle(1);
    await settle(1);
  });

const day = (date: string, more = {}) => ({ day: date, ...trendFigures(more) });

const busy = () =>
  trends({
    days: [
      day('2026-12-21', {
        merged: 2,
        handovers: 1,
        cost: { usd: 1.5, sessions: 4, sessions_with_cost: 3 },
        working_seconds: 5400,
        waiting_seconds: 1800,
      }),
      day('2026-12-22'),
    ],
    repos: [
      {
        repo: 'acme/app',
        ...trendFigures({
          merged: 1,
          handovers: 3,
          median_lead_seconds: 600,
          median_waited_for_start_seconds: 60,
          median_start_to_merged_seconds: 540,
        }),
      },
      {
        repo: 'acme/shop',
        ...trendFigures({
          merged: 5,
          merged_by_hand: 1,
          cost: { usd: 2, sessions: 2, sessions_with_cost: 2 },
          working_seconds: 60,
          waiting_seconds: 120,
        }),
      },
    ],
    workers: [
      {
        user: 'alice',
        name: 'mac',
        slots_last_registered: 2,
        days: [
          { day: '2026-12-21', busy_seconds: 86400 },
          { day: '2026-12-22', busy_seconds: null },
        ],
      },
    ],
  });

describe('the dashboard', () => {
  beforeEach(() => {
    vi.useFakeTimers({ now: Date.parse('2026-12-22T10:00:00Z') });
    window.matchMedia = (query: string) =>
      ({
        matches: false,
        media: query,
        addEventListener: () => undefined,
        removeEventListener: () => undefined,
      }) as unknown as MediaQueryList;
    charts = [];
    // Most tests read the details of the cards; the switch Details has tests of its own.
    stored = new Map([[detailsKey, 'true']]);
    blocked = false;
    dispatcher = new Dispatcher();
    dispatcher.snapshot = state(10, { items: [item(1)] });
    dispatcher.trends = busy();
    // With those merged by hand both periods have enough items to be judged.
    dispatcher.figures = totals({
      merged: 6,
      merged_by_hand: 10,
      handovers: 3,
      median_lead_seconds: 3600,
      median_waited_for_start_seconds: 600,
      median_start_to_merged_seconds: 2400,
      cost: { usd: 3.5, sessions: 6, sessions_with_cost: 5 },
    });
    dispatcher.earlier = totals({
      merged: 4,
      merged_by_hand: 10,
      handovers: 3,
      cost: { usd: 5, sessions: 2, sessions_with_cost: 2 },
    });
  });

  afterEach(() => {
    TestBed.inject(Follower).stop();
    TestBed.resetTestingModule();
    document.body.innerHTML = '';
    chooseRegion('auto');
    vi.useRealTimers();
  });

  const status = () => page().querySelector('app-status-section')!;
  const tag = () => clean(status().querySelector('[role="status"]')!);
  const red = { repo: 'acme/shop', branch: 'main', commit: 'abcdef012', since: '2026-12-20T10:00:00Z' };

  it('begins with the status, which follows the state without a reload', async () => {
    await render();
    const first = page().querySelector('hx-page-header')!.nextElementSibling!;
    expect(first).toBe(status());
    expect(tag()).toBe('Runs well');
    expect(clean(status())).toContain('No target is set: only what waits now is judged.');
    expect(clean(status().querySelector('.now')!)).toBe('0 sessions run, 0 jobs wait, 0 slots are free.');
    expect(status().querySelector('ul')).toBeNull();
    // Only the judgment is announced.
    expect(page().querySelector('app-status-section [role="status"]')!.querySelector('li, .now')).toBeNull();

    dispatcher.snapshot = state(11, {
      items: [item(1)],
      red_bases: [red],
      read_at: '2026-12-22T10:00:15Z',
    });
    await settle(15_000);
    expect(tag()).toBe('Disturbed');
    const link = status().querySelector<HTMLAnchorElement>('li a')!;
    expect(clean(link)).toBe('1 red base, for 2 days');
    expect(link.href).toBe('https://github.com/acme/shop/commit/abcdef012');
  });

  it('leads from several rows of a kind to the control room, with the repository kept', async () => {
    dispatcher.snapshot = state(10, {
      items: [item(1, 'handover'), item(2, 'handover')],
    });
    await render('/dashboard?repo=acme/shop&days=30');
    const link = status().querySelector<HTMLAnchorElement>('li a')!;
    expect(clean(link)).toBe('2 handovers');
    link.click();
    // The code of the control room is loaded first.
    await vi.waitFor(() => expect(TestBed.inject(Router).url).toBe('/?repo=acme%2Fshop'));
  });

  it('leads from a missed target to its card, also after a change of the period', async () => {
    dispatcher.report = report({
      targets: [{ figure: 'handover_rate', target: 0.2, value: 0.5, result: 'missed' }],
    });
    await render();
    expect(tag()).toBe('Needs attention');
    const link = status().querySelector<HTMLAnchorElement>('li a')!;
    expect(clean(link)).toBe('Target missed: Handover rate is 50%; target: at most 20%');
    link.click();
    await settle(1);
    expect(document.activeElement!.id).toBe('target-handover-rate');
    expect(TestBed.inject(Router).url).toContain('#target-handover-rate');
    await select('days', 'Last 30 days');
    expect(tag()).toBe('Needs attention');
  });

  it('is unknown while the report cannot be read', async () => {
    dispatcher.reportAnswers.push(new Error('down'));
    await render();
    expect(tag()).toBe('Unknown');
    expect(clean(status())).toContain('The targets could not be read.');
    expect(clean(status())).not.toContain('No target is set');
  });

  it('is in the navigation', async () => {
    await render('/');
    const link = [...element.querySelectorAll<HTMLAnchorElement>('hx-nav-rail a')].find((a) =>
      (a.textContent + (a.getAttribute('title') ?? '')).includes('Dashboard'),
    )!;
    link.click();
    // The code of the page is loaded first.
    await vi.waitFor(() => expect(page()).not.toBeNull());
  });

  it('takes period and repository from the address', async () => {
    await render('/dashboard?days=30&repo=acme/shop');
    expect(chosen('days')).toBe('Last 30 days');
    expect(chosen('repo')).toBe('acme/shop');
    const query = asked('/v1/trends').at(-1)!;
    expect(query.get('repo')).toBe('acme/shop');
    expect(query.get('since')).toBe(ranges(Date.now(), 30).current.since);
    expect(query.get('time_zone')).toBeTruthy();
    expect(asked('/v1/totals').map((q) => q.get('repo'))).toEqual(['acme/shop', 'acme/shop']);
  });

  it('puts a chosen period and repository into the address', async () => {
    await render();
    expect(asked('/v1/trends').at(-1)!.get('since')).toBe(ranges(Date.now(), 7).current.since);

    await select('days', 'Last 30 days');
    await select('repo', 'acme/app');

    const url = TestBed.inject(Router).url;
    expect(url).toContain('days=30');
    expect(url).toContain('repo=acme%2Fapp');
    expect(asked('/v1/trends').at(-1)!.get('repo')).toBe('acme/app');

    await select('days', 'Last 7 days');
    expect(TestBed.inject(Router).url).not.toContain('days');
  });

  it('names the figures, each with the change against the period before', async () => {
    await render();
    expect(cards()).toEqual([
      'Merged | 6 | Better: up 2 from 4 in the 7 days before.',
      'Handed over | 3 | Neither better nor worse: the same as in the 7 days before.',
      'Lead time | No data | 7 days: 1 h | No change to show: no data for today.',
      'Wait time | No data | 7 days: 10 min | No change to show: no data for today.',
      'Delivery time | No data | 7 days: 40 min | No change to show: no data for today.',
      'Known cost | $3.50 | Better: down $1.50 from $5.00 in the 7 days before.',
    ]);
    expect(earlier()).toEqual(
      Array(3).fill('7 days: No change to show: no data for the 7 days before.'),
    );
    // The arrow goes with the words and is not read out.
    const arrows = [...page().querySelectorAll('.cards:not(app-figure-section .cards) .change')].map(
      (change) => change.querySelector('i')?.className ?? '',
    );
    expect(arrows).toEqual(['pi pi-arrow-up', '', '', '', '', 'pi pi-arrow-down']);
    expect(
      [...page().querySelectorAll('.change i')].every((i) => i.getAttribute('aria-hidden') === 'true'),
    ).toBe(true);
  });

  it('knows for each figure which way is good', async () => {
    dispatcher.figures = totals({
      merged: 2,
      merged_by_hand: 10,
      handovers: 5,
      median_lead_seconds: 7200,
      median_waited_for_start_seconds: 1200,
      median_start_to_merged_seconds: 4800,
      cost: { usd: 9, sessions: 6, sessions_with_cost: 6 },
    });
    dispatcher.earlier = totals({
      merged: 4,
      merged_by_hand: 10,
      handovers: 3,
      median_lead_seconds: 3600,
      median_waited_for_start_seconds: 600,
      median_start_to_merged_seconds: 2400,
      cost: { usd: 5, sessions: 4, sessions_with_cost: 2 },
    });
    await render();
    const changes = cards().map((c) => c.split(' | ').at(-1)!);
    const counted = [changes[0], changes[1], changes.at(-1)!];
    expect(counted.map((c) => c.split(' in ')[0])).toEqual([
      'Worse: down 2 from 4',
      'Worse: up 2 from 3',
      'Worse: up $4.00 from $5.00',
    ]);
    expect(changes.at(-1)).toContain('Then it was known for 2 of 4 sessions.');
    expect(earlier().map((c) => c.split(' in ')[0])).toEqual([
      '7 days: Worse: up 1 h from 1 h',
      '7 days: Worse: up 10 min from 10 min',
      '7 days: Worse: up 40 min from 40 min',
    ]);
  });

  it('shows today beside the period, and under Details the period against the one before', async () => {
    vi.setSystemTime(new Date(2026, 11, 22, 23, 59, 50));
    stored = new Map();
    dispatcher.trends = trends({
      days: [day('2026-12-22', { merged: 20, median_lead_seconds: 1080 })],
    });
    dispatcher.earlier = { ...dispatcher.earlier!, median_lead_seconds: 7200 };
    dispatcher.figures = { ...dispatcher.figures, p85_lead_seconds: 14400 };
    await render();
    const lead = () => page().querySelectorAll('.cards hx-stat-card')[2];
    const texts = (selector: string) => [...lead().querySelectorAll(selector)].map(clean);
    expect(cards()[2]).toBe('Lead time | 18 min | 7 days: 1 h | Better: down 70% against 7 days.');
    expect(texts('.today')).toEqual(['Today']);
    expect(texts('.earlier, .percentile')).toEqual([]);

    page().querySelector<HTMLInputElement>('input[name="details"]')!.click();
    await settle(1);
    expect(texts('.earlier, .percentile')).toEqual([
      '7 days: Better: down 1 h from 2 h in the 7 days before.',
      'Median; 85th percentile of 7 days: 4 h.',
    ]);

    // Past midnight, before the figures are read again.
    await settle(15_000);
    expect(cards()[2]).toBe(
      'Lead time | No data | 7 days: 1 h | No change to show: no data for today.',
    );
  });

  it('draws the course of the period in each card, with a text for screen readers', async () => {
    await render();
    const drawn = [...page().querySelectorAll('app-spark canvas')].map((c) =>
      [c.getAttribute('role'), c.getAttribute('aria-label')].join(' '),
    );
    // The days have no time of a delivery, so those cards draw nothing.
    expect(drawn).toEqual([
      'img Merged per day, 2 days: 2 on 12/21, 0 on 12/22, lowest 0, highest 2.',
      'img Handed over per day, 2 days: 1 on 12/21, 0 on 12/22, lowest 0, highest 1.',
      'img Known cost per day, 2 days: $1.50 on 12/21, $1.50 on 12/21, lowest $1.50, ' +
        'highest $1.50. Days without a value: 1.',
    ]);
    const lines = charts.filter((c) => !c.data.datasets[0]['label']);
    expect(lines.map((c) => c.data.datasets[0]['data'])).toEqual([
      [2, 0],
      [1, 0],
      [1.5, null],
    ]);
    // A single day between gaps shows as a point.
    expect(lines.map((c) => c.data.datasets[0]['pointRadius'])).toEqual([
      [0, 0],
      [0, 0],
      [2, 0],
    ]);
  });

  it('draws the daily medians of the times', async () => {
    dispatcher.trends = trends({
      days: [
        day('2026-12-21', { median_lead_seconds: 600 }),
        day('2026-12-22', { median_lead_seconds: 1200 }),
      ],
    });
    await render();
    expect(
      [...page().querySelectorAll('app-spark canvas')].map((c) => c.getAttribute('aria-label')),
    ).toContain(
      'Lead time median per day, 2 days: 10 min on 12/21, 20 min on 12/22, ' +
        'lowest 10 min, highest 20 min.',
    );
  });

  it('shows the 85th percentile beside the median of the three times', async () => {
    dispatcher.figures = totals({
      ...dispatcher.figures,
      p85_lead_seconds: 7200,
      p85_waited_for_start_seconds: 1200,
      p85_start_to_merged_seconds: 4800,
    });
    dispatcher.trends = {
      ...dispatcher.trends,
      repos: [
        {
          repo: 'acme/app',
          ...trendFigures({ median_lead_seconds: 600, p85_lead_seconds: 1800 }),
        },
      ],
    };
    await render();
    const beside = [...page().querySelectorAll('.cards hx-stat-card')]
      .filter((c) => c.querySelector('.percentile'))
      .map(
        (c) =>
          `${clean(c.querySelector('.period')!)} | ${clean(c.querySelector('.percentile')!)}`,
      );
    expect(beside).toEqual([
      '7 days: 1 h | Median; 85th percentile of 7 days: 2 h.',
      '7 days: 10 min | Median; 85th percentile of 7 days: 20 min.',
      '7 days: 40 min | Median; 85th percentile of 7 days: 1 h.',
    ]);
    expect(clean(page().querySelector('app-repo-table')!)).toContain(
      '10 min (85th percentile 30 min)',
    );
  });

  it('shows no percentile with a dispatcher that sends none', async () => {
    await render();
    expect(page().querySelector('.percentile')).toBeNull();
  });

  it('reads 90 days, and keeps them in the address', async () => {
    await render();
    await select('days', 'Last 90 days');
    expect(TestBed.inject(Router).url).toContain('days=90');
    expect(asked('/v1/trends').at(-1)!.get('since')).toBe(ranges(Date.now(), 90).current.since);
    expect(asked('/v1/totals').at(-1)!.get('since')).toBe(ranges(Date.now(), 90).before.since);
    expect(cards()[0]).toContain('in the 90 days before.');
  });

  it('takes 90 days from the address', async () => {
    await render('/dashboard?days=90');
    expect(chosen('days')).toBe('Last 90 days');
    const since = Date.parse(asked('/v1/report')[0].get('since')!);
    expect(since).toBe(Date.parse(ranges(Date.now(), 90).current.since));
  });

  it('shows the present time only with a dispatcher that does not split it', async () => {
    const older = <T extends object>(figures: T): T => {
      const out: Record<string, unknown> = { ...figures } as Record<string, unknown>;
      delete out['median_waited_for_start_seconds'];
      delete out['median_start_to_merged_seconds'];
      return out as T;
    };
    dispatcher.figures = older(dispatcher.figures);
    dispatcher.earlier = older(dispatcher.earlier!);
    dispatcher.trends = { ...dispatcher.trends, repos: dispatcher.trends.repos.map(older) };
    await render();

    expect(cards().map((c) => c.split(' | ')[0])).toEqual([
      'Merged',
      'Handed over',
      'Lead time',
      'Known cost',
    ]);
    expect(page().textContent).not.toContain('Wait time');
    expect(page().textContent).not.toContain('Delivery time');
    expect(page().querySelector('button[aria-label="About wait time"]')).toBeNull();
  });

  it('says where a period lacks data instead of a change', async () => {
    dispatcher.figures = totals({ merged: 1, handovers: 0 });
    dispatcher.earlier = totals();
    await render();
    expect(cards()).toEqual([
      'Merged | 1 | No change to show: no data for the 7 days before.',
      'Handed over | 0 | No change to show: no data for the 7 days before.',
      'Lead time | No data | 7 days: No data | No change to show: no data for today.',
      'Wait time | No data | 7 days: No data | No change to show: no data for today.',
      'Delivery time | No data | 7 days: No data | No change to show: no data for today.',
      'Known cost | No data | No change to show: no data for this period.',
    ]);
  });

  it('says that the cost is a lower bound and the share an estimate', async () => {
    await render();
    const note = () => clean(page().querySelector('.note')!);
    const start =
      'The cost is a lower bound: it is known for 5 of 6 sessions. ' +
      'The share of slots in use is an estimate: it is worked out with ' +
      'the slots of the last registration of each worker';
    expect(note()).toContain(`${start}. Today counts up to when the figures were read. Figures from `);

    await select('repo', 'acme/app');
    expect(note()).toContain(
      `${start}, and counts the sessions of this repository only. ` +
        'Today counts up to when the figures were read. Figures from ',
    );
  });

  it('does not say that the cost is a lower bound when it is known for every session', async () => {
    dispatcher.figures = {
      ...dispatcher.figures,
      cost: { usd: 4, sessions: 6, sessions_with_cost: 6 },
    };
    await render();
    const note = clean(page().querySelector('.note')!);
    expect(note).toContain('The cost is known for all 6 sessions. The share of slots in use');
    expect(note).not.toContain('lower bound');
  });

  it('shows the cost of a day in whole cents', async () => {
    dispatcher.trends = trends({
      days: [
        day('2026-12-22', {
          cost: {
            usd: 0.1 + 0.2 + 1.2345678,
            sessions: 3,
            sessions_with_cost: 3,
          },
        }),
      ],
    });
    await render();
    const table = page().querySelectorAll('app-trend-chart table')[1];
    expect(clean(table.querySelector('tbody td')!)).toBe('$1.53');
    const chart = charts.find((c) => c.data.datasets[0]['label'] === 'Known cost')!;
    expect(chart.data.datasets[0]['data']).toEqual([1.53]);
  });

  it('writes days, amounts and figures as a German browser has them, the words in English', async () => {
    vi.spyOn(navigator, 'languages', 'get').mockReturnValue(['de-DE']);
    vi.spyOn(navigator, 'language', 'get').mockReturnValue('de-DE');
    await render();

    expect(cards().at(-1)).toBe(
      'Known cost | 3,50 $ | Better: down 1,50 $ from 5,00 $ in the 7 days before.',
    );
    const [, cost, times] = [...page().querySelectorAll('app-trend-chart table')];
    expect(clean(cost.querySelector('tbody tr')!)).toContain('21.12.');
    expect(clean(cost.querySelector('tbody td')!)).toBe('1,50 $');
    expect(clean(times.querySelector('tbody td')!)).toBe('1,5');
    // The charts of the library write their ticks, also those of the small ones, by this.
    expect(charts.length).toBeGreaterThan(4);
    for (const chart of charts) {
      expect(chart.options).toMatchObject({ locale: 'de-DE' });
    }
    vi.restoreAllMocks();
  });

  it('writes anew at once, without a reload, when the region changes', async () => {
    await render();
    const value = () => clean(page().querySelectorAll('app-trend-chart table')[1].querySelector('tbody tr')!);
    expect(value()).toBe('12/21 $1.50');

    chooseRegion('de-DE');
    await settle();

    expect(value()).toBe('21.12. 1,50 $');
    expect(cards().at(-1)).toContain('3,50 $');
    // The axes and tooltips of the charts, also their days.
    expect(charts.length).toBeGreaterThan(4);
    for (const chart of charts) {
      expect(chart.options).toMatchObject({ locale: 'de-DE' });
    }
    expect(charts.some((c) => c.data.labels?.[0] === '21.12.')).toBe(true);
  });

  it('charts each day, with units and the values as a table', async () => {
    await render();
    const headings = [...page().querySelectorAll('app-trend-chart h2')].map(clean);
    expect(headings).toEqual([
      'Merged and handed over per day (items)',
      'Known cost per day (USD)',
      'Working and waiting time per day (hours)',
      'Share of slots in use per worker (percent, estimate)',
    ]);
    const tables = [...page().querySelectorAll('app-trend-chart table')].map((table) =>
      [...table.querySelectorAll('tr')].map((row) => [...row.children].map(clean).join(' ')),
    );
    expect(tables[0]).toEqual(['Day Merged Handed over', '12/21 2 1', '12/22 0 0']);
    expect(tables[1]).toEqual(['Day Known cost', '12/21 $1.50', '12/22 missing']);
    expect(tables[2]).toEqual(['Day Working Waiting', '12/21 1.5 0.5', '12/22 missing missing']);
    expect(tables[3][0]).toBe('Day alice / mac');
    expect(tables[3][2]).toBe('12/22 no session');
    // The table is reached with the keyboard.
    for (const region of page().querySelectorAll('app-trend-chart .values')) {
      expect(region.getAttribute('tabindex')).toBe('0');
    }
    expect(page().querySelectorAll('app-trend-chart summary')).toHaveLength(4);
    expect(page().querySelectorAll('app-trend-chart canvas[aria-label]')).toHaveLength(4);
  });

  it('leaves colors to the theme and tells the lines apart by more', async () => {
    await render();
    const of = (label: string) => charts.find((c) => c.data.datasets[0]['label'] === label)!;
    const [deliveries, cost, times] = [of('Merged'), of('Known cost'), of('Working')];
    expect(cost.type).toBe('bar');
    for (const chart of [deliveries, times]) {
      const [first, second] = chart.data.datasets;
      expect(first['pointStyle']).not.toBe(second['pointStyle']);
      expect(first['borderDash']).not.toEqual(second['borderDash']);
    }
    for (const dataset of charts.flatMap((c) => c.data.datasets).filter((d) => d['label'])) {
      expect(dataset).not.toHaveProperty('borderColor');
      expect(dataset).not.toHaveProperty('backgroundColor');
    }
    // hx-chart themes no axis title, so its color is read from the token at each update.
    const style = document.documentElement.style;
    for (const color of ['rgb(1, 2, 3)', 'rgb(4, 5, 6)']) {
      style.setProperty('--h-text-muted-color', color);
      // The small charts of the cards have no axis.
      for (const chart of charts.filter((c) => c.data.datasets[0]['label'])) {
        expect(chart.options.scales.y.title.color()).toBe(color);
      }
      // The small charts of the cards have the color of muted text, not the accent of the theme.
      const small = charts.filter((c) => !c.data.datasets[0]['label']);
      expect(small.length).toBeGreaterThan(0);
      for (const { data } of small) {
        for (const key of ['borderColor', 'backgroundColor']) {
          const read = data.datasets[0][key] as () => string;
          // The color of the host is inherited from the root.
          expect(read()).toBe(color);
        }
      }
    }
    style.removeProperty('--h-text-muted-color');
  });

  it('names the figures per repository and sorts by each of them', async () => {
    await render();
    expect(names()).toEqual(['acme/app', 'acme/shop']);
    header('Repository').click();
    await settle();
    expect(names()).toEqual(['acme/shop', 'acme/app']);
    const first: Record<string, string> = {
      Merged: 'acme/shop',
      'Merged by hand': 'acme/shop',
      'Handed over': 'acme/app',
      'Lead time': 'acme/app',
      'Wait time': 'acme/app',
      'Delivery time': 'acme/app',
      'Known cost': 'acme/shop',
      Working: 'acme/shop',
      Waiting: 'acme/shop',
    };
    for (const [title, repo] of Object.entries(first)) {
      header(title).click();
      await settle();
      expect(names()[0], title).toBe(repo);
      expect(header(title).getAttribute('aria-label')).toBe(`Sort by ${title}, descending`);
    }
    // Turned around, a figure without data still comes last.
    header('Waiting').click();
    await settle();
    expect(names()).toEqual(['acme/shop', 'acme/app']);
  });

  it('has a column per figure in the grid, and a link for the items of a count', async () => {
    await render();
    const table = page().querySelector('app-repo-table ag-grid-angular')!;
    expect(table.getAttribute('aria-label')).toBe('Figures per repository');
    expect([...table.querySelectorAll('button[data-sort]')].map(clean)).toEqual([
      'Repository',
      'Merged',
      'Merged by hand',
      'Handed over',
      'Lead time',
      'Wait time',
      'Delivery time',
      'Known cost',
      'Working',
      'Waiting',
    ]);
    const link = table.querySelector('[col-id="Merged"] a')!;
    expect(link.getAttribute('href')).toContain('/items?');
    expect(link.getAttribute('href')).toContain('outcome=merged');
  });

  it('turns a sorted column around again and again, and never leaves it unsorted', async () => {
    await render();
    const sorted = () => header('Merged').getAttribute('aria-label');
    const seen: (string | null)[] = [];
    for (let i = 0; i < 4; i++) {
      header('Merged').click();
      await settle();
      seen.push(sorted());
    }
    const down = 'Sort by Merged, descending';
    const up = 'Sort by Merged, ascending';
    expect(seen).toEqual([down, up, down, up]);
    expect(names()).toEqual(['acme/app', 'acme/shop']);
    for (let i = 0; i < 3; i++) {
      header('Repository').click();
      await settle();
    }
    expect(header('Repository').getAttribute('aria-label')).toBe('Sort by Repository, ascending');
  });

  it('sets the filter by the name of a repository', async () => {
    await render();
    page().querySelector<HTMLElement>('app-repo-table [data-repo]')!.click();
    await settle(1);
    expect(TestBed.inject(Router).url).toContain('repo=acme%2Fapp');
  });

  it('sets the filter by a row of the table', async () => {
    await render();
    page().querySelector<HTMLElement>('app-repo-table [col-id="Waiting"].ag-cell')!.click();
    await settle(1);
    expect(TestBed.inject(Router).url).toContain('repo=acme%2Fapp');
    expect(asked('/v1/trends').at(-1)!.get('repo')).toBe('acme/app');
  });

  it('has a text of its own for an empty period', async () => {
    dispatcher.trends = trends({ days: [day('2026-12-22')] });
    dispatcher.figures = totals();
    await render();
    expect(clean(page())).toContain('Nothing happened in these 7 days');
    expect(clean(page().querySelector('[role="status"] hx-empty-state')!)).toContain(
      'Nothing happened in these 7 days',
    );
    expect(clean(page())).not.toContain('did not run');
    expect(page().querySelector('app-trend-chart')).toBeNull();
    expect(cards()[0]).toContain('No data');
  });

  it('has a text of its own for a period in which partition did not run', async () => {
    dispatcher.trends = trends({
      days: [day('2026-12-22', { waiting_seconds: 60, working_seconds: 0 })],
    });
    await render();
    expect(clean(page())).toContain('partition did not run in these 7 days');
    expect(clean(page())).not.toContain('Nothing happened');
  });

  it('says of an empty period of one repository only what holds for it', async () => {
    dispatcher.trends = trends({ days: [day('2026-12-22')] });
    dispatcher.figures = totals();
    await render('/dashboard?repo=acme/app');
    expect(clean(page())).toContain(
      'Nothing happened for acme/app in these 7 days: ' +
        'none of its items was open and no session ran for it.',
    );
    expect(clean(page())).not.toContain('no item was open');
    expect(clean(page())).not.toContain('did not run');
  });

  it('does not say of one repository without a session that partition did not run', async () => {
    dispatcher.trends = trends({
      days: [day('2026-12-22', { waiting_seconds: 60, working_seconds: 0 })],
    });
    await render('/dashboard?repo=acme/app');
    expect(clean(page())).toContain(
      'No session ran for acme/app in these 7 days. What is shown happened without one.',
    );
    expect(clean(page())).not.toContain('did not run');
    expect(clean(page())).not.toContain('Nothing happened');
  });

  it('has a text of its own for an answer that fails, and reads again', async () => {
    dispatcher.trendAnswers.push(Dispatcher.answer({}, 500));
    await render();
    expect(clean(page())).toContain('The figures could not be read.');
    expect(clean(page())).not.toContain('Nothing happened');
    expect(page().querySelector('hx-stat-card')).toBeNull();
    expect(page().querySelector('app-figure-section')).toBeNull();

    await settle(60_000);
    await settle(1);
    expect(clean(page())).not.toContain('could not be read');
    expect(cards()).toHaveLength(6);
  });

  it('keeps what was read when a later read fails', async () => {
    await render();
    dispatcher.trendAnswers.push(new Error('offline'));
    await settle(60_000);
    expect(clean(page())).toContain('The figures could not be read.');
    expect(cards()).toHaveLength(6);
  });

  describe('a figure of the dashboard', () => {
    const merged = (number: number, at: string, repo = 'acme/shop') =>
      reportItem({ repo, number, outcome: 'merged', merged_at: at });
    const items = [
      merged(1, '2026-12-21T12:00:00Z'),
      merged(2, '2026-12-21T12:00:00Z'),
      merged(3, '2026-12-22T09:00:00Z', 'acme/app'),
      reportItem({
        number: 4,
        outcome: 'handed over',
        // Two handovers of one item.
        handed_over_at: ['2026-12-21T12:00:00Z', '2026-12-22T09:00:00Z'],
      }),
    ];
    const figures = { merged: 3, handovers: 2, cost: { usd: 1, sessions: 1, sessions_with_cost: 1 } };

    beforeEach(() => {
      dispatcher.report = report({ items });
      dispatcher.figures = totals(figures);
      dispatcher.trends = trends({
        days: [
          day('2026-12-21', { ...figures, merged: 2, handovers: 1, working_seconds: 60 }),
          day('2026-12-22', { merged: 1, handovers: 1 }),
        ],
        repos: [{ repo: 'acme/shop', ...trendFigures({ merged: 2, handovers: 2 }) }],
      });
    });

    const link = (name: string) =>
      page().querySelector<HTMLAnchorElement>(`a[aria-label="${name}"]`)!;
    const followed = async (a: HTMLAnchorElement) => {
      a.click();
      // The code of the items page is loaded first.
      await vi.dynamicImportSettled();
      await settle(1);
      await settle(1);
    };
    const address = () => new URL(TestBed.inject(Router).url, origin);
    const listed = () =>
      [...element.querySelectorAll('app-period-items [data-item]')]
        .map((e) => e.getAttribute('data-item'))
        .sort();
    const period = () => ranges(Date.now(), 7).current;

    it.each([
      ['Merged: show 3 items', 'merged', ['acme/app#3', 'acme/shop#1', 'acme/shop#2']],
      ['Handed over: show 1 item', 'handed_over', ['acme/shop#4']],
    ])('%s: links to /items with the period and the outcome', async (name, outcome, keys) => {
      await render();
      await followed(link(name));
      expect(address().pathname).toBe('/items');
      expect(Object.fromEntries(address().searchParams)).toEqual({ ...period(), outcome });
      expect(listed()).toEqual(keys);
    });

    it('keeps the repository and drops the days in the address', async () => {
      await render('/dashboard?days=30&repo=acme/shop');
      await followed(link('Merged: show 3 items'));
      expect(Object.fromEntries(address().searchParams)).toEqual({
        ...ranges(Date.now(), 30).current,
        outcome: 'merged',
        repo: 'acme/shop',
      });
    });

    it('has no link where there is nothing to list, and none for cost or times', async () => {
      dispatcher.figures = totals({ ...figures, handovers: 0 });
      await render();
      const links = [...page().querySelectorAll('hx-stat-card a')]
        .filter((a) => !a.closest('app-figure-section'))
        .map(clean);
      expect(links).toEqual(['Show 3 items']);
    });

    it('links without a number when the items cannot be read, and shows the figures', async () => {
      dispatcher.reportAnswers.push(new Error('down'));
      await render();
      expect(cards()[0]).toContain('Merged | 3');
      expect(link('Merged: show the items').textContent).toContain('Show the items');
    });

    it('links a count of a repository in its row, without filtering the dashboard', async () => {
      await render();
      const handed = link('acme/shop: 2 handed over, show 1 item');
      expect(handed.textContent!.trim()).toBe('2');
      await followed(handed);
      expect(Object.fromEntries(address().searchParams)).toEqual({
        ...period(),
        outcome: 'handed_over',
        repo: 'acme/shop',
      });
      expect(listed()).toEqual(['acme/shop#4']);
    });

    it('links a day of a chart to the items of that day, by the keyboard', async () => {
      await render();
      const chart = page().querySelector('app-trend-chart')!;
      // The table of values: its summary and its links take the focus.
      chart.querySelector('details')!.open = true;
      const of = chart.querySelector<HTMLAnchorElement>('a[aria-label="Items of 12/21"]')!;
      expect(of.getAttribute('href')).toContain('since=');
      of.focus();
      expect(document.activeElement).toBe(of);
      await followed(of);
      expect(Object.fromEntries(address().searchParams)).toEqual(dayRange('2026-12-21'));
    });

    it('links every chart by its day, and a count of a day to its items', async () => {
      await render();
      for (const chart of page().querySelectorAll('app-trend-chart')) {
        expect(chart.querySelectorAll('tbody th a')).toHaveLength(2);
      }
      await followed(link('12/21: 2 merged, show 2 items'));
      expect(Object.fromEntries(address().searchParams)).toEqual({
        ...period(),
        outcome: 'merged',
        day: '2026-12-21',
      });
      expect(listed()).toEqual(['acme/shop#1', 'acme/shop#2']);
    });

    it('names a count of a day by its figure, also where its items are fewer or not read', async () => {
      dispatcher.report = report({
        items: [
          reportItem({
            number: 4,
            outcome: 'handed over',
            // Both handovers on one day.
            handed_over_at: ['2026-12-21T12:00:00Z', '2026-12-21T13:00:00Z'],
          }),
        ],
      });
      dispatcher.trends = trends({
        days: [day('2026-12-21', { ...figures, merged: 0, handovers: 2, working_seconds: 60 })],
      });
      await render();
      expect(link('12/21: 2 handed over, show 1 item').textContent!.trim()).toBe('2');

      dispatcher.reportAnswers.push(new Error('down'));
      await settle(60_000);
      await settle(1);
      expect(link('12/21: 2 handed over, show the items').textContent!.trim()).toBe('2');
    });

    it('opens the items of the day of a clicked point of a chart', async () => {
      await render();
      const chart = page().querySelector('app-trend-chart')!;
      const component = TestBed.inject(Router);
      const pick = chart.querySelector('hx-chart')!;
      const debug = fixtureOf.debugElement.query((d) => d.nativeElement === pick);
      debug.triggerEventHandler('dataSelect', { element: { datasetIndex: 1, index: 1 } });
      // The code of the items page is loaded first.
      await vi.dynamicImportSettled();
      await settle(1);
      await settle(1);
      expect(Object.fromEntries(new URL(component.url, origin).searchParams)).toEqual({
        ...period(),
        outcome: 'handed_over',
        day: '2026-12-22',
      });
      expect(listed()).toEqual(['acme/shop#4']);
    });

    it('links to all items of the period', async () => {
      await render();
      await followed(
        [...page().querySelectorAll('a')].find((a) => clean(a) === 'Items of the period')!,
      );
      expect(Object.fromEntries(address().searchParams)).toEqual(period());
      expect(listed()).toHaveLength(4);
    });

    it('links the counts of quality and disturbances to their items, and no other figure', async () => {
      dispatcher.report = report({
        items: [
          reportItem({ number: 1, reverted: true }),
          // Two conflicts of one item.
          reportItem({ number: 2, conflicts: 2 }),
          reportItem({ number: 3, lease_losses: 1 }),
          reportItem({ number: 4, handed_over_at: ['2026-12-21T12:00:00Z'] }),
        ],
        reverted: 1,
        conflicts: 2,
        lease_losses: 1,
        repair_sessions: 1,
      });
      await render();
      const names = [...page().querySelectorAll('app-figure-section a')].map((a) =>
        a.getAttribute('aria-label'),
      );
      expect(names).toEqual([
        'Reverted merges: show 1 item',
        'Handover rate: show 1 item',
        'Conflicts: show 1 item',
        'Lease losses: show 1 item',
      ]);
      await followed(link('Conflicts: show 1 item'));
      expect(Object.fromEntries(address().searchParams)).toEqual({
        ...period(),
        outcome: 'conflicts',
      });
      expect(listed()).toEqual(['acme/shop#2']);
    });
  });

  /** The cards of a section, by label: value, change, what it counts and reasons. */
  const section = (title: string) => {
    const found = [...page().querySelectorAll('app-figure-section')].find(
      (s) => clean(s.querySelector('h2')!) === title,
    )!;
    return Object.fromEntries(
      [...found.querySelectorAll('hx-stat-card')].map((card) => {
        const part = (selector: string) => clean(card.querySelector(selector)!);
        return [
          part('.hx-stat-card-label'),
          {
            value: part('.hx-stat-card-value'),
            change: part('.change'),
            counts: part('.counts'),
            text: clean(card),
            reasons: [...card.querySelectorAll('li')].map(clean),
          },
        ];
      }),
    );
  };

  const worked = (more: Parameters<typeof report>[0] = {}) =>
    report({
      merged: 4,
      items: [
        reportItem({
          repo: 'acme/app',
          number: 1,
          outcome: 'merged',
          lead_seconds: 60,
          sessions: { implement: 1 },
          cost_usd: 1,
          sessions_without_cost: 0,
          review_rounds: 1,
        }),
      ],
      ...more,
    });

  const wait = (
    part: 'waited_for_first_session' | 'waited_for_worker',
    reason: string,
    share: number,
  ) => ({ part, reason, share, mean_seconds: 60, median_seconds: 60 });

  const measured = () => {
    dispatcher.report = worked({
      merged_by_hand: 10,
      handovers: 3,
      conflicts: 2,
      reverted: 1,
      repair_sessions: 1,
      stopped_sessions: 2,
      lease_losses: 0,
      faults_after_merge: 1,
      bases: [
        { repo: 'acme/app', red_times: 1, red_seconds: 3600, red_at_end: false },
        { repo: 'acme/shop', red_times: 2, red_seconds: 1800, red_at_end: false },
      ],
      flaky_checks: [{ repo: 'acme/app', check: 'verify', commits: ['0123abc'], fix_sessions: 0 }],
      median_waited_for_first_session_seconds: 3600,
      wait_reasons: [
        wait('waited_for_first_session', 'no_free_slot', 0.5),
        wait('waited_for_first_session', 'unknown', 0.25),
        wait('waited_for_first_session', 'slot_limit', 0.15),
        wait('waited_for_first_session', 'queued', 0.1),
        wait('waited_for_worker', 'paused', 1),
      ],
      rates: {
        first_round_reviews: 4,
        first_round_approvals: 3,
        first_round_approval_share: 0.75,
        review_rounds_per_item: 1.5,
        new_findings_per_merged_item: [{ kind: 'test-missing', findings_per_merged_item: 0.5 }],
        handover_rate: 0.3,
        handover_codes: [
          { code: 'session_failed', count: 4 },
          { code: 'unknown', count: 3 },
          { code: 'a_new_code', count: 2 },
          { code: 'base_red', count: 1 },
        ],
        faults_per_merged_item: 0.25,
        cost_usd_per_merged_item: 0.75,
        cost_per_merged_item_coverage: { known_sessions: 3, sessions: 4 },
      },
    });
    dispatcher.earlierReport = worked({
      merged_by_hand: 10,
      median_waited_for_first_session_seconds: 7200,
      conflicts: 2,
      reverted: 0,
      lease_losses: 1,
      rates: {
        first_round_reviews: 2,
        first_round_approvals: 1,
        first_round_approval_share: 0.5,
        review_rounds_per_item: 1,
        new_findings_per_merged_item: [{ kind: 'design', findings_per_merged_item: 1 }],
        handover_rate: 0.5,
        faults_per_merged_item: 0,
        cost_usd_per_merged_item: 1,
        cost_per_merged_item_coverage: { known_sessions: 1, sessions: 2 },
      },
    });
  };

  it('shows no section of targets without one', async () => {
    measured();
    await render();
    expect(page().querySelector('app-target-section')).toBeNull();
  });

  it('shows the targets above the other figures, each with its result in words', async () => {
    measured();
    dispatcher.report = report({
      targets: [
        { figure: 'lead_p85', target: 129600, value: 129601, result: 'missed' },
        { figure: 'handover_rate', target: 0.2, value: 0.125, result: 'met' },
        { figure: 'conflicts_per_merged_item', target: 0.1, value: 0.5, result: 'too_few_items' },
        { figure: 'release_success_rate', target: 0.95, value: null, result: 'no_data', releases: 0 },
      ],
    });
    await render();
    const targets = page().querySelector('app-target-section')!;
    expect(targets.querySelector('h2')?.textContent).toBe('Targets');
    const cards = [...targets.querySelectorAll('hx-stat-card')].map((card) =>
      card.textContent!.replace(/\s+/g, ' ').trim(),
    );
    const expected = [
      ['Lead time, 85th percentile', '36 h', 'Missed', 'At most 36 h'],
      ['Handover rate', '12.5%', 'Met', 'At most 20%'],
      ['Conflicts per merged item', '0.5', 'Too few items to tell', 'At most 0.1'],
      ['Release success rate', 'No data', 'At least 95%', '0 releases behind it.'],
    ];
    expect(cards.length).toBe(4);
    expected.forEach((texts, i) => texts.forEach((text) => expect(cards[i]).toContain(text)));
    expect(
      [...targets.querySelectorAll('hx-tag')].map((e) => /hx-tag-(success|danger|secondary)/.exec(e.outerHTML)?.[1]),
    ).toEqual(['danger', 'success', 'secondary', 'secondary']);
    // Words and an icon, not color alone.
    expect(
      [...targets.querySelectorAll('hx-tag .pi')].map((i) => i.classList[i.classList.length - 1]),
    ).toEqual(['pi-times-circle', 'pi-check', 'pi-question-circle', 'pi-minus-circle']);
    const first = page().querySelector('app-target-section, .cards')!;
    expect(first.tagName).toBe('APP-TARGET-SECTION');
  });

  it('shows the figures of quality, each in words against the period before', async () => {
    measured();
    await render();
    const quality = section('Quality');
    const rows = Object.entries(quality).map(([label, f]) => [label, f.value, f.change]);
    const before = 'in the 7 days before.';
    expect(rows).toEqual([
      ['First-pass rate', '75%', `Better: up from 50% ${before}`],
      ['Review rounds', '1.5', `Worse: up from 1 ${before}`],
      ['Findings per item', '0.5', `Better: down from 1 ${before}`],
      ['Escaped faults', '0.25', `Worse: up from 0 ${before}`],
      ['Reverted merges', '1', `Worse: up from 0 ${before}`],
      [
        'Cost per item',
        '$0.75',
        `Better: down from $1.00 ${before} Then it was known for 1 of 2 sessions.`,
      ],
    ]);
    expect(quality['First-pass rate'].counts).toContain('approved: 3 of 4.');
    expect(quality['Escaped faults'].counts).toContain(': 1 fault.');
    for (const figure of Object.values(quality)) {
      expect(figure.counts.length).toBeGreaterThan(20);
    }
    const arrows = [...page().querySelectorAll('app-figure-section')[0].querySelectorAll('.change')];
    expect(arrows.map((c) => c.querySelector('i')?.className)).toEqual(
      ['up', 'up', 'down', 'up', 'up', 'down'].map((way) => `pi pi-arrow-${way}`),
    );
  });

  it('says for how many sessions the cost per merged item is known', async () => {
    measured();
    await render();
    expect(section('Quality')['Cost per item'].counts).toBe(
      'The known cost of the sessions of the merged items, divided by their number; ' +
        'known for 3 of 4 sessions, so it is a lower bound.',
    );
  });

  const waitCard = () =>
    [...page().querySelectorAll('hx-stat-card')].filter(
      (c) => clean(c.querySelector('.hx-stat-card-label')!) === 'Wait time',
    );

  it('has the wait once, with its most frequent reasons under Details', async () => {
    measured();
    dispatcher.figures = totals({
      ...dispatcher.figures,
      median_waited_for_start_seconds: 600,
      median_start_to_merged_seconds: 2400,
    });
    await render();
    expect(waitCard()).toHaveLength(1);
    expect([...waitCard()[0].querySelectorAll('li')].map(clean)).toEqual([
      'No suitable worker has a free slot. (50%)',
      'No reason was recorded. (25%)',
      'A suitable worker is held back by the limit of its slots. (15%)',
    ]);
    expect(page().textContent).not.toContain('Median wait for the first session');
  });

  it('shows the wait without reasons until the report is there', async () => {
    measured();
    dispatcher.figures = totals({
      ...dispatcher.figures,
      median_waited_for_start_seconds: 600,
      median_start_to_merged_seconds: 2400,
    });
    // The answers of both periods never come.
    const never = () => new Promise<Response>(() => {}) as unknown as Response;
    dispatcher.reportAnswers.push(never(), never());
    await render();
    expect(clean(waitCard()[0].querySelector('.period')!)).toBe('7 days: 10 min');
    expect(waitCard()[0].querySelector('li')).toBeNull();
  });

  it('shows the disturbances with the most frequent reasons of a handover', async () => {
    measured();
    await render();
    const found = section('Disturbances');
    const before = 'in the 7 days before.';
    expect(Object.entries(found).map(([label, f]) => [label, f.value, f.change])).toEqual([
      ['Handover rate', '30%', `Better: down from 50% ${before}`],
      ['Conflicts', '2', 'Neither better nor worse: the same as in the 7 days before.'],
      ['Repair sessions', '1', `Worse: up from 0 ${before}`],
      ['Stopped sessions', '2', `Worse: up from 0 ${before}`],
      ['Lease losses', '0', `Better: down from 1 ${before}`],
      ['Time a base was red', '1 h', `Worse: none was seen ${before}`],
      ['Flaky checks', '1', `Worse: none was seen ${before}`],
    ]);
    expect(found['Handover rate'].reasons).toEqual([
      'A session failed. (4)',
      'No reason code was recorded. (3)',
      'a_new_code (2)',
    ]);
    expect(found['Handover rate'].counts).toContain('Handovers in the period: 3.');
    for (const figure of Object.values(found)) {
      expect(figure.counts.length).toBeGreaterThan(20);
    }
  });

  it('says that a figure has no data instead of showing 0', async () => {
    await render();
    const all = { ...section('Quality'), ...section('Disturbances') };
    expect(Object.keys(all)).toContain('Findings per item');
    for (const [label, figure] of Object.entries(all)) {
      expect(figure.value, label).toBe('No data');
      expect(figure.change, label).toBe('No comparison: no data for this period.');
      expect(figure.reasons, label).toEqual([]);
    }
  });

  it('has no data for sessions and reviews where none ran, and says so of before', async () => {
    dispatcher.report = report({ rates: { review_rounds_per_item: 0, handover_rate: 0 } });
    dispatcher.earlierReport = report();
    await render();
    const all = { ...section('Quality'), ...section('Disturbances') };
    expect(all['Review rounds'].value).toBe('No data');
    expect(all['Stopped sessions'].value).toBe('No data');
    expect(all['Lease losses'].value).toBe('No data');
    expect(all['Conflicts'].value).toBe('0');
    expect(all['Conflicts'].change).toBe(
      'No comparison: no data for the 7 days before.',
    );
  });

  const handedOver = (codes: [string, number][]) => {
    measured();
    dispatcher.report.rates.handover_codes = codes.map(([code, count]) => ({ code, count }));
  };

  it('says how many handovers were by rule and names those after the others', async () => {
    handedOver([
      ['protected_path', 50],
      ['session_failed', 40],
      ['workflow_files', 20],
      ['unknown', 30],
      ['person_merges', 3],
      ['a_new_code', 8],
      ['base_red', 5],
    ]);
    await render();
    const card = section('Disturbances')['Handover rate'];
    expect(card.counts).toContain('73 by rule, 83 for another reason.');
    const reasons = card.reasons.map((r) => r.slice(r.lastIndexOf('(')));
    // Three of those not by rule, then all by rule.
    expect(reasons).toEqual(['(40)', '(30)', '(8)', '(50)', '(20)', '(3)']);
    expect(card.reasons.slice(0, 3)).toEqual([
      'A session failed. (40)',
      'No reason code was recorded. (30)',
      'a_new_code (8)',
    ]);
    expect(card.text).toMatch(/Most frequent reasons:.*By rule:.*protected path/);
    // The rate and its comparison are of all handovers.
    expect([card.value, card.change]).toEqual(['30%', 'Better: down from 50% in the 7 days before.']);
  });

  it('has no list of other reasons where every handover was by rule', async () => {
    handedOver([['workflow_files', 2]]);
    await render();
    const card = section('Disturbances')['Handover rate'];
    expect(card.counts).toContain('2 by rule, 0 for another reason.');
    expect(card.text).toContain('By rule:');
    expect(card.text).not.toContain('Most frequent reasons:');
  });

  const conflictsOf = (now: number | null, then: number | null) => {
    measured();
    dispatcher.report.conflicts = 296;
    dispatcher.report.items = [reportItem({ repo: 'acme/app', number: 1, conflicts: 2 })];
    dispatcher.report.rates.conflicts_per_merged_item = now;
    dispatcher.earlierReport!.rates.conflicts_per_merged_item = then;
  };

  const conflictsCard = () => section('Disturbances')['Conflicts per merged item'];

  it('shows the conflicts per merged item, with the number and its items below', async () => {
    conflictsOf(0.29, 0.5);
    await render();
    const card = conflictsCard();
    expect([card.value, card.change]).toEqual([
      '0.29',
      'Better: down from 0.5 in the 7 days before.',
    ]);
    expect(card.counts).toContain('found before a review or at a merge: 296.');
    expect(card.text).toContain('Show 1 item');
    expect(section('Disturbances')['Conflicts']).toBeUndefined();
  });

  it('has no conflicts per merged item without a merged item, but their number', async () => {
    conflictsOf(null, 0.5);
    await render();
    expect(conflictsCard().value).toBe('No data');
    expect(conflictsCard().counts).toContain(': 296.');
  });

  it('does not compare the conflicts with a period that lacks the figure', async () => {
    conflictsOf(0.29, null);
    delete dispatcher.earlierReport!.rates.conflicts_per_merged_item;
    await render();
    expect(conflictsCard().change).toBe('No comparison: no data for the 7 days before.');
  });

  it('shows the number of conflicts where the dispatcher does not send the figure', async () => {
    measured();
    await render();
    const found = section('Disturbances');
    expect(found['Conflicts'].value).toBe('2');
    expect(found['Conflicts'].counts).toBe(
      'Conflicts with the base, found before a review or at a merge.',
    );
    expect(found['Conflicts per merged item']).toBeUndefined();
  });

  const redBase = (repo: string, red_seconds: number, red_at_end = false) => ({
    repo,
    red_times: 1,
    red_seconds,
    red_at_end,
  });

  it('shows the longest time of one red base and the repositories with the most', async () => {
    measured();
    dispatcher.report.bases = [
      redBase('acme/a', 600),
      redBase('acme/b', 7200, true),
      redBase('acme/c', 3600),
      redBase('acme/d', 60),
    ];
    dispatcher.earlierReport!.bases = [redBase('acme/a', 3600), redBase('acme/b', 5400)];
    await render();
    const card = section('Disturbances')['Time a base was red'];
    expect([card.value, card.change]).toEqual([
      '2 h',
      'Worse: up from 1.5 h in the 7 days before.',
    ]);
    expect(card.reasons).toEqual(['acme/b: 2 h, still red', 'acme/c: 1 h', 'acme/a: 10 min']);
    expect(card.text).toContain('1 more repository.');
  });

  it('shows the red base of the repository of the filter', async () => {
    measured();
    dispatcher.report.bases = [redBase('acme/shop', 1800, true)];
    await render('/dashboard?repo=acme/shop');
    expect(asked('/v1/report').map((q) => q.get('repo'))).toEqual(['acme/shop', 'acme/shop']);
    const card = section('Disturbances')['Time a base was red'];
    expect(card.value).toBe('30 min');
    expect(card.reasons).toEqual(['acme/shop: 30 min, still red']);
    expect(card.text).not.toContain('more repositor');
  });

  it('says that no red base was seen where there is none', async () => {
    measured();
    dispatcher.report.bases = [];
    await render();
    const card = section('Disturbances')['Time a base was red'];
    expect(card.value).toBe('None seen');
    expect(card.reasons).toEqual([]);
  });

  const ended = (number: number, step: string, more = {}) => ({
    repo: 'acme/shop',
    number,
    step,
    requested_at: '2026-12-21T08:00:00Z',
    ended_at: '2026-12-21T09:00:00Z',
    duration_seconds: 3600,
    ...more,
  });

  const releaseFigures = (more: Partial<ReadReleaseFigures> = {}): ReadReleaseFigures => ({
    released: 0,
    failed: 0,
    stopped: 0,
    empty: 0,
    success_rate: null,
    median_lead_seconds: null,
    ...more,
  });

  const releases = () => page().querySelector('app-release-section')!;

  /** The class of the color of each change under `selector`, '' without one. */
  const tones = (selector: string) =>
    [...page().querySelectorAll(`${selector} .change`)].map(
      (change) => change.querySelector('.better, .worse')?.className ?? '',
    );
  const top = '.cards:not(app-figure-section .cards)';

  const compared = (now: number, then: number) => {
    const figures = (merged: number, handovers: number, lead: number, usd: number) =>
      totals({
        merged,
        handovers,
        median_lead_seconds: lead,
        cost: { usd, sessions: 6, sessions_with_cost: 6 },
      });
    dispatcher.figures = figures(now, 2, 1800, 9);
    dispatcher.earlier = figures(then, 4, 3600, 5);
  };

  it('colors arrow and word of a change, and never the value', async () => {
    compared(20, 10);
    dispatcher.figures = { ...dispatcher.figures, median_waited_for_start_seconds: 1200 };
    dispatcher.earlier = { ...dispatcher.earlier!, median_waited_for_start_seconds: 600 };
    await render();
    // Merged and the known cost depend on how much work there was.
    expect(tones(top)).toEqual(['', 'better', '', '', '', '']);
    expect(tones('.cards .earlier')).toEqual([]);
    const past = [...page().querySelectorAll('.cards .earlier .better, .cards .earlier .worse')];
    expect(past.map((e) => e.className)).toEqual(['better', 'worse']);
    const colored = [...page().querySelectorAll(`${top} .change .better, ${top} .change .worse`)];
    expect(colored.map((e) => [clean(e), e.querySelector('i')?.className])).toEqual([
      ['Better', 'pi pi-arrow-down'],
    ]);
    expect(page().querySelector('.hx-stat-card-value .better, .hx-stat-card-value .worse')).toBeNull();
    expect(cards()[0]).toBe('Merged | 20 | Better: up 10 from 10 in the 7 days before.');
    expect(cards()[5]).toContain('Worse: up $4.00');
  });

  /** The arrows of the changes under `selector`. */
  const arrowsOf = (selector: string) => [...page().querySelectorAll(`${selector} .change i`)];

  it.each([
    [9, 20],
    [20, 9],
  ])('judges nothing with %i merged items after %i', async (now, then) => {
    compared(now, then);
    await render();
    expect(cards().slice(0, 3)).toEqual([
      `Merged | ${now} | Too few items to compare: ${now} now, ${then} in the 7 days before.`,
      'Handed over | 2 | Too few items to compare: 2 now, 4 in the 7 days before.',
      'Lead time | No data | 7 days: 30 min | No change to show: no data for today.',
    ]);
    expect(earlier()[0]).toBe(
      '7 days: Too few items to compare: 30 min now, 1 h in the 7 days before.',
    );
    expect(cards().at(-1)).toContain('Too few items to compare: $9.00 now, $5.00 in');
    expect(cards().join()).not.toMatch(/Better:|Worse:/);
    expect(arrowsOf(top)).toEqual([]);
    expect(tones(top).every((tone) => !tone)).toBe(true);
  });

  it('judges with 10 merged items in both periods', async () => {
    compared(10, 10);
    dispatcher.earlier = { ...dispatcher.earlier!, handovers: 4 };
    await render();
    expect(cards()[1]).toContain('Better: down 2 from 4');
    expect(tones(top)[1]).toBe('better');
    expect(arrowsOf(top).length).toBeGreaterThan(0);
  });

  it('says of a cost of too few items that it was a lower bound', async () => {
    compared(9, 9);
    dispatcher.earlier = { ...dispatcher.earlier!, cost: { usd: 5, sessions: 4, sessions_with_cost: 2 } };
    await render();
    expect(cards().at(-1)).toContain(
      'Too few items to compare: $9.00 now, $5.00 in the 7 days before. Then it was known for 2 of 4 sessions.',
    );
  });

  it('keeps equal values, little change and missing data with too few items', async () => {
    compared(1, 1);
    dispatcher.figures = { ...dispatcher.figures, median_lead_seconds: 3400 };
    await render();
    expect(cards()[0]).toBe('Merged | 1 | Neither better nor worse: the same as in the 7 days before.');
    expect(earlier()[0]).toBe('7 days: Little change: 56 min now, 1 h in the 7 days before.');

    TestBed.resetTestingModule();
    document.body.innerHTML = '';
    dispatcher.earlier = totals();
    await render();
    expect(cards()[0]).toContain('No change to show: no data for the 7 days before.');

    // The cards of the report order their sentences on their own.
    TestBed.resetTestingModule();
    document.body.innerHTML = '';
    measured();
    dispatcher.report = { ...dispatcher.report, merged: 9, merged_by_hand: 0 };
    dispatcher.report.rates.cost_usd_per_merged_item = 0.95;
    await render();
    const all = { ...section('Quality'), ...section('Disturbances') };
    expect(all['Conflicts'].change).toBe(
      'Neither better nor worse: the same as in the 7 days before.',
    );
    expect(all['Cost per item'].change).toContain(
      'Little change: $0.95 now, $1.00 in the 7 days before.',
    );
  });

  it('calls a change of less than a tenth little, with both values and no color', async () => {
    compared(100, 95);
    dispatcher.figures = { ...dispatcher.figures, median_lead_seconds: 3400, handovers: 11 };
    dispatcher.earlier = { ...dispatcher.earlier!, handovers: 10 };
    await render();
    expect(cards()[0]).toBe('Merged | 100 | Little change: 100 now, 95 in the 7 days before.');
    // Exactly a tenth is not little.
    expect(cards()[1]).toContain('Worse: up 1 from 10');
    expect(earlier()[0]).toBe('7 days: Little change: 56 min now, 1 h in the 7 days before.');
    expect(page().querySelector('.cards .earlier .better, .cards .earlier .worse')).toBeNull();
    expect(page().querySelector('.cards .earlier i')).toBeNull();
  });

  it('says of a little change of the cost that it was a lower bound', async () => {
    compared(20, 20);
    dispatcher.figures = { ...dispatcher.figures, cost: { usd: 5.1, sessions: 6, sessions_with_cost: 6 } };
    dispatcher.earlier = { ...dispatcher.earlier!, cost: { usd: 5, sessions: 4, sessions_with_cost: 2 } };
    await render();
    expect(cards().at(-1)).toContain(
      'Little change: $5.10 now, $5.00 in the 7 days before. Then it was known for 2 of 4 sessions.',
    );
  });

  it('judges the figures of the report with 10 merged items in both periods', async () => {
    measured();
    dispatcher.report = { ...dispatcher.report, merged: 10, merged_by_hand: 0 };
    dispatcher.earlierReport = { ...dispatcher.earlierReport!, merged: 10, merged_by_hand: 0 };
    await render();
    const all = tones('app-figure-section');
    // First-pass rate, rounds, findings, faults, reverted merges, cost per item.
    expect(all.slice(0, 6)).toEqual(['better', 'worse', 'better', 'worse', 'worse', 'better']);
    expect(all).toHaveLength(13);
  });

  it.each([
    [9, 10],
    [10, 9],
  ])('judges no figure of the report with %i merged items after %i', async (now, then) => {
    measured();
    dispatcher.report = { ...dispatcher.report, merged: now, merged_by_hand: 0 };
    dispatcher.earlierReport = { ...dispatcher.earlierReport!, merged: then, merged_by_hand: 0 };
    await render();
    const all = { ...section('Quality'), ...section('Disturbances') };
    const before = 'in the 7 days before.';
    expect(all['First-pass rate'].change).toBe(`Too few items to compare: 75% now, 50% ${before}`);
    expect(all['Handover rate'].change).toBe(`Too few items to compare: 30% now, 50% ${before}`);
    expect(all['Time a base was red'].change).toBe(
      `Too few items to compare: 1 h now, none seen ${before}`,
    );
    for (const [label, figure] of Object.entries(all)) {
      expect(figure.change, label).not.toMatch(/Better:|Worse:/);
    }
    expect(arrowsOf('app-figure-section')).toEqual([]);
  });

  it('counts the items merged by hand towards the 10 merged items', async () => {
    measured();
    const byHand = { merged: 8, merged_by_hand: 4 };
    compared(8, 8);
    dispatcher.figures = { ...dispatcher.figures, ...byHand };
    dispatcher.earlier = { ...dispatcher.earlier!, ...byHand };
    dispatcher.report = { ...dispatcher.report, ...byHand };
    dispatcher.earlierReport = { ...dispatcher.earlierReport!, ...byHand };
    await render();
    expect(tones(top)[1]).toBe('better');
    expect(tones('app-figure-section')[0]).toBe('better');
  });

  it('never colors the number of releases, and nothing without a comparison', async () => {
    const figures = (released: number) =>
      report({
        merged: 20,
        release_figures: releaseFigures({ released, success_rate: released / 10 }),
        releases: [ended(9, 'released')],
      });
    dispatcher.report = figures(8);
    dispatcher.earlierReport = figures(4);
    await render();
    expect(tones('app-release-section')).toEqual(['', 'better', '']);
    expect(section('Releases')['Releases released'].change).toContain('Changed: up from 4');

    TestBed.resetTestingModule();
    document.body.innerHTML = '';
    dispatcher.earlierReport = report();
    dispatcher.earlier = totals();
    await render();
    expect(tones('app-release-section').every((tone) => !tone)).toBe(true);
    expect(tones(top).every((tone) => !tone)).toBe(true);
  });

  it('has one card of the findings, with the kinds, the most frequent first and unknown last', async () => {
    measured();
    const kinds = (list: [string, number][]) =>
      list.map(([kind, findings_per_merged_item]) => ({ kind, findings_per_merged_item }));
    dispatcher.report.rates.new_findings_per_merged_item = kinds([
      ['design', 0.25],
      ['unknown', 2],
      ['test-missing', 0.5],
    ]);
    await render();
    const found = section('Quality')['Findings per item'];
    expect(found.value).toBe('2.75');
    expect(found.change).toBe('Worse: up from 1 in the 7 days before.');
    expect(found.counts).toContain('divided by the number of these items');
    expect(found.reasons).toEqual(['test-missing: 0.5', 'design: 0.25', 'unknown: 2']);
    expect(
      Object.keys(section('Quality')).filter((label) => label.startsWith('Findings')),
    ).toHaveLength(1);
  });

  it('shows 0 findings for merged items without one, also without a review', async () => {
    dispatcher.report = report({ merged: 2, rates: { new_findings_per_merged_item: [] } });
    await render();
    const found = section('Quality')['Findings per item'];
    expect(found.value).toBe('0');
    expect(found.reasons).toEqual([]);
    expect(page().textContent).not.toContain('By kind:');
  });

  it('reads the report of both periods for the repository', async () => {
    await render('/dashboard?days=30&repo=acme/shop');
    const queries = asked('/v1/report');
    const { current, before } = ranges(Date.now(), 30);
    // The same periods as for the totals, so that the dispatcher reads each once.
    expect(queries.map((q) => [q.get('since'), q.get('until'), q.get('repo')])).toEqual([
      [current.since, current.until, 'acme/shop'],
      [before.since, before.until, 'acme/shop'],
    ]);
  });

  it('says of when the oldest figures on the page are', async () => {
    const readAt = () => page().querySelector('.note time')!.getAttribute('datetime');
    const at = (minute: number) => `2026-12-22T09:5${minute}:00Z`;
    dispatcher.trends = { ...dispatcher.trends, read_at: at(9) };
    dispatcher.figures = { ...dispatcher.figures, read_at: at(8) };
    dispatcher.earlier = { ...dispatcher.earlier!, read_at: at(7) };
    dispatcher.report = { ...report(), read_at: at(6) };
    dispatcher.earlierReport = { ...report(), read_at: '2026-12-22T09:55:00.5Z' };
    await render();
    expect(readAt()).toBe('2026-12-22T09:55:00.5Z');

    TestBed.resetTestingModule();
    document.body.innerHTML = '';
    dispatcher.earlier = { ...dispatcher.earlier!, read_at: at(0) };
    await render();
    expect(readAt()).toBe(at(0));
  });

  it('shows skeletons until the figures are first read', async () => {
    // An answer that never comes.
    dispatcher.trendAnswers.push(new Promise<Response>(() => {}) as unknown as Response);
    await render();

    const loading = page().querySelector('[role="status"]:has(hx-skeleton)')!;
    expect(clean(loading.querySelector('.sr-only')!)).toBe('Reading the figures…');
    expect(cards()).toHaveLength(0);
  });

  it('shows skeletons until the report is read, with the text for screen readers', async () => {
    // An answer that never comes.
    dispatcher.reportAnswers.push(new Promise<Response>(() => {}) as unknown as Response);
    await render();
    const loading = page().querySelector('[role="status"]:has(hx-skeleton)')!;
    expect(clean(loading.querySelector('.sr-only')!)).toBe('Reading quality and disturbances…');
    expect(cards()).toHaveLength(6);
  });

  it('keeps the other figures when the report cannot be read, and reads it again', async () => {
    dispatcher.reportAnswers.push(Dispatcher.answer({}, 500));
    await render();
    expect(clean(page())).toContain('The figures of quality and disturbances could not be read.');
    expect(page().querySelector('app-figure-section')).toBeNull();
    expect(cards()).toHaveLength(6);

    await settle(60_000);
    await settle(1);
    expect(clean(page())).not.toContain('could not be read');
    expect(page().querySelectorAll('app-figure-section')).toHaveLength(2);
  });

  it('shows the releases with their rate and time against the period before', async () => {
    dispatcher.report = report({
      merged: 10,
      release_figures: releaseFigures({
        released: 2,
        failed: 2,
        stopped: 1,
        empty: 1,
        success_rate: 0.4,
        median_lead_seconds: 7200,
      }),
      releases: [ended(9, 'released')],
    });
    dispatcher.earlierReport = report({
      merged: 10,
      release_figures: releaseFigures({
        released: 1,
        failed: 3,
        success_rate: 0.25,
        median_lead_seconds: 3600,
      }),
      releases: [ended(1, 'failed')],
    });
    await render();
    const found = section('Releases');
    const before = 'in the 7 days before.';
    expect(Object.entries(found).map(([label, f]) => [label, f.value, f.change])).toEqual([
      // More releases are not called better.
      ['Releases released', '2', `Changed: up from 1 ${before}`],
      ['Release success rate', '40%', `Better: up from 25% ${before}`],
      ['Median time to release', '2 h', `Worse: up from 1 h ${before}`],
    ]);
    expect(found['Release success rate'].counts).toContain(
      '2 of 5 (2 failed, 1 stopped). Releases with nothing new are not counted: 1.',
    );
  });

  it('judges and counts no change of the releases with too few merged items', async () => {
    const figures = (released: number, lead: number) =>
      report({
        merged: 9,
        release_figures: releaseFigures({
          released,
          success_rate: released / 10,
          median_lead_seconds: lead,
        }),
        releases: [ended(9, 'released')],
      });
    dispatcher.report = figures(2, 7200);
    dispatcher.earlierReport = figures(1, 3600);
    await render();
    const before = 'in the 7 days before.';
    expect(Object.values(section('Releases')).map((f) => f.change)).toEqual([
      `Too few items to compare: 2 now, 1 ${before}`,
      `Too few items to compare: 20% now, 10% ${before}`,
      `Too few items to compare: 2 h now, 1 h ${before}`,
    ]);
    expect(arrowsOf('app-release-section')).toEqual([]);
  });

  it('says of the released ones when they are as many, or nothing is known of before', async () => {
    dispatcher.report = report({
      release_figures: releaseFigures({ released: 1, success_rate: 1 }),
      releases: [ended(9, 'released')],
    });
    dispatcher.earlierReport = report();
    await render();
    expect(section('Releases')['Releases released'].change).toBe(
      'No comparison: no data for the 7 days before.',
    );

    TestBed.resetTestingModule();
    document.body.innerHTML = '';
    dispatcher.earlierReport = dispatcher.report;
    await render();
    expect(section('Releases')['Releases released'].change).toBe(
      'No change: the same as in the 7 days before.',
    );
  });

  it('lists the ended releases as sent, each with a link to GitHub or to the releases', async () => {
    dispatcher.report = report({
      release_figures: releaseFigures({ released: 1, failed: 1, success_rate: 0.5 }),
      releases: [
        ended(9, 'released', { version: 'v1.4.0', url: 'https://github.com/acme/shop/v1.4.0' }),
        ended(8, 'failed'),
      ],
    });
    await render();
    const rows = [...releases().querySelectorAll('li')];
    expect(rows.map((row) => clean(row.querySelector('a')!))).toEqual([
      'acme/shop release 9 · v1.4.0',
      'acme/shop release 8',
    ]);
    expect(rows.map((row) => row.querySelector('a')!.getAttribute('href'))).toEqual([
      'https://github.com/acme/shop/v1.4.0',
      '/releases?repo=acme%2Fshop',
    ]);
    expect(clean(rows[0])).toContain('Released');
    expect(clean(rows[0])).toContain('after 1 h, ended');
    expect(clean(rows[1])).toContain('Failed');
  });

  const allLink = () => releases().querySelector<HTMLAnchorElement>('.all a')!;

  it('lists the 3 releases that ended last and links to all of them', async () => {
    dispatcher.report = report({
      releases: [
        ended(9, 'released', { ended_at: '2026-12-18T09:00:00Z' }),
        ended(8, 'failed'),
        ended(7, 'released', { ended_at: '2026-12-20T09:00:00Z' }),
        ended(6, 'stopped', { ended_at: '2026-12-22T09:00:00Z' }),
      ],
    });
    await render('/dashboard?days=30&repo=acme%2Fshop');
    const rows = [...releases().querySelectorAll('li a')];
    expect(rows.map(clean)).toEqual([
      'acme/shop release 6',
      'acme/shop release 8',
      'acme/shop release 7',
    ]);
    expect(clean(allLink())).toBe('All 4 releases');
    expect(allLink().getAttribute('href')).toBe('/releases/all?days=30&repo=acme%2Fshop');
  });

  it('links to all releases with one release, and with none', async () => {
    dispatcher.report = report({ releases: [ended(9, 'released')] });
    await render();
    expect(clean(allLink())).toBe('All 1 release');
    expect(allLink().getAttribute('href')).toBe('/releases/all?days=7');
  });

  it('says that no release ended instead of showing a rate', async () => {
    await render();
    expect(clean(releases().querySelector('h2')!)).toBe('Releases');
    expect(clean(releases().querySelector('p')!)).toBe('No release ended in these 7 days.');
    expect(clean(allLink())).toBe('All 0 releases');
    expect(releases().querySelector('hx-stat-card')).toBeNull();
  });

  it('shows no rate for releases that had nothing to ship', async () => {
    dispatcher.report = report({
      release_figures: releaseFigures({ empty: 1 }),
      releases: [ended(3, 'empty')],
    });
    await render();
    const found = section('Releases');
    expect(found['Release success rate'].value).toBe('No data');
    expect(found['Median time to release'].value).toBe('No data');
    expect(clean(releases())).not.toContain('0%');
  });

  it('shows no releases with a dispatcher that sends none', async () => {
    const old = report();
    delete old.release_figures;
    delete old.releases;
    delete old.median_waited_for_first_session_seconds;
    delete old.wait_reasons;
    dispatcher.report = old;
    await render();
    expect(page().querySelector('app-release-section')).toBeNull();
    expect(page().querySelectorAll('app-figure-section')).toHaveLength(2);
  });

  describe('the switch Details', () => {
    const box = () => page().querySelector<HTMLInputElement>('input[name="details"]')!;
    const hidden = '.counts, .kinds, .unkinded, .percentile, .reasons, hx-stat-card li';
    const full = () => {
      measured();
      stored.delete(detailsKey);
      dispatcher.figures = totals({
        ...dispatcher.figures,
        p85_lead_seconds: 7200,
        median_lead_seconds: 3600,
        median_waited_for_start_seconds: 600,
        median_start_to_merged_seconds: 2400,
      });
    };
    const flip = async () => {
      box().click();
      await settle(1);
    };

    it('is a native switch in the header, off at first, and hides the details', async () => {
      full();
      await render();
      // A checkbox: it takes the focus and Space turns it.
      expect(box().closest('hx-page-header')).not.toBeNull();
      expect(box().type).toBe('checkbox');
      expect(box().getAttribute('role')).toBe('switch');
      expect(box().tabIndex).toBe(0);
      expect(clean(box().closest('label')!)).toBe('Details');
      expect(box().checked).toBe(false);
      expect(page().querySelector(hidden)).toBeNull();
      expect(page().textContent).not.toContain('By kind:');
      // Name, help, value, change and the way to the items stay.
      const card = [...page().querySelectorAll('hx-stat-card')].find(
        (c) => clean(c.querySelector('.hx-stat-card-label')!) === 'Merged',
      )!;
      expect(card.querySelector('.hx-stat-card-label button')).not.toBeNull();
      expect(card.querySelector('.hx-stat-card-value')).not.toBeNull();
      expect(card.querySelector('.change')).not.toBeNull();
      expect(card.querySelector('a')).not.toBeNull();
      expect(page().querySelector('app-spark')).not.toBeNull();
    });

    it('shows them on all cards, and is kept in the browser', async () => {
      full();
      await render();
      await flip();
      expect(box().checked).toBe(true);
      expect(stored.get(detailsKey)).toBe('true');
      for (const selector of ['.counts', '.kinds', '.percentile', '.reasons']) {
        expect(page().querySelector(selector), selector).not.toBeNull();
      }
      expect(page().textContent).toContain('approved: 3 of 4.');
      expect(page().textContent).toContain('known for 3 of 4 sessions');
      await flip();
      expect(stored.get(detailsKey)).toBe('false');
      expect(page().querySelector(hidden)).toBeNull();
    });

    it('starts on in a browser that kept it on', async () => {
        await render();
      expect(box().checked).toBe(true);
      expect(page().querySelector('.counts')).not.toBeNull();
    });

    it('works with a full or blocked storage', async () => {
      blocked = true;
      await render();
      expect(box().checked).toBe(false);
      await flip();
      expect(page().querySelector('.counts')).not.toBeNull();
      blocked = false;
    });

    it('says of a cost that it is a lower bound also with it off', async () => {
      full();
      dispatcher.figures = totals({
        ...dispatcher.figures,
        cost: { ...dispatcher.figures.cost, usd: 2, sessions: 4, sessions_with_cost: 3 },
      });
      await render();
      const bounds = [...page().querySelectorAll('hx-stat-card')]
        .filter((c) => c.querySelector('.bound')?.textContent?.trim() === 'Lower bound.')
        .map((c) => clean(c.querySelector('.hx-stat-card-label')!));
      expect(bounds).toEqual(['Known cost', 'Cost per item']);
    });

    it('says which share of the findings has no kind, only when there is one', async () => {
      measured();
      dispatcher.report.rates.new_findings_per_merged_item = [
        { kind: 'design', findings_per_merged_item: 0.75 },
        { kind: 'unknown', findings_per_merged_item: 0.25 },
      ];
      await render();
      expect(section('Quality')['Findings per item'].text).toContain(
        '25% of the findings have no kind.',
      );
      await flip();
      expect(page().textContent).not.toContain('have no kind');
    });

    it('never reads a small share of findings without a kind as none', async () => {
      measured();
      dispatcher.report.rates.new_findings_per_merged_item = [
        { kind: 'design', findings_per_merged_item: 10 },
        { kind: 'unknown', findings_per_merged_item: 0.01 },
      ];
      await render();
      expect(section('Quality')['Findings per item'].text).toContain(
        'Less than 1% of the findings have no kind.',
      );
    });
  });
});

describe('shares', () => {
  const worker = (slots: number, busy_seconds: number | null) => ({
    user: 'alice',
    name: 'mac',
    slots_last_registered: slots,
    days: [{ day: '2026-12-22', busy_seconds }],
  });
  const midnight = new Date(2026, 11, 22).getTime();
  const after = (hours: number) => new Date(midnight + hours * 3_600_000).toISOString();

  it('is of the slots and the part of the day that has passed', () => {
    expect(shares(worker(2, 3600), after(2))).toEqual([25]);
    expect(shares(worker(1, 43200), after(48))).toEqual([50]);
  });

  it('is missing without a session or a slot', () => {
    expect(shares(worker(2, null), after(2))).toEqual([null]);
    expect(shares(worker(0, 60), after(2))).toEqual([null]);
  });
});

describe('the judgment of a change', () => {
  it('follows which way is good', () => {
    expect(judge(2, 1, 'higher')).toEqual({ way: 'up', word: 'Better' });
    expect(judge(2, 1, 'higher', true).tone).toBe('better');
    expect(judge(2, 1, 'lower', true).tone).toBe('worse');
    expect(judge(2, 1, 'lower')).toEqual({ way: 'up', word: 'Worse' });
    expect(judge(1, 2, 'higher')).toEqual({ way: 'down', word: 'Worse' });
    expect(judge(1, 2, 'lower')).toEqual({ way: 'down', word: 'Better' });
  });

  it('is little below a tenth of the value before, never from 0', () => {
    expect(little(1.09, 1)).toBe(true);
    expect(little(0.91, 1)).toBe(true);
    expect(little(1.1, 1)).toBe(false);
    expect(little(0.9, 1)).toBe(false);
    expect(little(0.001, 0)).toBe(false);
  });

  it('has a text for a course without a value', () => {
    expect(courseText('Merged per day', ['a'], [null], String)).toBe(
      'Merged per day: no value on any day.',
    );
  });
});
