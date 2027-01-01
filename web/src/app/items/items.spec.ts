import { chooseRegion } from '../room/region';
import { Location } from '@angular/common';
import { TestBed } from '@angular/core/testing';
import { Router } from '@angular/router';
import { Dispatcher, event, FakeSession, item, origin, state } from '../../testing/dispatcher';
import { pick as pickOption } from '../../testing/select';
import { App } from '../app';
import { appConfig } from '../app.config';
import { BROWSER } from '../auth/browser';
import { Session } from '../auth/session';
import { FETCH } from '../data/api';
import { Follower } from '../data/follower';
import type { ReadItem } from '../data/read';
import type { ReadItemFigure } from '../data/read-item-figures';
import { columnsKey } from './columns';

let dispatcher: Dispatcher;
let element: HTMLElement;
/** A fetch that stands for the dispatcher in place of it. */
let failing: Dispatcher['fetch'] | undefined;

async function settle(): Promise<void> {
  await vi.advanceTimersByTimeAsync(20);
  TestBed.tick();
  await vi.advanceTimersByTimeAsync(20);
  TestBed.tick();
}

/** Loads the app at `path`, as a first load and a reload do. */
async function render(path: string, items: ReadItem[] = some()): Promise<void> {
  dispatcher.snapshot = state(10, { items });
  TestBed.configureTestingModule({
    providers: [
      appConfig.providers,
      { provide: Session, useValue: new FakeSession() },
      { provide: FETCH, useValue: failing ?? dispatcher.fetch },
      { provide: BROWSER, useValue: { href: () => origin + path, assign: () => undefined } },
    ],
  });
  const fixture = TestBed.createComponent(App);
  element = fixture.nativeElement as HTMLElement;
  document.body.append(element);
  TestBed.inject(Router).setUpLocationChangeListener();
  void TestBed.inject(Router).navigateByUrl(path);
  await settle();
  await settle();
}

async function reload(): Promise<void> {
  const url = address();
  TestBed.inject(Follower).stop();
  element.remove();
  TestBed.resetTestingModule();
  await render(url, dispatcher.snapshot.items);
}

const some = (): ReadItem[] => [
  { ...item(12, 'merged'), title: 'Add a search field', pull: 120, sessions_used: 3 },
  { ...item(7, 'handover'), title: 'Fix the login', priority: 'high' },
  {
    ...item(3, 'closed'),
    title: 'Old search page',
    inactive: 'withdrawn',
    priority: 'low',
    user: 'bob',
  },
  { ...item(41), repo: 'acme/app' },
];

const clean = (e: Element) => e.textContent!.replace(/\s+/g, ' ').trim();
const page = () => element.querySelector('app-items-page')!;
const table = () => page().querySelector('ag-grid-angular')!;
/** The items the table shows, in its order. */
const shown = () => [...page().querySelectorAll<HTMLElement>('[data-item]')].map(clean);
const rowOf = (key: string) => table().querySelector(`[data-item="${key}"]`)!.closest('[role="row"]')!;
const address = () => TestBed.inject(Router).url;
const params = () => new URL(address(), origin).searchParams;
const field = <T extends HTMLElement>(id: string) => page().querySelector<T>(`#${id}`)!;
const count = () => clean(page().querySelector('.count')!);

async function search(text: string): Promise<void> {
  const input = field<HTMLInputElement>('search');
  input.value = text;
  input.dispatchEvent(new Event('input'));
  await settle();
}

const pick = (id: string, label: string) => pickOption(id, label, settle);

async function sortBy(header: string): Promise<void> {
  [...table().querySelectorAll<HTMLButtonElement>('button[data-sort]')]
    .find((b) => clean(b) === header)!
    .click();
  await settle();
}

async function go(path: string): Promise<void> {
  void TestBed.inject(Router).navigateByUrl(path);
  await settle();
}

// The first import of a page takes longer than the timers of a test wait.
beforeAll(async () => {
  await import('./items-page');
  await import('../item/item');
  await import('../settings/settings-page');
});

beforeEach(() => {
  // The list of a select scrolls to its option; jsdom has no layout.
  Element.prototype.scrollIntoView ??= () => undefined;
  vi.useFakeTimers({ now: Date.parse('2026-12-22T10:00:00Z') });
  window.localStorage.removeItem(columnsKey);
  window.matchMedia = (query: string) =>
    ({
      matches: false,
      media: query,
      addEventListener: () => undefined,
      removeEventListener: () => undefined,
    }) as unknown as MediaQueryList;
  dispatcher = new Dispatcher();
  failing = undefined;
});

afterEach(() => {
  TestBed.inject(Follower).stop();
  element.remove();
  vi.useRealTimers();
  chooseRegion('auto');
});

describe('the list of items', () => {
  it('lists every item, merged and closed ones too, and says of one without a title', async () => {
    await render('/items');

    expect(shown()).toEqual(['#41', '#12', '#7', '#3']);
    expect(count()).toBe('4 items');
    expect(clean(rowOf('acme/app#41'))).toContain('No title');
    const merged = clean(rowOf('acme/shop#12'));
    for (const part of ['Add a search field', 'acme/shop', 'alice', 'merged', 'Normal', '3']) {
      expect(merged).toContain(part);
    }
    expect(rowOf('acme/shop#12').querySelector('a[target]')!.getAttribute('href')).toBe(
      'https://github.com/acme/shop/pull/120',
    );
    expect(clean(rowOf('acme/shop#3'))).toContain('Closed or taken back');
    // What is not there is said in words.
    expect(clean(rowOf('acme/shop#3').querySelector('[col-id="pull"]')!)).toBe('None');
    expect(clean(rowOf('acme/shop#7'))).toContain('High priority');
  });

  it.each([
    ['12', ['#12']],
    ['#7', ['#7']],
    ['4', ['#41']],
    ['search', ['#12', '#3']],
    ['PAGE search', ['#3']],
    ['  login  ', ['#7']],
    ['search login', []],
  ])('finds by number and by words of the title: %s', async (text, found) => {
    await render('/items');

    await search(text);

    expect(shown()).toEqual(found);
    expect(params().get('q')).toBe(text);
  });

  const all: Record<string, string> = {
    step: 'All steps',
    user: 'All users',
    priority: 'All priorities',
  };

  it.each([
    ['step', 'merged', ['#12']],
    ['user', 'bob', ['#3']],
    ['priority', 'high', ['#7']],
    ['priority', 'normal', ['#41', '#12']],
    ['priority', 'low', ['#3']],
  ])('filters by %s %s, in the address and after a reload', async (name, value, found) => {
    await render('/items');

    await pick(name, value);

    expect(shown()).toEqual(found);
    expect(params().get(name)).toBe(value);
    await reload();
    expect(shown()).toEqual(found);
    expect(clean(field(name))).toBe(value);

    await pick(name, all[name]);
    expect(params().has(name)).toBe(false);
    expect(shown()).toHaveLength(4);
  });

  it('has each filter in the heading of its column', async () => {
    await render('/items');

    const heading = (id: string) => clean(field(id).closest('app-grid-heading')!.querySelector('button')!);
    expect(heading('number')).toBe('Number');
    expect(heading('search')).toBe('Title');
    expect(heading('step')).toBe('Step');
    expect(heading('user')).toBe('User');
    expect(heading('priority')).toBe('Priority');
    expect(heading('sessions')).toBe('Sessions');
    expect(heading('pull')).toBe('Pull request');
    expect(heading('repo')).toBe('Repository');
  });

  it.each([
    ['number', '#4', ['#41']],
    ['pull', '12', ['#12']],
    ['sessions', '3', ['#12']],
  ])('filters the column %s, in the address and after a reload', async (name, value, found) => {
    await render('/items');

    const input = field<HTMLInputElement>(name);
    input.value = value;
    input.dispatchEvent(new Event('input'));
    await settle();

    expect(shown()).toEqual(found);
    expect(params().get(name)).toBe(value);
    await reload();
    expect(shown()).toEqual(found);
    expect(field<HTMLInputElement>(name).value).toBe(value);
  });

  it('is an AG Grid with the theme of Helix, whose styles carry the nonce', async () => {
    // As the start page has it on `app-root`.
    const root = document.createElement('div');
    root.setAttribute('ngCspNonce', 'nonce-of-test');
    document.body.append(root);
    try {
      await render('/items');

      const styles = [...document.querySelectorAll('style')].filter((n) =>
        n.textContent!.includes('--h-content-background'),
      );
      expect(table().querySelector('.ag-root-wrapper')).not.toBeNull();
      expect(styles.length).toBeGreaterThan(0);
      expect(styles.map((n) => n.nonce || n.getAttribute('nonce'))).toContain('nonce-of-test');
    } finally {
      root.remove();
    }
  });

  it('keeps widths, order and focus with a new state', async () => {
    await render('/items');
    const width = () => table().querySelector<HTMLElement>('.ag-header-cell[col-id="title"]')!.style.width;
    const columns = () =>
      [...table().querySelectorAll<HTMLElement>('.ag-header-cell')]
        .sort((a, b) => parseFloat(a.style.left) - parseFloat(b.style.left))
        .map((n) => n.getAttribute('col-id'));
    const button = table().querySelector<HTMLButtonElement>('button[data-sort="title"]')!;
    const key = async (name: string, more: KeyboardEventInit) => {
      button.dispatchEvent(new KeyboardEvent('keydown', { key: name, bubbles: true, ...more }));
      await settle();
    };

    const before = parseFloat(width());
    await key('ArrowRight', { altKey: true });
    expect(parseFloat(width())).toBe(before + 20);
    await key('ArrowLeft', { shiftKey: true });
    expect(columns().slice(0, 2)).toEqual(['title', 'number']);
    const widened = width();

    const link = rowOf('acme/shop#12').querySelector<HTMLAnchorElement>('a.title')!;
    link.focus();
    dispatcher.stream.send(event(11, 'item.step_changed', { to: 'review' }, 12));
    await settle();
    await settle();

    expect(clean(rowOf('acme/shop#12').querySelector('[col-id="step"]')!)).toBe('review');
    expect(width()).toBe(widened);
    expect(columns().slice(0, 2)).toEqual(['title', 'number']);
    expect(document.activeElement).toBe(link);
  });

  it('turns every row into one block below 60rem', async () => {
    let resized: () => void = () => undefined;
    vi.stubGlobal(
      'ResizeObserver',
      class {
        constructor(callback: () => void) {
          resized = callback;
        }
        observe() {}
        unobserve() {}
        disconnect() {}
      },
    );
    try {
      await render('/items');
      Object.defineProperty(page().querySelector('app-grid')!, 'clientWidth', { value: 400, configurable: true });
      resized();
      await settle();
      await settle();

      expect(page().querySelectorAll('.headings app-grid-heading')).toHaveLength(9);
      const block = clean(rowOf('acme/shop#12').querySelector('[col-id="item"]')!);
      for (const part of ['#12', 'Add a search field', 'Repository acme/shop', 'User alice',
        'Step merged', 'Priority Normal', 'Sessions 3', 'Pull request#120', 'Finished unknown']) {
        expect(block).toContain(part);
      }
      expect(rowOf('acme/shop#12').querySelector('[col-id="title"]')).toBeNull();

      // The headings above the grid sort the hidden columns, and so the blocks.
      page().querySelector<HTMLButtonElement>('.headings button[data-sort="number"]')!.click();
      await settle();
      expect(shown()).toEqual(['#3', '#7', '#12', '#41']);
    } finally {
      vi.unstubAllGlobals();
    }
  });

  it('keeps widths and order when the window gets narrow and wide again', async () => {
    let resized: () => void = () => undefined;
    vi.stubGlobal(
      'ResizeObserver',
      class {
        constructor(private readonly callback: () => void) {}
        // The grid observes elements of its own.
        observe(target: Element) {
          if (target.localName === 'app-grid') {
            resized = this.callback;
          }
        }
        unobserve() {}
        disconnect() {}
      },
    );
    try {
      await render('/items');
      const resize = async (to: number) => {
        Object.defineProperty(page().querySelector('app-grid')!, 'clientWidth', { value: to, configurable: true });
        resized();
        await settle();
        await settle();
      };
      const header = () => table().querySelector<HTMLElement>('.ag-header-cell[col-id="title"]')!;
      const columns = () =>
        [...table().querySelectorAll<HTMLElement>('.ag-header-cell')]
          .sort((a, b) => parseFloat(a.style.left) - parseFloat(b.style.left))
          .map((n) => n.getAttribute('col-id'));
      const button = table().querySelector<HTMLButtonElement>('button[data-sort="title"]')!;
      for (const [key, more] of [
        ['ArrowRight', { altKey: true }],
        ['ArrowRight', { shiftKey: true }],
      ] as const) {
        button.dispatchEvent(new KeyboardEvent('keydown', { key, bubbles: true, ...more }));
        await settle();
      }
      const width = header().style.width;
      const order = columns();
      expect(order.slice(0, 3)).toEqual(['number', 'repo', 'title']);

      await resize(800);
      expect(rowOf('acme/shop#12').querySelector('[col-id="title"]')).toBeNull();
      await resize(1600);

      expect(rowOf('acme/shop#12').querySelector('[col-id="item"]')).toBeNull();
      expect(header().style.width).toBe(width);
      expect(columns()).toEqual(order);
    } finally {
      vi.unstubAllGlobals();
    }
  });

  it('does not sort when a filter is used', async () => {
    await render('/items');

    field('search').click();
    await pick('step', 'merged');

    expect(params().has('sort')).toBe(false);
  });

  it('filters by repository', async () => {
    await render('/items');

    await pick('repo', 'acme/app');

    expect(shown()).toEqual(['#41']);
    expect(params().get('repo')).toBe('acme/app');
    expect(count()).toBe('1 of 4 items');
  });

  it('shows the items of the person alone with "mine", also after a reload', async () => {
    await render('/items');

    await pick('user', 'Mine');

    expect(shown()).toEqual(['#41', '#12', '#7']);
    expect(params().get('mine')).toBe('1');
    await reload();
    expect(shown()).toEqual(['#41', '#12', '#7']);
    expect(clean(field('user'))).toBe('Mine');

    // It is one choice with the users: another one takes its place, and the other way round.
    await pick('user', 'bob');
    expect(Object.fromEntries(params())).toEqual({ user: 'bob' });
    expect(shown()).toEqual(['#3']);
    await pick('user', 'Mine');
    expect(Object.fromEntries(params())).toEqual({ mine: '1' });
    await pick('user', 'All users');
    expect(params().has('mine')).toBe(false);
    expect(shown()).toHaveLength(4);
  });

  it('sorts by a column, in the address and after a reload', async () => {
    await render('/items');

    await sortBy('Number');
    expect(shown()).toEqual(['#3', '#7', '#12', '#41']);
    await sortBy('Number');
    expect(shown()).toEqual(['#41', '#12', '#7', '#3']);
    expect([params().get('sort'), params().get('dir')]).toEqual(['number', 'desc']);
    await sortBy('Priority');
    expect(shown()).toEqual(['#7', '#41', '#12', '#3']);
    expect([params().get('sort'), params().has('dir')]).toEqual(['level', false]);

    await reload();
    expect(shown()).toEqual(['#7', '#41', '#12', '#3']);
  });

  // As the dashboard, the board and bookmarks have them.
  it.each([
    ['step=merged', ['#12']],
    ['repo=acme%2Fshop&step=merged', ['#12']],
    ['mine=1', ['#41', '#12', '#7']],
    ['user=bob', ['#3']],
    ['priority=high', ['#7']],
    ['q=search&sort=number&dir=desc', ['#12', '#3']],
    ['sort=pull', ['#41', '#7', '#3', '#12']],
    ['sort=level&page=1', ['#7', '#41', '#12', '#3']],
  ])('opens the same rows with the address of before: %s', async (query, found) => {
    await render(`/items?${query}`);

    expect(shown()).toEqual(found);
  });

  it('leaves the pull request a link of its own', async () => {
    await render('/items');
    const link = rowOf('acme/shop#12').querySelector<HTMLAnchorElement>('a[target="_blank"]')!;
    // jsdom opens no window.
    link.addEventListener('click', (e) => e.preventDefault());

    link.click();
    await settle();

    expect(address()).toBe('/items');
  });

  it('keeps search, filters and sorting together', async () => {
    await render('/items');

    await search('search');
    await pick('user', 'bob');
    await sortBy('Title');

    expect(Object.fromEntries(params())).toEqual({ q: 'search', user: 'bob', sort: 'title' });
    await reload();
    expect(field<HTMLInputElement>('search').value).toBe('search');
    expect(shown()).toEqual(['#3']);
  });

  it('carries the repository to other pages, and nothing else of its address', async () => {
    const query = 'repo=acme%2Fshop&q=a&step=merged&user=alice&priority=high&mine=1';
    await render(`/items?${query}&sort=title&dir=desc&page=2`);

    for (const label of ['Board', 'Workers', 'Settings', 'Control room']) {
      await go('/items?' + query);
      [...element.querySelectorAll<HTMLAnchorElement>('hx-nav-rail a')]
        .find((a) => (a.textContent + (a.getAttribute('title') ?? '')).includes(label))!
        .click();
      // The other pages load their code first.
      await vi.dynamicImportSettled();
      await settle();

      expect(address(), label).not.toContain('/items');
      expect(Object.fromEntries(params()), label).toEqual({ repo: 'acme/shop' });
    }
  });

  it.each(['row', 'title'])(
    'opens the page of the item by its %s, and going back shows the same choice',
    async (by) => {
      await render('/items?repo=acme%2Fshop&q=search&sort=number');
      const before = address();
      expect(shown()).toEqual(['#3', '#12']);

      const row = rowOf('acme/shop#12');
      (by === 'row' ? (row as HTMLElement) : row.querySelector<HTMLAnchorElement>('a.title')!).click();
      await settle();

      expect(address()).toBe('/items/acme/shop/12?repo=acme%2Fshop');
      expect(element.querySelector('app-item')).not.toBeNull();
      TestBed.inject(Location).back();
      await settle();
      expect(address()).toBe(before);
      expect(shown()).toEqual(['#3', '#12']);
      expect(field<HTMLInputElement>('search').value).toBe('search');
    },
  );

  const many = () =>
    Array.from({ length: 2000 }, (_, i) => ({ ...item(i + 1, 'merged'), title: `Item ${i + 1}` }));

  it('scrolls 2,000 items without pages, and builds only the rows in sight', async () => {
    await render('/items', many());

    expect(count()).toBe('2,000 items');
    expect(shown()[0]).toBe('#2000');
    expect(shown().length).toBeLessThan(200);
    expect(page().querySelector('.ag-paging-panel:not(.ag-hidden), .hx-paginator')).toBeNull();
  });

  it('scrolls to the page an old address names', async () => {
    await render('/items?page=3', many());

    expect(shown()).toContain('#1900');
  });

  it('drops the page of an old address with another choice', async () => {
    await render('/items?page=3', many());

    await sortBy('Number');

    expect(params().has('page')).toBe(false);
    expect(shown()[0]).toBe('#1');
  });

  it.each<[string, () => Promise<void>]>([
    ['search', () => search('Item')],
    ['filter', () => pick('user', 'alice')],
    ['repository', () => go('/items?repo=acme%2Fshop')],
  ])('reads from the first row after another %s, with no column sorted', async (_, choose) => {
    await render('/items?page=3', many());
    expect(shown()).not.toContain('#2000');

    await choose();

    expect(shown()[0]).toBe('#2000');
  });

  it('keeps the place in the list with a new state', async () => {
    await render('/items?page=3', many());

    dispatcher.stream.send(event(11, 'item.step_changed', { to: 'review' }, 1900));
    await settle();
    await settle();

    expect(clean(rowOf('acme/shop#1900').querySelector('[col-id="step"]')!)).toBe('review');
    expect(shown()).not.toContain('#2000');
  });

  it('says so when there is no item', async () => {
    await render('/items', []);

    expect(clean(page().querySelector('hx-empty-state')!)).toContain('There is no item you may see.');
    expect(table()).toBeNull();
  });

  it('says so when no item fits', async () => {
    await render('/items?q=nothing');

    expect(clean(page().querySelector('hx-empty-state')!)).toContain(
      'No item fits the search and the filters.',
    );
    expect(count()).toBe('0 of 4 items');

    // The search is still there to be changed.
    await search('login');
    expect(shown()).toEqual(['#7']);
  });

  it('keeps a chosen value no item has, and passes over what it does not know', async () => {
    await render('/items?step=review&priority=urgent&sort=moon&page=x');

    expect(clean(field('step'))).toBe('review');
    expect(shown()).toEqual([]);

    await pick('step', 'All steps');
    expect(shown()).toHaveLength(4);
  });

  it('says that "mine" is not known while the person is not read', async () => {
    const answered = dispatcher.fetch;
    failing = (input, init) =>
      String(input).includes('/v1/me')
        ? Promise.resolve(new Response('{}', { status: 500 }))
        : answered(input, init);

    await render('/items?mine=1');

    expect(shown()).toEqual([]);
    expect(clean(page())).toContain('Which items are yours is not read yet.');
  });
});

describe('the board', () => {
  it('links "Merged items" to the list of the merged ones, of its repository', async () => {
    await render('/board?repo=acme%2Fshop');

    const link = [...element.querySelectorAll<HTMLAnchorElement>('app-board a')].find((a) =>
      clean(a).startsWith('Merged items'),
    )!;
    expect(clean(link)).toBe('Merged items: 1');
    link.click();
    await settle();

    expect(Object.fromEntries(params())).toEqual({ repo: 'acme/shop', step: 'merged' });
    expect(shown()).toEqual(['#12']);
  });
});

describe('the columns of the list of items', () => {
  const figure = (number: number, finished: string | null, more: Partial<ReadItemFigure> = {}) => ({
    repo: 'acme/shop',
    number,
    started_at: '2026-12-20T08:00:00Z',
    finished_at: finished,
    wait_seconds: 2460,
    worked_seconds: 840,
    later_waits_seconds: 240,
    review_rounds: 4,
    cost_usd: 2.83,
    sessions_without_cost: 0,
    ...more,
  });
  const figures = () => [
    figure(12, '2026-12-21T09:00:00Z'),
    figure(7, '2026-12-22T09:00:00Z', { cost_usd: null, sessions_without_cost: 2 }),
    figure(3, null),
  ];
  const headings = () =>
    [...table().querySelectorAll('app-grid-heading button[data-sort]')].map(clean);
  const cell = (key: string, column: string) =>
    clean(rowOf(key).querySelector(`[col-id="${column}"]`)!);
  /** Picks in the chooser of the columns, which stays open, the options with these names. */
  async function choose(...names: string[]): Promise<void> {
    document.getElementById('columns')!.click();
    await settle();
    for (const name of names) {
      [...document.querySelectorAll<HTMLElement>('[role="option"]')]
        .find((o) => clean(o) === name)!
        .click();
      await settle();
    }
  }

  beforeEach(() => {
    dispatcher.itemFigures = figures();
  });

  it('sorts by when the items were finished, the unfinished ones last', async () => {
    await render('/items?sort=finished&dir=desc');

    expect(shown()).toEqual(['#7', '#12', '#41', '#3']);
    expect(cell('acme/shop#3', 'finished')).toBe('Not yet');
    expect(cell('acme/app#41', 'finished')).toBe('unknown');

    // Off, then ascending: the items without the time stay last.
    await sortBy('Finished');
    await sortBy('Finished');

    expect(shown()).toEqual(['#12', '#7', '#41', '#3']);
  });

  it('shows the columns a person chooses, also after a reload', async () => {
    await render('/items');
    expect(headings()).not.toContain('Known cost');

    await choose('Known cost', 'Wait time', 'Sessions');

    expect(headings()).toContain('Wait time');
    expect(headings()).not.toContain('Sessions');
    expect(cell('acme/shop#12', 'cost')).toBe('$2.83');
    expect(cell('acme/shop#7', 'cost')).toBe('unknown 2 without a cost');
    expect(cell('acme/shop#12', 'wait')).toBe('41 min');

    await reload();

    expect(headings()).toContain('Known cost');
    expect(headings()).not.toContain('Sessions');
  });

  it('takes the filter of a column with it when the column is hidden', async () => {
    await render('/items?step=merged&sort=sessions');

    await choose('Step', 'Sessions');

    expect(headings()).not.toContain('Step');
    expect(params().has('step')).toBe(false);
    expect(params().has('sort')).toBe(false);
    expect(count()).toBe('4 items');
  });

  it('shows a hidden column the address filters by', async () => {
    window.localStorage.setItem(columnsKey, '[]');

    await render('/items?step=merged');

    expect(headings()).toEqual(['Title', 'Step']);
    expect(shown()).toEqual([]);
  });

  it('has the filter of the repository in the header without its column', async () => {
    await render('/items');
    expect(field('repo').closest('ag-grid-angular')).not.toBeNull();

    await choose('Repository');

    expect(field('repo').closest('hx-page-header')).not.toBeNull();
  });

  it('says that the figures could not be read', async () => {
    dispatcher.figureAnswers.push(new Response('', { status: 500 }));

    await render('/items');

    expect(clean(page().querySelector('[role="alert"]')!)).toContain('could not be read');
    expect(cell('acme/shop#12', 'finished')).toBe('unknown');
  });
});
