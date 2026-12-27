import { TestBed } from '@angular/core/testing';
import { Router } from '@angular/router';
import { Dispatcher, FakeSession, item, origin, state } from '../../testing/dispatcher';
import { App } from '../app';
import { appConfig } from '../app.config';
import { BROWSER } from '../auth/browser';
import { Session } from '../auth/session';
import { FETCH } from '../data/api';
import { Follower } from '../data/follower';
import type { ReadPause, ReadSetting } from '../data/read';
import { exact } from '../room/time';
import { pauseWithin } from './pause';
import { pauseRefusals } from './pause-rules';

let dispatcher: Dispatcher;
let element: HTMLElement;
let session: FakeSession;

async function settle(ms = 0): Promise<void> {
  await vi.advanceTimersByTimeAsync(ms);
  TestBed.tick();
  await vi.advanceTimersByTimeAsync(0);
}

async function render(path = '/'): Promise<void> {
  TestBed.configureTestingModule({
    providers: [
      appConfig.providers,
      { provide: Session, useValue: session },
      { provide: FETCH, useValue: dispatcher.fetch },
      { provide: BROWSER, useValue: { href: () => origin + path, assign: () => undefined } },
    ],
  });
  const fixture = TestBed.createComponent(App);
  element = fixture.nativeElement as HTMLElement;
  // Focus needs the element in the page.
  document.body.append(element);
  // The code of the page is loaded before the navigation ends.
  await TestBed.inject(Router).navigateByUrl(path);
  await settle(1);
}

const since = '2026-12-22T09:00:00Z';
const ofInstance: ReadPause = { reason: 'update of the machines', by: 'carol', since };
const ofShop: ReadPause = { repo: 'acme/shop', by: 'alice', since };

const repository = (repo: string, user = 'alice'): ReadSetting => ({
  name: 'repository',
  repo,
  user,
  revision: 1,
  value: {},
});

const paused = (...pauses: ReadPause[]) => state(16, { items: [item(42)], pauses });

const banners = () => [...element.querySelectorAll('app-pause hx-message')];
const text = (e: Element) => e.textContent!.replace(/\s+/g, ' ').trim();
const button = (label: string, within: ParentNode = element) =>
  [...within.querySelectorAll('button')].find((b) => text(b) === label);
const offer = () => element.querySelector<HTMLButtonElement>('hx-topbar button.pause-action');
const dialog = () => document.querySelector<HTMLElement>('[role="dialog"]');
const answer = () => element.querySelector('app-pause > [role="status"]')!;
const sent = () =>
  dispatcher.requests
    .filter((r) => /^\/v1\/(un)?pause$/.test(r.url.pathname))
    .map((r) => [r.url.pathname, JSON.parse(String(r.init.body))]);

const options = () => [...document.querySelectorAll<HTMLElement>('[role="option"]')];

async function openScopes(): Promise<void> {
  dialog()!.querySelector<HTMLElement>('[role="combobox"]')!.click();
  await settle(1);
}

async function choose(label: string): Promise<void> {
  await openScopes();
  options().find((o) => text(o) === label)!.click();
  await settle(1);
}

async function type(reason: string): Promise<void> {
  const input = dialog()!.querySelector<HTMLInputElement>('input[name="reason"]')!;
  input.value = reason;
  input.dispatchEvent(new Event('input'));
  await settle(1);
}

async function askPause(): Promise<void> {
  offer()!.click();
  await settle(1);
}

async function confirmPause(): Promise<void> {
  button('Pause', dialog()!)!.click();
  await settle(1);
}

async function pause(scope = 'acme/shop', reason = 'update'): Promise<void> {
  await askPause();
  await choose(scope);
  await type(reason);
  await confirmPause();
}

async function unpause(): Promise<void> {
  button('Unpause', banners()[0])!.click();
  await settle(1);
  button('Unpause', dialog()!)!.click();
  await settle(1);
}

describe('pauses', () => {
  beforeEach(() => {
    vi.useFakeTimers({ now: Date.parse('2026-12-22T11:00:00Z') });
    window.matchMedia = (query: string) =>
      ({
        matches: false,
        media: query,
        addEventListener: () => undefined,
        removeEventListener: () => undefined,
      }) as unknown as MediaQueryList;
    // jsdom has no layout, so the focus trap of the dialog would find nothing to focus.
    vi.spyOn(HTMLElement.prototype, 'getClientRects').mockReturnValue([{}] as never);
    Element.prototype.scrollIntoView ??= () => undefined;
    dispatcher = new Dispatcher();
    session = new FakeSession();
    dispatcher.me = { user: 'alice', roles: ['admin'] };
    dispatcher.settings = [repository('acme/shop'), repository('bob/tool', 'bob')];
    dispatcher.snapshot = paused();
  });

  afterEach(() => {
    TestBed.inject(Follower).stop();
    element.remove();
    vi.restoreAllMocks();
    vi.useRealTimers();
  });

  it.each(['/', '/board', '/workers', '/dashboard', '/settings', '/items/acme/shop/42'])(
    'shows scope, reason, person and time on %s',
    async (path) => {
      dispatcher.snapshot = paused(ofInstance, ofShop);

      await render(path);

      expect(banners().map(text)).toEqual([
        `Everything paused: the instanceReason: update of the machinesBy carol, since ${exact(Date.parse(since))}. Unpause`,
        `Everything paused: repository acme/shopNo reason was given.By alice, since ${exact(Date.parse(since))}. Unpause`,
      ]);
    },
  );

  it('is announced and does not rest on color alone', async () => {
    await render();
    const live = element.querySelector('app-pause [aria-live="polite"]')!;
    // The region is there before a pause, so that one that appears is announced.
    expect(live).not.toBeNull();
    expect(banners()).toEqual([]);

    dispatcher.snapshot = paused(ofInstance);
    await settle(15_000);

    expect(element.querySelector('app-pause [aria-live="polite"]')).toBe(live);
    expect(live.textContent).toContain('Everything paused: the instance');
    expect(live.querySelector('.pi-pause')).not.toBeNull();
  });

  it('asks for scope and reason and sends one request', async () => {
    await render();
    await askPause();
    await openScopes();
    expect(options().map(text)).toEqual(['The whole instance', 'acme/shop', 'bob/tool']);
    options()[1].click();
    await settle(1);
    await type('  update  ');
    let done!: (response: Response) => void;
    dispatcher.pauses.push(new Promise<Response>((resolve) => (done = resolve)));
    const confirm = button('Pause', dialog()!)!;

    confirm.click();
    confirm.click();
    await settle(1);
    offer()!.click();
    await settle(1);

    expect(dialog()).toBeNull();
    expect(sent()).toEqual([['/v1/pause', { repo: 'acme/shop', kind: 'new_items', reason: 'update' }]]);

    const reads = dispatcher.stateReads;
    done(Dispatcher.answer({ version: 1, changed: true, pauses: [] }));
    await settle(1);

    expect(text(answer())).toBe('Paused new items of acme/shop. Items in work go on.');
    expect(document.activeElement).toBe(answer());
    expect(dispatcher.stateReads).toBeGreaterThan(reads);
  });

  it('pauses the instance without a repository', async () => {
    await render();

    await pause('The whole instance');

    expect(sent()).toEqual([['/v1/pause', { kind: 'new_items', reason: 'update' }]]);
    expect(text(answer())).toContain('Paused new items of the instance.');
  });

  it('has the choices in a group and says what is missing on leaving a field', async () => {
    await render();
    await askPause();
    const form = dialog()!.querySelector('form')!;
    expect(form.hasAttribute('hxform')).toBe(true);
    expect(form.querySelector('fieldset')).toBeNull();
    const group = form.querySelector('[role="radiogroup"]')!;
    expect(group.querySelectorAll('input[type="radio"]').length).toBe(2);

    const reason = dialog()!.querySelector<HTMLInputElement>('input[name="reason"]')!;
    const leave = async () => {
      reason.dispatchEvent(new FocusEvent('focusout', { bubbles: true }));
      await settle(1);
    };
    await leave();
    expect(reason.getAttribute('aria-invalid')).not.toBe('true');

    button('Pause', dialog()!)!.click();
    await settle(1);
    expect(reason.getAttribute('aria-invalid')).toBe('true');
    await type('x');
    await type('');
    expect(reason.getAttribute('aria-invalid')).not.toBe('true');
    await leave();
    expect(reason.getAttribute('aria-invalid')).toBe('true');
    expect(sent()).toEqual([]);
  });

  it('does not send without a scope and a reason', async () => {
    await render();
    await askPause();

    await type('   ');
    await confirmPause();

    expect(dialog()!.textContent).toContain('Choose what to pause.');
    expect(dialog()!.textContent).toContain('Give a reason.');
    expect(sent()).toEqual([]);
  });

  it('chooses the repository of the filter', async () => {
    await render('/?repo=bob/tool');
    await askPause();
    await type('update');

    await confirmPause();

    expect(sent()).toEqual([['/v1/pause', { repo: 'bob/tool', kind: 'new_items', reason: 'update' }]]);
  });

  it('offers no scope that is paused already, and chooses the only one left', async () => {
    dispatcher.snapshot = paused(ofInstance, ofShop);
    await render();
    await askPause();
    await type('update');

    await confirmPause();

    expect(sent()).toEqual([['/v1/pause', { repo: 'bob/tool', kind: 'new_items', reason: 'update' }]]);
  });

  it('pauses everything, also what has a pause of new items, and says that it is replaced', async () => {
    dispatcher.snapshot = paused({ ...ofShop, kind: 'new_items' });
    await render();
    expect(text(banners()[0])).toContain('New items paused: repository acme/shop');
    await askPause();
    const radio = (value: string) =>
      dialog()!.querySelector<HTMLInputElement>(`input[type="radio"][value="${value}"]`)!;
    expect(radio('new_items').checked).toBe(true);
    expect(dialog()!.textContent).toContain('Items in work go on: reviews, fixes and merges.');
    expect(dialog()!.textContent).toContain('nothing is merged. Sessions that run go on.');
    await openScopes();
    expect(options().map(text)).toEqual(['The whole instance', 'bob/tool']);
    options()[0].click();
    await settle(1);

    radio('all').click();
    await settle(1);
    await choose('acme/shop');
    await type('update');
    dispatcher.pauses.push(
      Dispatcher.answer({ version: 1, changed: true, replaced: true, pauses: [] }),
    );
    await confirmPause();

    expect(sent()).toEqual([['/v1/pause', { repo: 'acme/shop', kind: 'all', reason: 'update' }]]);
    expect(text(answer())).toBe(
      'Paused acme/shop. Sessions that run go on. This replaces the pause of new items.',
    );
  });

  it('says that new items stay paused in the instance after the unpause of a repository', async () => {
    const ofNew: ReadPause = { ...ofInstance, kind: 'new_items' };
    dispatcher.snapshot = paused(ofShop, ofNew);
    dispatcher.pauses.push(Dispatcher.answer({ version: 1, changed: true, pauses: [ofNew] }));
    await render();
    button('Unpause', banners()[0])!.click();
    await settle(1);
    expect(dialog()!.textContent).toContain('New items stay paused in the instance.');

    button('Unpause', dialog()!)!.click();
    await settle(1);

    expect(text(answer())).toBe('Unpaused acme/shop. New items stay paused in the instance.');
  });

  it('offers an operator their own repositories', async () => {
    dispatcher.me = { user: 'alice', roles: ['operator'] };
    dispatcher.snapshot = paused(ofInstance, { ...ofShop, repo: 'acme/other' });
    await render();

    expect(button('Unpause', banners()[0])).toBeUndefined();
    expect(button('Unpause', banners()[1])).toBeDefined();
    await askPause();
    await openScopes();
    expect(options().map(text)).toEqual(['acme/shop']);
  });

  it('says so when the repositories cannot be read', async () => {
    dispatcher.me = { user: 'alice', roles: ['operator'] };
    await render();
    dispatcher.settingsReads.push(Dispatcher.answer({}, 500));
    await askPause();

    expect(dialog()!.textContent).toContain('The repositories could not be read.');
  });

  it('offers Unpause on the banner, asks and sends one request', async () => {
    dispatcher.snapshot = paused(ofShop);
    await render();
    button('Unpause', banners()[0])!.click();
    await settle(1);
    expect(dialog()!.textContent).toContain('Unpause acme/shop?');
    expect(sent()).toEqual([]);
    dispatcher.snapshot = state(17, { items: [item(42)] });
    const confirm = button('Unpause', dialog()!)!;

    confirm.click();
    confirm.click();
    await settle(1);

    expect(sent()).toEqual([['/v1/unpause', { repo: 'acme/shop' }]]);
    expect(banners()).toEqual([]);
    expect(text(answer())).toBe('Unpaused acme/shop.');
  });

  it('offers no other change while one is on its way', async () => {
    dispatcher.snapshot = paused(ofShop, ofInstance);
    dispatcher.pauses.push(new Promise<Response>(() => 0));
    await render();

    await unpause();

    expect(button('Unpause', banners()[1])!.disabled).toBe(true);
    expect(offer()!.getAttribute('aria-busy')).toBe('true');
    await settle(pauseWithin);
    expect(button('Unpause', banners()[1])!.disabled).toBe(false);
  });

  it('says that the instance stays paused after the unpause of a repository', async () => {
    dispatcher.snapshot = paused(ofShop, ofInstance);
    dispatcher.pauses.push(
      Dispatcher.answer({ version: 1, changed: true, pauses: [ofInstance] }),
    );
    await render();
    button('Unpause', banners()[0])!.click();
    await settle(1);
    expect(dialog()!.textContent).toContain('The instance stays paused, so no new work starts');

    button('Unpause', dialog()!)!.click();
    await settle(1);

    expect(text(answer())).toBe('Unpaused acme/shop. The instance stays paused.');
  });

  it('sends nothing when the question is cancelled', async () => {
    dispatcher.snapshot = paused(ofShop);
    await render();

    button('Unpause', banners()[0])!.click();
    await settle(1);
    button('Cancel', dialog()!)!.click();
    await settle(1);
    await askPause();
    button('Cancel', dialog()!)!.click();
    await settle(1);

    expect(dialog()).toBeNull();
    expect(sent()).toEqual([]);
  });

  it.each(['/', '/board', '/settings', '/items/acme/shop/42'])(
    'has Pause in the top bar left of the theme button on %s',
    async (path) => {
      await render(path);

      const pause = offer()!;
      expect(text(pause)).toBe('Pause');
      expect(pause.querySelector('i.pi-pause')).not.toBeNull();
      expect(pause.classList).toContain('hx-button-secondary');
      expect(pause.classList).toContain('hx-button-sm');
      expect(pause.classList).not.toContain('hx-button-text');
      expect(pause.classList).not.toContain('hx-button-outlined');
      const theme = element.querySelector('hx-topbar hx-dark-mode-action')!;
      expect(pause.compareDocumentPosition(theme) & Node.DOCUMENT_POSITION_FOLLOWING).toBeTruthy();
    },
  );

  it('has nothing above the header of a page while nothing is paused', async () => {
    await render();

    const pause = element.querySelector('app-pause')!;
    expect(pause.querySelectorAll('button, hx-message')).toHaveLength(0);
    expect(text(pause)).toBe('');
  });

  it('says the answer on the page and takes the focus there', async () => {
    await render();

    await pause();

    expect(text(answer())).toContain('Paused');
    expect(document.activeElement).toBe(answer());
  });

  it('says the answer of an unpause on the page and takes the focus there', async () => {
    dispatcher.snapshot = paused(ofShop);
    await render();

    await unpause();

    expect(text(answer())).toContain('Unpaused');
    expect(document.activeElement).toBe(answer());
  });

  it('shows a person without the role the banner and no control', async () => {
    dispatcher.me = { user: 'alice', roles: [] };
    dispatcher.snapshot = paused(ofInstance, ofShop);

    await render();

    expect(banners()).toHaveLength(2);
    expect(element.querySelectorAll('app-pause button')).toHaveLength(0);
    expect(offer()).toBeNull();
  });

  it.each<[number, object, string]>([
    ...Object.entries(pauseRefusals).map(([code, said]) => [403, { error: code }, said] as [number, object, string]),
    [409, { error: 'new_one' }, 'The dispatcher refused the pause (status 409, code new_one).'],
    [418, {}, 'The dispatcher refused the pause (status 418).'],
    [500, { error: 'internal' }, 'The dispatcher failed, so it is not known'],
  ])('shows the refusal %s %o as a sentence', async (status, body, said) => {
    dispatcher.pauses.push(Dispatcher.answer(body, status));
    await render();

    await pause();

    expect(text(answer())).toContain(said);
  });

  it('shows the refusal of an unpause with its code', async () => {
    dispatcher.snapshot = paused(ofShop);
    dispatcher.pauses.push(Dispatcher.answer({ error: 'new_one' }, 409));
    await render();

    await unpause();

    expect(text(answer())).toBe(
      'The dispatcher refused the unpause (status 409, code new_one).',
    );
  });

  it('takes the controls away when the role is gone', async () => {
    dispatcher.pauses.push(Dispatcher.answer({ error: 'no_right' }, 403));
    await render();
    await askPause();
    await choose('acme/shop');
    await type('update');
    dispatcher.me = { user: 'alice', roles: [] };

    await confirmPause();
    await settle(15_000);

    expect(offer()).toBeNull();
  });

  it('says so when the sign-in cannot be renewed', async () => {
    dispatcher.pauses.push(Dispatcher.answer({}, 401));
    session.renewal = 'unavailable';
    await render();

    await pause();

    expect(text(answer())).toBe(
      'Your sign-in could not be renewed. Nothing was changed; try again.',
    );
    expect(sent()).toHaveLength(1);
  });

  it.each([true, false])('says so when no answer comes (lost at once: %s)', async (atOnce) => {
    dispatcher.pauses.push(atOnce ? new TypeError('offline') : new Promise<Response>(() => 0));
    await render();

    await pause();
    await settle(pauseWithin);

    expect(text(answer())).toContain('No answer came');
    expect(sent()).toHaveLength(1);
    expect(offer()!.getAttribute('aria-busy')).toBeNull();
  });

  it.each([
    ['pause', 'Nothing was changed: acme/shop was paused already, and that pause stays.'],
    ['unpause', 'Nothing was changed: acme/shop was not paused.'],
  ])('says so when a %s changed nothing', async (verb, said) => {
    dispatcher.snapshot = verb === 'unpause' ? paused(ofShop) : paused();
    dispatcher.pauses.push(Dispatcher.answer({ version: 1, changed: false, pauses: [] }));
    await render();

    await (verb === 'pause' ? pause() : unpause());

    expect(text(answer())).toBe(said);
  });

  it('keeps the answer until the person goes to another page', async () => {
    await render();
    await pause();
    expect(text(answer())).toContain('Paused');

    await TestBed.inject(Router).navigateByUrl('/board');
    await settle(1);

    expect(text(answer())).toBe('');
  });
});
