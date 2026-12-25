import { TestBed } from '@angular/core/testing';
import { Router } from '@angular/router';
import { Dispatcher, FakeSession, item, origin, state } from '../testing/dispatcher';
import { flows } from '../testing/flows';
import { App } from './app';
import { appConfig } from './app.config';
import { BROWSER } from './auth/browser';
import { Session } from './auth/session';
import { FETCH } from './data/api';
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

const shown = (e: Element | null): boolean =>
  !e || (getComputedStyle(e).display !== 'none' && shown(e.parentElement));

/** The places that name the page: its headings and the end of a breadcrumb, as far as they show. */
const names = (name: string) =>
  [...element.querySelectorAll('h1, h2, h3, hx-breadcrumb [aria-current="page"]')].filter(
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

  it('keeps the name in the top bar of a page without a header', async () => {
    await render('/settings');

    await vi.waitFor(() =>
      expect(element.querySelector('app-settings-page')).not.toBeNull(),
    );
    expect(shown(element.querySelector('.layout-topbar-title'))).toBe(true);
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
    expect(element.querySelectorAll('app-filter-select').length).toBe(filters.length);
  });
});
