import { TestBed } from '@angular/core/testing';
import { Router } from '@angular/router';
import { HxNavigationState } from '@gravionlabs/helix-app/web';
import { Dispatcher, FakeSession, item, origin, state } from '../testing/dispatcher';
import { flows } from '../testing/flows';
import { App } from './app';
import { appConfig } from './app.config';
import { BROWSER } from './auth/browser';
import { Session } from './auth/session';
import { FETCH } from './data/api';
import { Docs } from './data/docs';
import { Follower } from './data/follower';

let dispatcher: Dispatcher;
let element: HTMLElement;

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
  // Computed styles need the element in the document.
  document.body.append(element);
  await TestBed.inject(Router).navigateByUrl(path);
  await new Promise((resolve) => setTimeout(resolve));
  await fixture.whenStable();
}

const crumbs = () =>
  [...element.querySelectorAll('hx-topbar hx-breadcrumb .hx-breadcrumb-link')].map((entry) =>
    entry.textContent!.trim(),
  );

const shown = (e: Element | null): boolean =>
  !e || (getComputedStyle(e).display !== 'none' && shown(e.parentElement));

/** The headings that name the page, as far as they show. */
const names = (name: string) =>
  [...element.querySelectorAll('h1, h2, h3')].filter(
    (e) => e.textContent!.trim() === name && shown(e),
  ).length;

describe('the header of a page', () => {
  beforeEach(() => {
    window.matchMedia = (query: string) =>
      ({
        matches: false,
        media: query,
        addEventListener: () => undefined,
        removeEventListener: () => undefined,
      }) as unknown as MediaQueryList;
    vi.stubGlobal(
      'ResizeObserver',
      class {
        observe(): void {}
        unobserve(): void {}
        disconnect(): void {}
      },
    );
    dispatcher = new Dispatcher();
    dispatcher.snapshot = state(1, { items: [item(42)] });
    dispatcher.flows = flows;
    dispatcher.itemParts = {
      0: Dispatcher.answer({
        version: 1,
        repo: 'acme/shop',
        number: 42,
        events: [],
        position: 1,
        more: false,
      }),
    };
  });

  afterEach(() => {
    TestBed.inject(Follower).stop();
    TestBed.resetTestingModule();
    document.body.innerHTML = '';
    vi.unstubAllGlobals();
  });

  it.each([
    ['/', 'Control room'],
    ['/board', 'Board'],
    ['/items', 'Items'],
    ['/releases', 'Releases'],
    ['/intake', 'Intake'],
    ['/flows', 'Flows'],
    ['/flows/default', 'default'],
    ['/tasks', 'Tasks'],
    ['/workers', 'Workers'],
    ['/dashboard', 'Dashboard'],
    // Without a title the number is the name.
    ['/items/acme/shop/42', '#42'],
  ])('names the page %s once', async (path, name) => {
    await render(path);

    await vi.waitFor(() => expect(element.querySelector('hx-page-header h1')).not.toBeNull());
    expect(names(name)).toBe(1);
  });

  it.each([
    ['/', ['Control room']],
    ['/board', ['Board']],
    ['/items', ['Items']],
    ['/releases', ['Releases']],
    ['/intake', ['Intake']],
    ['/flows', ['Flows']],
    ['/flows/default', ['Flows', 'default']],
    ['/flows/default/10', ['Flows', 'default']],
    ['/tasks', ['Tasks']],
    ['/tasks/acme/shop/3', ['Tasks', '#3']],
    ['/workers', ['Workers']],
    ['/dashboard', ['Dashboard']],
    ['/settings', ['Settings']],
    ['/settings/cost-limit', ['Settings', 'Cost limit']],
    ['/settings/labels', ['Settings', 'Labels']],
    ['/settings/repositories/acme/shop/settings', ['Settings', 'Repositories', 'acme/shop']],
    ['/settings/repositories/acme/shop/intake', ['Settings', 'Repositories', 'acme/shop']],
    ['/settings/no/such/page', ['Settings']],
    ['/items/acme/shop/42', ['Control room', '#42']],
    ['/first-steps', ['First steps']],
  ])('has the breadcrumb of %s in the top bar, and no other', async (path, entries) => {
    await render(path);

    // Home first; it has an icon alone.
    await vi.waitFor(() => expect(crumbs()).toEqual(['', ...entries]));
    const links = [...element.querySelectorAll('hx-topbar hx-breadcrumb a')];
    expect(links).toHaveLength(entries.length);
    expect(links[0].getAttribute('aria-label')).toBe('Home');
    expect(links[0].getAttribute('href')).toBe('/');
    expect(
      element.querySelector('hx-topbar hx-breadcrumb [aria-current="page"]')!.textContent!.trim(),
    ).toBe(entries.at(-1));
    expect(element.querySelectorAll('hx-breadcrumb')).toHaveLength(1);
    expect(element.querySelector('.layout-main hx-breadcrumb')).toBeNull();
    expect(shown(element.querySelector('.layout-topbar-title'))).toBe(false);
  });

  it('keeps the query of the address in every link of the breadcrumb', async () => {
    await render('/flows/default?repo=acme%2Fshop');

    await vi.waitFor(() => expect(crumbs()).toEqual(['', 'Flows', 'default']));
    const links = () =>
      [...element.querySelectorAll('hx-breadcrumb a')].map((a) => a.getAttribute('href'));
    expect(links()).toEqual(['/?repo=acme%2Fshop', '/flows?repo=acme%2Fshop']);

    element.querySelectorAll<HTMLAnchorElement>('hx-breadcrumb a')[1].click();

    await vi.waitFor(() => expect(crumbs()).toEqual(['', 'Flows']));
    expect(TestBed.inject(Router).url).toBe('/flows?repo=acme%2Fshop');
  });

  it('takes the end of the breadcrumb away with the page that set it', async () => {
    await render('/settings/labels');
    await vi.waitFor(() => expect(crumbs()).toEqual(['', 'Settings', 'Labels']));

    for (const [path, entries] of [
      ['/items/acme/shop/42', ['Settings', '#42']],
      ['/board', ['Board']],
      ['/settings', ['Settings']],
    ] as const) {
      await TestBed.inject(Router).navigateByUrl(path);
      await vi.waitFor(() => expect(crumbs(), path).toEqual(['', ...entries]));
    }
  });

  const rail = () => element.querySelector('hx-nav-rail aside')!;
  const search = () => rail().querySelector<HTMLButtonElement>('button.search');
  const palette = () => document.querySelector('[role="dialog"][aria-label="Search"]');

  it('has the search at the top of the navigation, before its entries', async () => {
    await render('/');

    await vi.waitFor(() => expect(search()).not.toBeNull());
    expect(search()!.nextElementSibling).toBe(rail().querySelector('nav'));
    expect(search()!.textContent).toContain('Search');
    expect(search()!.getAttribute('aria-keyshortcuts')).toBe('Control+K');
    expect(element.querySelector('hx-topbar .search')).toBeNull();

    search()!.click();

    await vi.waitFor(() => expect(palette()).not.toBeNull());
  });

  it('keeps the search in the collapsed navigation', async () => {
    await render('/');
    await vi.waitFor(() => expect(search()).not.toBeNull());

    rail().querySelector<HTMLButtonElement>('.helix-nav-rail-collapse-button')!.click();

    await vi.waitFor(() => expect(search()!.classList).toContain('collapsed'));
    expect(search()!.title).toBe('Search');
    search()!.click();
    await vi.waitFor(() => expect(palette()).not.toBeNull());
    // The navigation stays for the other tests.
    TestBed.inject(HxNavigationState).toggleSidebar();
  });

  it('closes the drawer of a narrow window when the search is opened in it', async () => {
    const width = window.innerWidth;
    window.innerWidth = 400;
    try {
      await render('/');
      await vi.waitFor(() => expect(search()).not.toBeNull());
      const navigation = TestBed.inject(HxNavigationState);
      element.querySelector<HTMLButtonElement>('.layout-menu-button')!.click();
      expect(navigation.mobileMenuActive()).toBe(true);

      search()!.click();

      await vi.waitFor(() => expect(palette()).not.toBeNull());
      expect(navigation.mobileMenuActive()).toBe(false);
    } finally {
      window.innerWidth = width;
    }
  });

  const sections = () =>
    [...rail().querySelectorAll('.helix-nav-rail-group')].map((group) => [
      group.querySelector('.helix-nav-rail-section')?.textContent!.trim() ?? '',
      [...group.querySelectorAll('.helix-nav-rail-link')].map((link) => link.textContent!.trim()),
    ]);

  it('has the entries in sections, Control room on top and Settings at the end', async () => {
    await render('/');
    // As a dispatcher with links into the documentation serves it.
    TestBed.inject(Docs).set('https://docs.example');

    await vi.waitFor(() =>
      expect(sections()).toEqual([
        ['', ['Control room']],
        ['Work', ['Board', 'Intake', 'Items', 'Releases']],
        ['Factory', ['Flows', 'Tasks', 'Workers']],
        ['Insight', ['Dashboard']],
        // The first steps and the documentation, a group of its own.
        ['', ['Help']],
        ['', ['Settings']],
      ]),
    );
  });

  it('keeps a closed section closed after a reload', async () => {
    const stored = new Map<string, string>();
    vi.stubGlobal('localStorage', {
      getItem: (key: string) => stored.get(key) ?? null,
      setItem: (key: string, value: string) => void stored.set(key, value),
      removeItem: (key: string) => void stored.delete(key),
    });
    const section = () =>
      [...rail().querySelectorAll<HTMLButtonElement>('.helix-nav-rail-section')].find(
        (b) => b.textContent!.trim() === 'Factory',
      )!;
    const list = () => section().nextElementSibling as HTMLUListElement;
    await render('/board');
    await vi.waitFor(() => expect(section()).toBeDefined());

    section().click();

    await vi.waitFor(() => expect(list().hidden).toBe(true));
    await vi.waitFor(() => expect([...stored.values()].join()).toContain('Factory'));
    TestBed.inject(Follower).stop();
    TestBed.resetTestingModule();
    document.body.innerHTML = '';

    await render('/board');

    await vi.waitFor(() => expect(list().hidden).toBe(true));
    expect(section().getAttribute('aria-expanded')).toBe('false');
  });

  it('marks the entry of the open page in the collapsed navigation', async () => {
    await render('/flows/default');
    await vi.waitFor(() => expect(search()).not.toBeNull());

    rail().querySelector<HTMLButtonElement>('.helix-nav-rail-collapse-button')!.click();

    await vi.waitFor(() => expect(rail().querySelector('.helix-nav-rail-section')).toBeNull());
    const marked = [...rail().querySelectorAll('[aria-current="page"]')];
    expect(marked.map((link) => link.getAttribute('href'))).toEqual(['/flows']);
    TestBed.inject(HxNavigationState).toggleSidebar();
  });

  it.each([
    ['/', ['repo']],
    ['/board', ['repo', 'group']],
    ['/items', ['repo']],
    ['/releases', ['repo']],
    ['/intake', ['repo']],
    ['/tasks', ['repo', 'days']],
    ['/workers', ['repo']],
    ['/dashboard', ['repo', 'days']],
  ])('has the filters of %s in it, as labeled selects', async (path, filters) => {
    await render(path);

    await vi.waitFor(() =>
      expect(element.querySelector('hx-page-header .hx-page-header-actions #repo')).not.toBeNull(),
    );
    const header = element.querySelector('hx-page-header:not(.layout-topbar-title)')!;
    for (const id of filters) {
      const control = header.querySelector(`.hx-page-header-actions #${id}`)!;
      expect(control.closest('hx-select')).not.toBeNull();
      expect(header.querySelector(`label[for="${id}"]`)?.textContent!.trim()).toBeTruthy();
    }
    // The label of the open issues filters their card, not the page.
    const ofPage = [...element.querySelectorAll('app-filter-select')].filter(
      (select) => !select.closest('app-open-issues'),
    );
    expect(ofPage.length).toBe(filters.length);
  });
});
