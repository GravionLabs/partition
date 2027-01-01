import { TestBed } from '@angular/core/testing';
import { Router } from '@angular/router';
import { Dispatcher, FakeSession, origin } from '../../testing/dispatcher';
import { pick } from '../../testing/select';
import { App } from '../app';
import { appConfig } from '../app.config';
import { BROWSER } from '../auth/browser';
import { Session } from '../auth/session';
import { FETCH } from '../data/api';
import { Follower } from '../data/follower';
import type {
  ReadSettingFigures,
  ReadSettingItems,
  ReadSettingSessions,
} from '../data/read-setting-figures';

const items = (value: string, more: Partial<ReadSettingItems> = {}): ReadSettingItems => ({
  value,
  items: 14,
  merged_items: 12,
  review_rounds_per_item: 1.5,
  handover_rate: 0.25,
  cost_usd_per_merged_item: 2.5,
  cost_per_merged_item_coverage: { known_sessions: 30, sessions: 40 },
  says_little: false,
  ...more,
});

const sessions = (value: string, role: string): ReadSettingSessions => ({
  value,
  role,
  sessions: 4,
  mean_cost_usd: 1.25,
  mean_input_tokens: null,
  mean_output_tokens: null,
  mean_cache_read_tokens: 9000,
  mean_cache_write_tokens: 800,
  mean_start_tokens: null,
  sessions_without_cost: 1,
  sessions_without_input_tokens: 4,
  sessions_without_output_tokens: 4,
  sessions_without_cache_read_tokens: 0,
  sessions_without_cache_write_tokens: 0,
  sessions_without_start_tokens: 4,
});

const figures = (
  rows: ReadSettingItems[],
  means: ReadSettingSessions[] = [],
): ReadSettingFigures => ({
  version: 1,
  setting: 'budget',
  since: '2026-09-23T10:00:00Z',
  until: '2026-12-22T10:00:00Z',
  read_at: '2026-12-22T10:00:00Z',
  items: rows,
  sessions: means,
});

const address =
  '/dashboard/setting-figures?setting=budget&start=2026-07-18T00:00:00.000Z&end=2026-10-16T00:00:00.000Z';

let dispatcher: Dispatcher;
let element: HTMLElement;
let answer: ReadSettingFigures | null;
let asked: URL[];

async function settle(ms = 0): Promise<void> {
  await vi.advanceTimersByTimeAsync(ms);
  TestBed.tick();
  await vi.advanceTimersByTimeAsync(0);
  TestBed.tick();
}

async function render(path = address): Promise<void> {
  const fetch: typeof globalThis.fetch = async (input, init) => {
    const url = new URL(String(input), origin);
    if (url.pathname !== '/v1/setting-figures') {
      return dispatcher.fetch(input, init);
    }
    asked.push(url);
    return new Response(JSON.stringify(answer ?? { error: 'no' }), { status: answer ? 200 : 502 });
  };
  TestBed.configureTestingModule({
    providers: [
      appConfig.providers,
      { provide: Session, useValue: new FakeSession() },
      { provide: FETCH, useValue: fetch },
      { provide: BROWSER, useValue: { href: () => origin + path, assign: () => undefined } },
    ],
  });
  element = TestBed.createComponent(App).nativeElement as HTMLElement;
  document.body.append(element);
  await TestBed.inject(Router).navigateByUrl(path);
  await settle(1);
}

const page = () => element.querySelector('app-setting-figures-page')!;
const text = (e: Element = page()) => e.textContent!.replace(/\s+/g, ' ').trim();
const cells = (selector: string) =>
  [...page().querySelector(selector)!.querySelectorAll('th, td')].map((c) => text(c));
const last = () => Object.fromEntries(asked.at(-1)!.searchParams);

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
  asked = [];
  answer = figures(
    [items('5'), items('8', { merged_items: 9, says_little: true, handover_rate: null })],
    [sessions('5', 'implement')],
  );
});

afterEach(() => {
  TestBed.inject(Follower).stop();
  element.remove();
  document.querySelectorAll('.cdk-overlay-container').forEach((e) => e.remove());
  vi.useRealTimers();
});

describe('the figures by a setting', () => {
  it('asks for the setting and the period of its address and shows them', async () => {
    await render();

    expect(last()).toEqual({
      setting: 'budget',
      since: '2026-07-18T00:00:00.000Z',
      until: '2026-10-16T00:00:00.000Z',
    });
    expect(text()).toContain('Sessions per item');
    expect(cells('tr[data-value="5"]')).toEqual([
      '5',
      '14',
      '12',
      '$2.50 (known for 30 of 40 sessions)',
      '25%',
      '1.5',
    ]);
    expect(cells('tr[data-role="implement"]')).toEqual([
      '5',
      'implement',
      '4',
      'No data',
      '800 (known for 4 of 4 sessions)',
      '9,000 (known for 4 of 4 sessions)',
      '$1.25 (known for 3 of 4 sessions)',
    ]);
    const trail = element.querySelector('app-trail')!;
    expect(text(trail)).toContain('Dashboard');
    expect(text(trail)).toContain('Compare figures');
  });

  it('says of a value with few merged items that they are too few, and judges none', async () => {
    await render();

    expect(cells('tr[data-value="8"]')[0]).toBe('8 Too few items to compare');
    expect(cells('tr[data-value="8"]')[4]).toBe('No data');
    expect(cells('tr[data-value="5"]')[0]).toBe('5');
    expect(text()).not.toMatch(/better|worse/i);
    expect(text()).not.toContain('nothing to compare');
  });

  it('puts a period that ends now into an address without one', async () => {
    await render('/dashboard/setting-figures?setting=budget');

    expect(TestBed.inject(Router).url).toContain('end=2026-12-22T10:00:00.000Z');
    expect(last()).toEqual({
      setting: 'budget',
      since: '2026-09-23T10:00:00.000Z',
      until: '2026-12-22T10:00:00.000Z',
    });
  });

  it.each([
    ['one value', [items('5')], 'There is nothing to compare'],
    ['one value beside unknown', [items('5'), items('unknown')], 'There is nothing to compare'],
    ['no value', [], 'Nothing happened in this period'],
  ])('says so with %s', async (_, rows, said) => {
    answer = figures(rows);
    await render();

    expect(text()).toContain(said);
  });

  it('says that the figures cannot be read', async () => {
    answer = null;
    await render();

    expect(text(page().querySelector('[role="alert"]')!)).toContain('The figures cannot be read.');
  });

  it('narrows the figures by the repository filter', async () => {
    await render(`${address}&repo=acme%2Fshop`);
    expect(last()['repo']).toBe('acme/shop');

    await pick('repo', 'All repositories', () => settle(1));
    await settle(1);

    expect(last()['repo']).toBeUndefined();
    expect(last()['setting']).toBe('budget');
  });
});
