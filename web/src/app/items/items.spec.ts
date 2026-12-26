import { chooseRegion } from '../room/region';
import { Location } from '@angular/common';
import { TestBed } from '@angular/core/testing';
import { Router } from '@angular/router';
import { Dispatcher, FakeSession, item, origin, state } from '../../testing/dispatcher';
import { pick as pickOption } from '../../testing/select';
import { App } from '../app';
import { appConfig } from '../app.config';
import { BROWSER } from '../auth/browser';
import { Session } from '../auth/session';
import { FETCH } from '../data/api';
import { Follower } from '../data/follower';
import type { ReadItem } from '../data/read';

let dispatcher: Dispatcher;
let element: HTMLElement;
/** A fetch that stands for the dispatcher in place of it. */
let failing: Dispatcher['fetch'] | undefined;

async function settle(): Promise<void> {
  await vi.advanceTimersByTimeAsync(1);
  TestBed.tick();
  await vi.advanceTimersByTimeAsync(1);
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
const table = () => page().querySelector('hx-data-table')!;
/** The items the table shows, in its order. */
const shown = () => [...page().querySelectorAll<HTMLElement>('[data-item]')].map(clean);
const rowOf = (key: string) => table().querySelector(`[data-item="${key}"]`)!.closest('tr')!;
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
  [...table().querySelectorAll<HTMLButtonElement>('thead button')]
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
    expect(clean(rowOf('acme/shop#3'))).toContain('Pull request None');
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

  it('has each filter in the heading of its column, and the repository above the table', async () => {
    await render('/items');

    const heading = (id: string) =>
      clean(field(id).closest('th')!.querySelector('.hx-data-table-header-content > :first-child')!);
    expect(heading('search')).toBe('Title');
    expect(heading('step')).toBe('Step');
    expect(heading('user')).toBe('User');
    expect(heading('priority')).toBe('Priority');
    expect(field('repo').closest('hx-data-table')).toBeNull();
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
      (by === 'row' ? row : row.querySelector<HTMLAnchorElement>('a.title')!).click();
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
  const press = async (label: string) => {
    table().querySelector<HTMLButtonElement>(`button[aria-label="${label}"]`)!.click();
    await settle();
  };

  it('shows one page of 2,000 items, and keeps the page in the address', async () => {
    await render('/items', many());

    expect(shown()).toHaveLength(50);
    expect(shown()[0]).toBe('#2000');

    await press('Next page');
    expect(shown()[0]).toBe('#1950');
    expect(params().get('page')).toBe('2');
    await reload();
    expect(shown()[0]).toBe('#1950');

    // Another choice starts at the first page.
    await sortBy('Number');
    expect(shown()[0]).toBe('#1');
    expect(params().has('page')).toBe(false);
  });

  it('writes the range of a page with German figures with a German browser', async () => {
    vi.spyOn(navigator, 'languages', 'get').mockReturnValue(['de-DE']);
    vi.spyOn(navigator, 'language', 'get').mockReturnValue('de-DE');
    await render('/items', many());
    const range = () => clean(page().querySelector('.range')!);

    expect(range()).toBe('1 - 50 of 2.000');
    // The report of Helix, which writes 2000, is off.
    expect(table().querySelector('.hx-paginator-report')).toBeNull();

    await press('Next page');
    expect(range()).toBe('51 - 100 of 2.000');

    // Another region counts at once.
    chooseRegion('en-US');
    await settle();
    expect(range()).toBe('51 - 100 of 2,000');
  });

  it('starts at the first page with another repository', async () => {
    await render('/items?page=3', [...many(), { ...item(1), repo: 'acme/app' }]);

    await pick('repo', 'acme/shop');

    expect(params().has('page')).toBe(false);
    expect(shown()[0]).toBe('#2000');
  });

  it('shows the last page for one behind it', async () => {
    await render('/items?page=99', many());

    expect(shown()).toHaveLength(50);
    expect(shown()[0]).toBe('#50');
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
