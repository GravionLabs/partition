import { readdirSync, readFileSync } from 'node:fs';
import { join } from 'node:path';
import { Component } from '@angular/core';
import { TestBed } from '@angular/core/testing';
import { Router } from '@angular/router';
import { Dispatcher, FakeSession, item, origin, state } from '../testing/dispatcher';
import { App } from './app';
import { appConfig } from './app.config';
import { BROWSER } from './auth/browser';
import { Session } from './auth/session';
import { FETCH } from './data/api';
import { Docs } from './data/docs';
import { Follower } from './data/follower';
import { DocLink } from './doc-link';
import { chooseRegion, region } from './room/region';

const address = 'https://docs.example/p';

afterEach(() => chooseRegion('auto'));

let dispatcher: Dispatcher;
let session: FakeSession;
let element: HTMLElement;
/** A path of the dispatcher that never answers. */
let silent = '';
let started = false;
let settle: () => Promise<void>;

async function render(path: string, docs: string | undefined = address): Promise<void> {
  TestBed.configureTestingModule({
    providers: [
      appConfig.providers,
      { provide: Session, useValue: session },
      {
        provide: FETCH,
        useValue: ((url, init) =>
          silent && String(url).includes(silent)
            ? new Promise<Response>(() => undefined)
            : dispatcher.fetch(url as string, init)) as typeof fetch,
      },
      { provide: BROWSER, useValue: { href: () => origin + path, assign: () => undefined } },
    ],
  });
  // As the sign-in does with `docs_url` of GET /config.json.
  TestBed.inject(Docs).set(docs);
  const fixture = TestBed.createComponent(App);
  started = true;
  element = fixture.nativeElement as HTMLElement;
  // The focus needs the element in the document.
  document.body.append(element);
  settle = async () => {
    await new Promise((resolve) => setTimeout(resolve));
    await fixture.whenStable();
  };
  await TestBed.inject(Router).navigateByUrl(path);
  await settle();
}

const clean = (e: Element | null | undefined) => e?.textContent?.replace(/\s+/g, ' ').trim();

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
  session = new FakeSession();
  silent = '';
  dispatcher = new Dispatcher();
  dispatcher.snapshot = state(1, {
    items: [
      { ...item(1, 'handover'), handover_code: 'checks_timeout' },
      { ...item(2, 'handover'), handover_code: 'moon_phase' },
      item(3, 'handover'),
    ],
  });
  dispatcher.itemParts = {
    0: Dispatcher.answer({
      version: 1,
      repo: 'acme/shop',
      number: 1,
      events: [],
      position: 1,
      more: false,
    }),
  };
});

afterEach(() => {
  // Only the tests of the whole app started one.
  if (started) {
    TestBed.inject(Follower).stop();
    started = false;
  }
  TestBed.resetTestingModule();
  document.body.innerHTML = '';
  vi.unstubAllGlobals();
  vi.restoreAllMocks();
});

const guides = () =>
  [...element.querySelectorAll<HTMLAnchorElement>('app-handover-help a')].map((a) => [
    a.getAttribute('href'),
    clean(a),
    a.getAttribute('target'),
    a.getAttribute('rel'),
  ]);
const guide = (hash: string) => [
  `${address}/handover${hash}`,
  'What can I do?',
  '_blank',
  'noopener',
];

describe('"What can I do?" of a handover', () => {
  it('leads in "Needs you" to the section of the code, else to the top of the guide', async () => {
    await render('/');

    await vi.waitFor(() =>
      expect(guides()).toEqual([guide('#checks_timeout'), guide(''), guide('')]),
    );
  });

  it.each([
    [1, '#checks_timeout'],
    [2, ''],
    [3, ''],
  ])('is on the page of item %i', async (number, hash) => {
    await render(`/items/acme/shop/${number}`);

    await vi.waitFor(() => expect(guides()).toEqual([guide(hash)]));
  });

  it.each(['/', '/items/acme/shop/1'])('is not shown on %s with the links off', async (path) => {
    await render(path, '');

    await vi.waitFor(() => expect(element.textContent).toContain('checks did not finish'));
    expect(element.textContent).not.toContain('What can I do?');
  });
});

describe('the entry "Help" of the navigation', () => {
  const entry = (name: string) =>
    [...element.querySelectorAll<HTMLElement>('hx-nav-rail a')].find((a) => clean(a) === name);
  const openHelp = async () => {
    entry('Help')!.click();
    await settle();
  };

  it.each(['click', 'Enter'])('opens the documentation in a new tab on %s', async (how) => {
    const open = vi.spyOn(window, 'open').mockReturnValue(null);
    await render('/board');
    await openHelp();

    if (how === 'click') {
      entry('Documentation')!.click();
    } else {
      entry('Documentation')!.dispatchEvent(
        new KeyboardEvent('keydown', { key: 'Enter', bubbles: true }),
      );
    }

    expect(open).toHaveBeenCalledTimes(1);
    expect(open).toHaveBeenCalledWith(address, '_blank', 'noopener');
    expect(TestBed.inject(Router).url).toBe('/board');
  });

  it('opens the checklist again, also with items', async () => {
    await render('/');
    expect(element.querySelector('app-checklist')).toBeNull();
    await openHelp();

    entry('First steps')!.click();

    await vi.waitFor(() =>
      expect(element.querySelectorAll('app-first-steps app-checklist li')).toHaveLength(6),
    );
    expect(TestBed.inject(Router).url).toBe('/first-steps');
  });

  it('has the checklist alone with the links off', async () => {
    await render('/board', '');
    await openHelp();

    expect(entry('First steps')).toBeDefined();
    expect(entry('Documentation')).toBeUndefined();
  });
});

describe('the panel of the name in the top bar', () => {
  const name = () => element.querySelector<HTMLButtonElement>('hx-topbar button.person')!;
  const panel = () => document.querySelector<HTMLElement>('[role="dialog"][aria-label="Your account"]');
  const signOut = () =>
    [...panel()!.querySelectorAll('button')].find((b) => clean(b) === 'Sign out')!;
  const open = async () => {
    name().focus();
    // Enter and Space click a native button.
    name().click();
    await settle();
  };

  it('opens with the name, the user and each role, and signs out', async () => {
    dispatcher.me = { user: 'alice', roles: ['admin', 'operator', 'prompt_editor'] };
    await render('/');
    expect(clean(name())).toBe('Alice Doe');
    expect(name().getAttribute('aria-haspopup')).toBe('dialog');
    expect(name().getAttribute('aria-expanded')).toBe('false');
    expect(panel()).toBeNull();

    await open();

    expect(name().getAttribute('aria-expanded')).toBe('true');
    expect(clean(panel())).toContain('Alice Doe');
    expect(clean(panel())).toContain('User of partition: alice');
    const roles = [...panel()!.querySelectorAll('li')].map(clean);
    expect(roles.map((r) => r!.split(':')[0])).toEqual(['admin', 'operator', 'prompt editor']);
    for (const role of roles) {
      expect(role!.split(':')[1].trim().length).toBeGreaterThan(10);
    }
    expect(clean(panel())).not.toContain('no role');
    expect(session.signOuts).toBe(0);
    signOut().click();
    expect(session.signOuts).toBe(1);
  });

  it('says that a person without a role sees only what is theirs', async () => {
    dispatcher.me = { user: 'bob', roles: [] };
    await render('/');

    await open();

    expect(clean(panel())).toContain('You have no role: you only see what is yours.');
    expect(panel()!.querySelector('li')).toBeNull();
  });

  it('shows the name and "Sign out" before GET /v1/me is answered', async () => {
    silent = '/v1/me';
    await render('/');

    await open();

    // No user and no role yet; the choice of the person is there.
    expect(clean(panel())).toMatch(/^Alice DoeRegional format .* Sign out$/);
  });

  it('offers each regional format with an example, and applies the choice', async () => {
    await render('/');
    await open();

    const radios = () => [...panel()!.querySelectorAll<HTMLInputElement>('input[type="radio"]')];
    expect(panel()!.textContent).toContain('Regional format');
    expect(radios().map((r) => clean(r.closest('label'))!.replace(/\d.*|\$.*/, ''))).toEqual([
      'Automatic',
      'Germany',
      'Switzerland',
      'France',
      'United Kingdom',
      'United States',
    ]);
    expect(clean(radios()[1].closest('label'))).toBe('Germany25.12.2026 · 12.345,6 · 3,56 $');
    expect(radios()[0].checked).toBe(true);

    radios()[1].click();
    await settle();

    expect(region()).toBe('de-DE');
    expect(radios()[1].checked).toBe(true);
  });

  it('opens with the focus on the name, so that a second Enter does not sign out', async () => {
    await render('/');

    await open();

    await vi.waitFor(() => expect(panel()!.contains(document.activeElement)).toBe(true));
    expect(clean(document.activeElement)).toBe('Alice Doe');
    expect(document.activeElement).not.toBe(signOut());
  });

  it('closes on Escape and gives the focus back to the button', async () => {
    await render('/');
    await open();
    await vi.waitFor(() => expect(panel()!.contains(document.activeElement)).toBe(true));

    document.activeElement!.dispatchEvent(
      new KeyboardEvent('keydown', { key: 'Escape', keyCode: 27, bubbles: true }),
    );
    await settle();

    expect(panel()).toBeNull();
    expect(document.activeElement).toBe(name());
    expect(name().getAttribute('aria-expanded')).toBe('false');
  });
});

describe('a document named in a text', () => {
  @Component({
    imports: [DocLink],
    template: `<app-doc-link name="docs/worker.md" />
      <app-doc-link name="docs/worker.md" section="configuration" label="the file" />`,
  })
  class Host {}

  async function links(docs: string | undefined) {
    TestBed.inject(Docs).set(docs);
    const fixture = TestBed.createComponent(Host);
    await fixture.whenStable();
    return fixture.nativeElement as HTMLElement;
  }

  // With and without a slash at its end the address gives the same links.
  it.each([address, `${address}/`])('is a link to its page below %s', async (docs) => {
    const host = await links(docs);

    const found = [...host.querySelectorAll('a')];
    expect(found.map((a) => [a.getAttribute('href'), clean(a)])).toEqual([
      [`${address}/worker`, 'docs/worker.md'],
      [`${address}/worker#configuration`, 'the file'],
    ]);
    for (const a of found) {
      expect(a.getAttribute('target')).toBe('_blank');
      expect(a.getAttribute('rel')).toBe('noopener');
    }
  });

  it.each(['', undefined])('stays as text with the links off (%s)', async (docs) => {
    const host = await links(docs);

    expect(host.querySelector('a')).toBeNull();
    expect(clean(host)).toBe('docs/worker.md the file');
  });
});

describe('the sources of the app', () => {
  // `ng test` runs in web/.
  const root = join(process.cwd(), 'src/app');
  const sources = readdirSync(root, { recursive: true, encoding: 'utf8' })
    .filter((f) => f.endsWith('.ts') && !f.endsWith('.spec.ts'))
    .map((f) => ({
      file: f,
      // Comments are no text for the user.
      text: readFileSync(join(root, f), 'utf8')
        .replace(/\/\*[\s\S]*?\*\//g, '')
        .replace(/^\s*\/\/.*$/gm, ''),
    }));

  // A file of the repository of the user, given as an example: no document of partition.
  const examples = ['docs/release-check.md'];

  /** The documents a text names without a link. */
  const unlinked = (text: string) =>
    (
      text
        .replace(/<app-doc-link\b[^>]*>/g, '')
        .match(/docs\/[\w./-]+\.md/g) ?? []
    ).filter((name) => !examples.includes(name));

  it('name no document of docs/ without a link', () => {
    expect(sources.length).toBeGreaterThan(50);
    expect(unlinked('see <code>docs/worker.md</code>')).toEqual(['docs/worker.md']);
    expect(sources.flatMap(({ file, text }) => unlinked(text).map((n) => `${file}: ${n}`))).toEqual(
      [],
    );
  });

  it('have no address of the documentation of their own', () => {
    expect(sources.filter(({ text }) => text.includes('github.io')).map((s) => s.file)).toEqual([]);
  });
});
