import { TestBed } from '@angular/core/testing';
import { Router } from '@angular/router';
import { Dispatcher, FakeSession, item, origin, state } from '../testing/dispatcher';
import { App } from './app';
import { appConfig } from './app.config';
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

async function render(path: string): Promise<HTMLElement> {
  TestBed.configureTestingModule({
    providers: [
      appConfig.providers,
      { provide: Session, useValue: session },
      { provide: FETCH, useValue: dispatcher.fetch },
      { provide: BROWSER, useValue: { href: () => origin + path, assign: () => undefined } },
    ],
  });
  const fixture = TestBed.createComponent(App);
  await TestBed.inject(Router).navigateByUrl(path);
  // The state arrives.
  await new Promise((resolve) => setTimeout(resolve));
  await fixture.whenStable();
  return fixture.nativeElement as HTMLElement;
}

const press = (element: HTMLElement, name: string) =>
  [...element.querySelectorAll('button')].find((b) => b.textContent?.trim() === name)!.click();

describe('App', () => {
  beforeEach(() => {
    stubMatchMedia();
    session = new FakeSession();
    dispatcher = new Dispatcher();
    dispatcher.snapshot = state(1, { items: [item(42)] });
  });

  it('shows the frame: navigation, page header and status bar', async () => {
    const element = await render('/');

    expect(element.querySelector('hx-nav-rail')?.textContent).toContain('Control room');
    expect(element.querySelector('hx-page-header h1')?.textContent).toContain('Control room');
    expect(element.querySelector('hx-status-bar')?.textContent).toContain('partition');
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
      ['/workers', 'Workers'],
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

  it('shows the name of the person, and signs out', async () => {
    const element = await render('/');
    const button = element.querySelector<HTMLButtonElement>('[aria-label="Sign out"]');

    expect(element.querySelector('hx-topbar')?.textContent).toContain('Alice Doe');
    button!.click();
    expect(session.signOuts).toBe(1);
  });

  it('says in the frame when the connection is lost', async () => {
    dispatcher.events.push(new TypeError('offline'));

    const element = await render('/');

    expect(element.querySelector('hx-topbar [role="status"]')?.textContent).toContain(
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

  it('says that an instance is empty', async () => {
    dispatcher.snapshot = state(0);

    const element = await render('/');

    expect(element.querySelector('app-control-room h2')?.textContent).toBe('Nothing here yet');
  });
});
