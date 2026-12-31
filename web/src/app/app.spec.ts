import { existsSync, readFileSync } from 'node:fs';
import { dirname, resolve } from 'node:path';
import { Component, Type } from '@angular/core';
import { TestBed } from '@angular/core/testing';
import { Router } from '@angular/router';
import ts from 'typescript';
import { Dispatcher, FakeSession, item, origin, state } from '../testing/dispatcher';
import { App } from './app';
import { appConfig } from './app.config';
import { routes } from './app.routes';
import { BROWSER } from './auth/browser';
import { Session } from './auth/session';
import { FETCH } from './data/api';
import { Follower } from './data/follower';

// jsdom has no matchMedia; the shell and the theme ask it for the width and the color scheme.
function stubMatchMedia(): void {
  window.matchMedia = (query: string) =>
    ({
      matches: false,
      media: query,
      addEventListener: () => undefined,
      removeEventListener: () => undefined,
    }) as unknown as MediaQueryList;
}

let session: FakeSession;
let dispatcher: Dispatcher;
let assigned: string[];

async function render(path: string): Promise<HTMLElement> {
  TestBed.configureTestingModule({
    providers: [
      appConfig.providers,
      { provide: Session, useValue: session },
      { provide: FETCH, useValue: dispatcher.fetch },
      { provide: BROWSER, useValue: { href: () => origin + path, assign: (url: string) => assigned.push(url) } },
    ],
  });
  const fixture = TestBed.createComponent(App);
  await TestBed.inject(Router).navigateByUrl(path);
  // The state arrives.
  await new Promise((resolve) => setTimeout(resolve));
  await fixture.whenStable();
  return fixture.nativeElement as HTMLElement;
}

/**
 * What the first load takes: every file and package that `src/main.ts` reaches
 * with static imports. `import()` and `import type` load nothing at the start.
 */
function firstLoad(): { files: string[]; packages: string[] } {
  // `ng test` runs in web/.
  const files = new Set([resolve(process.cwd(), 'src/main.ts')]);
  const packages = new Set<string>();
  for (const file of files) {
    const source = ts.createSourceFile(file, readFileSync(file, 'utf8'), ts.ScriptTarget.Latest);
    for (const statement of source.statements) {
      if (
        !(ts.isImportDeclaration(statement) || ts.isExportDeclaration(statement)) ||
        !statement.moduleSpecifier ||
        (ts.isImportDeclaration(statement)
          ? statement.importClause?.phaseModifier === ts.SyntaxKind.TypeKeyword
          : statement.isTypeOnly)
      ) {
        continue;
      }
      const from = (statement.moduleSpecifier as ts.StringLiteral).text;
      if (!from.startsWith('.')) {
        packages.add(from);
        continue;
      }
      const path = resolve(dirname(file), from);
      files.add(existsSync(`${path}.ts`) ? `${path}.ts` : resolve(path, 'index.ts'));
    }
  }
  return { files: [...files], packages: [...packages] };
}

const press = (element: HTMLElement, name: string) =>
  [...element.querySelectorAll('button')].find((b) => b.textContent?.trim() === name)!.click();

describe('App', () => {
  beforeEach(() => {
    stubMatchMedia();
    session = new FakeSession();
    dispatcher = new Dispatcher();
    dispatcher.snapshot = state(1, { items: [item(42)] });
    assigned = [];
  });

  it('shows the frame: navigation, page header and status bar', async () => {
    const element = await render('/');

    expect(element.querySelector('hx-nav-rail')?.textContent).toContain('Control room');
    expect(element.querySelector('hx-page-header h1')?.textContent).toContain('Control room');
    expect(element.querySelector('hx-status-bar')?.textContent).toContain('partition');
  });

  describe('the warnings of the status bar', () => {
    const red = { repo: 'acme/shop', branch: 'main', commit: 'abc', since: '2026-12-22T09:00:00Z' };
    const mac = {
      user: 'alice',
      name: 'mac',
      tags: ['linux'],
      slots: 2,
      used: 1,
      free: 1,
      last_seen: '2026-12-22T10:00:00Z',
      accounts_at_limit: [],
      version: 'v1.3.0',
      version_differs: true,
    };

    it('counts them in a narrow window, and lists each one when the number is opened', async () => {
      dispatcher.snapshot = state(1, { items: [item(42)], red_bases: [red], workers: [mac] });

      const element = await render('/');
      const count = element.querySelector<HTMLButtonElement>('hx-status-bar button.warnings-count');

      expect(count?.textContent?.trim()).toBe('2');
      expect(count?.getAttribute('aria-label')).toBe('2 warnings, open the list');
      expect(element.querySelector('.warnings-list')).toBeNull();

      count!.click();
      await new Promise((resolve) => setTimeout(resolve));
      TestBed.tick();

      // The popover puts its panel where it likes, so the list is searched in the document.
      const list = document.querySelector('.warnings-list')?.textContent ?? '';
      expect(list).toContain('The base of acme/shop is red');
      expect(list).toContain('acme/shop: main');
      expect(list).toContain('mac runs another version');
      expect(list).toContain('mac: v1.3.0');
    });

    it('counts a single red base as one warning', async () => {
      dispatcher.snapshot = state(1, { items: [item(42)], red_bases: [red] });

      const element = await render('/');

      expect(element.querySelector('hx-status-bar button.warnings-count')?.textContent?.trim()).toBe(
        '1',
      );
    });

    it('shows no count without a warning', async () => {
      const element = await render('/');

      expect(element.querySelector('hx-status-bar button.warnings-count')).toBeNull();
    });
  });

  it('shows the icon in the navigation', async () => {
    const element = await render('/');

    expect(element.querySelector('hx-nav-rail img')?.getAttribute('src')).toBe('favicon.svg');
  });

  describe('the collapsed navigation', () => {
    // jsdom has no localStorage here.
    let stored: Map<string, string>;
    beforeEach(() => {
      stored = new Map();
      vi.stubGlobal('localStorage', {
        getItem: (key: string) => stored.get(key) ?? null,
        setItem: (key: string, value: string) => void stored.set(key, value),
        removeItem: (key: string) => void stored.delete(key),
      });
    });
    afterEach(() => vi.unstubAllGlobals());

    const collapsed = (element: HTMLElement) =>
      !!element.querySelector('hx-nav-rail .helix-nav-rail-collapsed');

    it('stays collapsed after the update, and after the next load', async () => {
      // What helix-shell wrote.
      stored.set('helix.nav-rail.collapsed', 'true');

      expect(collapsed(await render('/'))).toBe(true);
      // Taken over once: the old value goes when the new one is written.
      await new Promise((resolve) => setTimeout(resolve));
      expect(stored.has('helix.nav-rail.collapsed')).toBe(false);

      TestBed.resetTestingModule();
      dispatcher = new Dispatcher();
      dispatcher.snapshot = state(1, { items: [item(42)] });

      expect(collapsed(await render('/'))).toBe(true);
    });

    it.each([
      ['nothing was saved', null],
      ['it was open', 'false'],
    ])('is open when %s', async (_, value) => {
      if (value !== null) {
        stored.set('helix.nav-rail.collapsed', value);
      }

      expect(collapsed(await render('/'))).toBe(false);
    });
  });

  it('switches between light and dark', async () => {
    const element = await render('/');
    const button = element.querySelector<HTMLButtonElement>('hx-dark-mode-action button');
    const dark = () => document.documentElement.classList.contains('app-dark');
    const before = dark();

    button?.click();
    TestBed.tick();

    expect(button).not.toBeNull();
    expect(button?.getAttribute('aria-label')).toBe('Toggle dark mode');
    expect(dark()).toBe(!before);
  });

  describe('the entry of the current page', () => {
    const current = (element: HTMLElement) =>
      [...element.querySelectorAll('hx-nav-rail [aria-current]')].map((link) => ({
        label: link.textContent?.trim(),
        current: link.getAttribute('aria-current'),
        marked: link.classList.contains('active'),
      }));
    const marked = (label: string) => [{ label, current: 'page', marked: true }];

    it.each([
      ['/', 'Control room'],
      ['/?repo=acme%2Fshop', 'Control room'],
      ['/board', 'Board'],
      ['/board?repo=acme%2Fshop', 'Board'],
      ['/releases', 'Releases'],
      ['/intake', 'Intake'],
      ['/intake?repo=acme%2Fshop', 'Intake'],
      ['/flows', 'Flows'],
      ['/flows/default/10', 'Flows'],
      ['/workers', 'Workers'],
      ['/items', 'Items'],
      ['/tasks', 'Tasks'],
      ['/tasks/acme/shop/3', 'Tasks'],
      ['/items?repo=acme%2Fshop&q=a', 'Items'],
      ['/dashboard', 'Dashboard'],
      ['/settings', 'Settings'],
      ['/settings/workers', 'Settings'],
      ['/settings/repositories/acme/shop/settings', 'Settings'],
      ['/items/acme/shop/42', 'Control room'],
      ['/no/such/page', 'Control room'],
    ])('is marked alone on %s: %s', async (path, label) => {
      const element = await render(path);

      expect(current(element)).toEqual(marked(label));
    });

    it('moves with each navigation', async () => {
      const element = await render('/board');

      for (const [path, label] of [
        ['/', 'Control room'],
        ['/settings', 'Settings'],
        ['/items', 'Items'],
        ['/items/acme/shop/42', 'Control room'],
        ['/workers', 'Workers'],
        ['/', 'Control room'],
      ]) {
        await TestBed.inject(Router).navigateByUrl(path);
        TestBed.tick();

        expect(current(element), path).toEqual(marked(label));
      }
    });
  });

  it('leads an unknown path to the start page', async () => {
    await render('/no/such/page');

    expect(TestBed.inject(Router).url).toBe('/');
  });

  it('shows the name of the person', async () => {
    const element = await render('/');

    expect(element.querySelector('hx-topbar button.person')?.textContent).toContain('Alice Doe');
  });

  it('says in the frame when the state could not be read while the stream lives', async () => {
    const element = await render('/');
    expect(element.textContent).not.toContain('Not up to date');

    dispatcher.states.push(Dispatcher.answer({}, 500));
    await TestBed.inject(Follower).reread();
    TestBed.tick();
    expect(element.textContent).toContain('Not up to date');

    await TestBed.inject(Follower).reread();
    TestBed.tick();
    expect(element.textContent).not.toContain('Not up to date');
  });

  it('says in the frame when the connection is lost', async () => {
    dispatcher.events.push(new TypeError('offline'));

    const element = await render('/');

    expect(element.querySelector('hx-status-bar')?.textContent).toContain('Connection lost');
    expect(element.querySelector('[role="status"].announce')?.textContent).toContain(
      'Connection lost',
    );
  });

  it('offers to sign in', async () => {
    session.starts = 'signedOut';

    const element = await render('/');

    expect(element.querySelector('h1')?.textContent).toBe('Sign in');
    expect(element.querySelector('hx-nav-rail')).toBeNull();
    press(element, 'Sign in');
    expect(session.signIns).toBe(1);
  });

  it('says so when the sign-in cannot be reached', async () => {
    session.starts = 'signedOut';
    session.reachable = false;
    const element = await render('/');

    press(element, 'Sign in');
    await new Promise((resolve) => setTimeout(resolve));
    TestBed.tick();

    expect(element.querySelector('h1')?.textContent).toBe('The dispatcher cannot be reached');
    expect(element.querySelector('button')?.textContent?.trim()).toBe('Try now');
    TestBed.inject(Follower).stop();
  });

  it('says that the session ended', async () => {
    session.renewal = 'ended';
    dispatcher.states.push(Dispatcher.answer({}, 401));

    const element = await render('/');

    expect(element.querySelector('h1')?.textContent).toBe('Your session ended');
    press(element, 'Sign in again');
    expect(session.signIns).toBe(1);
  });

  it('shows the id of an account without a link, to copy', async () => {
    const written: string[] = [];
    Object.defineProperty(navigator, 'clipboard', {
      configurable: true,
      value: { writeText: async (text: string) => void written.push(text) },
    });
    dispatcher.states.push(
      Dispatcher.answer({ error: 'account_not_linked', sub: 'sub-1' }, 403),
    );

    const element = await render('/');

    expect(element.querySelector('h1')?.textContent).toBe('Your account is not linked');
    expect(element.querySelector('code.sub')?.textContent).toBe('sub-1');
    press(element, 'Copy id');
    expect(written).toEqual(['sub-1']);
  });

  it('says that the dispatcher cannot be reached', async () => {
    dispatcher.states.push(new TypeError('offline'));

    const element = await render('/');

    expect(element.querySelector('h1')?.textContent).toBe('The dispatcher cannot be reached');
  });

  it('shows an empty instance the first steps', async () => {
    dispatcher.snapshot = state(0);

    const element = await render('/');

    expect(element.querySelectorAll('app-control-room app-checklist li')).toHaveLength(6);
  });

  it('loads no chart code and no page with the first load', () => {
    const { files, packages } = firstLoad();

    // The walk is one that finds what is there.
    expect(files.some((file) => file.endsWith('/app/pause/pause-frame.ts'))).toBe(true);
    expect(packages).toContain('@gravionlabs/helix-app/web');
    expect(packages.filter((name) => /chart/i.test(name))).toEqual([]);
    expect(
      files.filter((file) =>
        /\/(control-room|checklist|first-steps|board|dashboard-page|trend-chart|settings-page|item\/item|items-page|workers-page|releases-page|intake-page|flows-page|flow-page)\.ts$/.test(file),
      ),
    ).toEqual([]);
  });

  it.each([
    ['/', 'app-control-room'],
    ['/board', 'app-board'],
    ['/dashboard', 'app-dashboard-page'],
    ['/items', 'app-items-page'],
    ['/intake', 'app-intake-page'],
    ['/flows', 'app-flows-page'],
    ['/flows/default', 'app-flow-page'],
    ['/settings', 'app-settings-page'],
    ['/items/GravionLabs/partition/42', 'app-item'],
  ])('loads the page of %s when it is opened', async (path, page) => {
    const element = await render(path);

    expect(element.querySelector(page)).not.toBeNull();
    expect(element.querySelector('app-page-load')?.textContent?.trim()).toBe('');
  });

  describe('a page whose code is loaded', () => {
    let loaded: (component: Type<unknown>) => void;
    let failed: (error: Error) => void;

    @Component({ template: 'The slow page' })
    class SlowPage {}

    /** The app at the control room, with a page whose code arrives when the test says so. */
    async function open(mayOpen: () => boolean | Promise<boolean> = () => true) {
      const element = await render('/');
      const router = TestBed.inject(Router);
      router.resetConfig([
        { path: 'slow', loadComponent: load, canActivate: [mayOpen] },
        ...routes,
      ]);
      const settle = async () => {
        await new Promise((resolve) => setTimeout(resolve));
        TestBed.tick();
      };
      const go = async (path: string) => {
        void router.navigateByUrl(path).catch(() => undefined);
        await settle();
      };
      const shown = () => element.querySelector('app-page-load')!.textContent!.trim();
      return { element, go, settle, shown };
    }

    const load = () =>
      new Promise<Type<unknown>>((resolve, reject) => {
        loaded = resolve;
        failed = reject;
      });

    it('shows that it is loading, until the page is there', async () => {
      const { element, go, settle, shown } = await open();

      await go('/slow');

      expect(shown()).toBe('Loading the page …');
      expect(element.querySelector('app-page-load [role="status"]')).not.toBeNull();
      expect(element.querySelector('hx-progress-spinner')).not.toBeNull();

      loaded(SlowPage);
      await settle();

      expect(shown()).toBe('');
      expect(element.textContent).toContain('The slow page');
    });

    it('stops showing it when the user goes elsewhere', async () => {
      const { go, settle, shown } = await open();
      await go('/slow');

      await go('/board');

      expect(shown()).toBe('');

      // What arrives or fails late is not the matter of the page the user is on.
      failed(new TypeError('offline'));
      await settle();
      expect(shown()).toBe('');
    });

    it('shows that it is loading again when the address changes meanwhile', async () => {
      const { go, shown } = await open();
      await go('/slow');

      await go('/slow?repo=GravionLabs/partition');

      expect(shown()).toBe('Loading the page …');
    });

    it('does not say it is loading while a guard waits for an answer', async () => {
      const { go, shown } = await open(() => new Promise<boolean>(() => undefined));

      await go('/slow');

      expect(shown()).toBe('');
    });

    it('says what to do when it cannot be loaded, and loads the app anew there', async () => {
      const { element, go, settle, shown } = await open();
      await go('/slow?repo=a');

      failed(new TypeError('Failed to fetch dynamically imported module'));
      await settle();

      expect(element.querySelector('app-page-load [role="alert"]')?.textContent).toContain(
        'The page could not be loaded. Check the connection, then reload the page.',
      );
      expect(shown()).not.toContain('Loading the page');
      press(element, 'Reload the page');
      expect(assigned).toEqual(['/slow?repo=a']);
    });

    it('takes the failure away when another page is opened, also the one before', async () => {
      const { go, settle, shown } = await open();

      for (const next of ['/board', '/?repo=a', '/']) {
        await go('/slow');
        failed(new TypeError('offline'));
        await settle();
        expect(shown()).toContain('could not be loaded');

        await go(next);

        expect(shown()).toBe('');
      }
    });

    it('keeps a failure that comes before there is a state', async () => {
      let answer: (response: Response) => void;
      dispatcher.states.push(new Promise<Response>((resolve) => (answer = resolve)));
      const { element, go, settle, shown } = await open();
      expect(element.querySelector('hx-nav-rail')).toBeNull();
      await go('/slow');
      failed(new TypeError('offline'));
      await settle();

      answer!(Dispatcher.answer(dispatcher.snapshot));
      await settle();

      expect(element.querySelector('hx-nav-rail')).not.toBeNull();
      expect(shown()).toContain('could not be loaded');
    });

    it('tries again when the page is opened again', async () => {
      const { go, settle, shown } = await open();
      await go('/slow');
      failed(new TypeError('offline'));
      await settle();

      await go('/slow');

      expect(shown()).toBe('Loading the page …');
      loaded(SlowPage);
      await settle();
      expect(shown()).toBe('');
    });
  });
});
