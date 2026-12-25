import { TestBed } from '@angular/core/testing';
import { Router } from '@angular/router';
import { Dispatcher, FakeSession, item, origin, state } from '../../testing/dispatcher';
import { App } from '../app';
import { appConfig } from '../app.config';
import { BROWSER } from '../auth/browser';
import { Session } from '../auth/session';
import { FETCH } from '../data/api';
import { Follower } from '../data/follower';
import type { ReadSetting, ReadWorker } from '../data/read';
import { pages } from './pages';
import { itemLimit } from './search';
import { sequenceWithin } from './palette';

// jsdom has no matchMedia; the frame and the theme ask it for the width and the color scheme.
function stubMatchMedia(): void {
  window.matchMedia = (query: string) =>
    ({
      matches: false,
      media: query,
      addEventListener: () => undefined,
      removeEventListener: () => undefined,
    }) as unknown as MediaQueryList;
}

let dispatcher: Dispatcher;
let element: HTMLElement;

const mac: ReadWorker = {
  user: 'alice',
  name: 'mac',
  tags: [],
  slots: 1,
  used: 0,
  free: 1,
  accounts_at_limit: [],
};

async function settle(): Promise<void> {
  for (let i = 0; i < 4; i++) {
    TestBed.tick();
    await new Promise((resolve) => setTimeout(resolve));
  }
  TestBed.tick();
}

async function render(path = '/'): Promise<void> {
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
  // Focus and keys need the element in the page.
  document.body.append(element);
  await TestBed.inject(Router).navigateByUrl(path);
  await settle();
}

// The routes load their pages when they are opened, which the first time takes longer than a test.
beforeAll(async () => {
  await Promise.all([
    import('../room/board'),
    import('../room/workers-page'),
    import('../intake/intake-page'),
    import('../items/items-page'),
    import('../releases/releases-page'),
    import('../flows/flows-page'),
    import('../tasks/tasks-page'),
    import('../dashboard/dashboard-page'),
    import('../settings/settings-page'),
    import('../item/item'),
  ]);
});

/** Presses a key where the focus is; false when the app took the key. */
async function press(key: string, more: KeyboardEventInit = {}): Promise<boolean> {
  const target = document.activeElement ?? document.body;
  const untouched = target.dispatchEvent(
    new KeyboardEvent('keydown', { key, bubbles: true, cancelable: true, ...more }),
  );
  await settle();
  return untouched;
}

const open = () => press('k', { ctrlKey: true });
const dialog = () => document.querySelector<HTMLElement>('[role="dialog"]');
const input = () => dialog()!.querySelector<HTMLInputElement>('[role="combobox"]')!;
const options = () => [...dialog()!.querySelectorAll<HTMLElement>('[role="option"]')];
const labels = () => options().map((o) => o.textContent!.replace(/\s+/g, ' ').trim());
const announced = () => dialog()!.querySelector('[aria-live], [role="status"]')!.textContent!.trim();
const address = () => TestBed.inject(Router).url;

async function type(text: string): Promise<void> {
  input().value = text;
  input().dispatchEvent(new Event('input', { bubbles: true }));
  await settle();
}

/** jsdom lays nothing out, so the dialog does not give the field the focus by itself. */
async function choose(text: string): Promise<void> {
  input().focus();
  await type(text);
  await press('Enter');
}

describe('the palette and the shortcuts', () => {
  beforeEach(() => {
    stubMatchMedia();
    dispatcher = new Dispatcher();
    dispatcher.snapshot = state(1, {
      items: [
        { ...item(42), title: 'Cart keeps the voucher' },
        { ...item(420), title: 'Prices with tax' },
        { ...item(7), title: 'Search of orders' },
      ],
      workers: [mac],
    });
    dispatcher.settings = [
      { name: 'repository', repo: 'acme/warehouse', revision: 1, value: { on: true } },
    ] as ReadSetting[];
  });

  afterEach(async () => {
    TestBed.inject(Follower).stop();
    TestBed.resetTestingModule();
    element.remove();
    // The next test starts at its own address, not at the one the last one went to.
    history.replaceState(null, '', '/');
    document.querySelector('.cdk-overlay-container')?.replaceChildren();
    vi.restoreAllMocks();
    vi.useRealTimers();
  });

  describe('Ctrl K', () => {
    it.each(['/', '/board', '/items', '/workers', '/settings', '/items/acme/shop/42'])(
      'opens the palette on %s',
      async (path) => {
        await render(path);

        expect(await open()).toBe(false);

        expect(dialog()).not.toBeNull();
        expect(dialog()!.contains(document.activeElement)).toBe(true);
      },
    );

    it('is Cmd K on a Mac', async () => {
      vi.spyOn(navigator, 'platform', 'get').mockReturnValue('MacIntel');
      await render();

      await open();
      expect(dialog()).toBeNull();
      await press('k', { metaKey: true });
      expect(dialog()).not.toBeNull();
    });

    it('does not reach the filter of the navigation', async () => {
      await render();
      const reached = vi.fn();
      document.addEventListener('keydown', reached);

      await open();

      expect(reached).not.toHaveBeenCalled();
      document.removeEventListener('keydown', reached);
    });

    it('is offered in the top bar', async () => {
      await render();

      const button = element.querySelector<HTMLButtonElement>('hx-topbar button.search')!;
      // Its name is its visible text; the keys are hidden from the name.
      expect(button.hasAttribute('aria-label')).toBe(false);
      expect(button.querySelector('span')!.textContent).toBe('Search');
      expect(button.getAttribute('aria-keyshortcuts')).toBe('Control+K');
      button.click();
      await settle();

      expect(dialog()).not.toBeNull();
    });
  });

  describe('the search', () => {
    beforeEach(async () => {
      await render();
      await open();
    });

    it('lists the pages before anything is typed', () => {
      for (const page of pages) {
        expect(labels().some((l) => l.startsWith(page.label)), page.label).toBe(true);
      }
      expect(labels().join()).not.toContain('#42');
    });

    it('finds items by number, the exact one first', async () => {
      await type('42');

      expect(labels()[0]).toContain('#42 Cart keeps the voucher');
      expect(labels()[1]).toContain('#420 Prices with tax');
      await type('#420');
      expect(labels()).toHaveLength(1);
    });

    it('finds items by words of the title', async () => {
      await type('voucher cart');

      expect(labels()).toHaveLength(1);
      expect(labels()[0]).toContain('#42');
    });

    it.each([
      ['voucher', '/items/acme/shop/42'],
      ['dashboard', '/dashboard'],
      ['alice mac', '/settings/workers/alice/mac/schedule'],
      ['warehouse', '/settings/repositories/acme/warehouse/settings'],
    ])('goes with Enter from %s to %s', async (text, path) => {
      await choose(text);

      expect(address()).toBe(path);
      expect(dialog()?.getAttribute('aria-label')).not.toBe('Search');
      // It only navigates.
      expect(dispatcher.requests.filter((r) => r.init.method === 'POST')).toEqual([]);
    });

    it('is a dialog with a name, a combobox, and results that are announced', async () => {
      expect(dialog()!.getAttribute('aria-modal')).toBe('true');
      expect(dialog()!.getAttribute('aria-label')).toBe('Search');
      expect(input().getAttribute('aria-label')).toBe('Search');
      expect(dialog()!.querySelector('[role="listbox"]')).not.toBeNull();

      await type('42');
      expect(announced()).toBe('2 results');
      expect(input().getAttribute('aria-activedescendant')).toBe(options()[0].id);

      await type('nothing like it');
      expect(announced()).toBe('Nothing found');
    });

    it('closes with Escape', async () => {
      await press('Escape');

      expect(dialog()).toBeNull();
      expect(address()).toBe('/');
    });
  });

  it('gives the focus back when Escape closes it', async () => {
    await render();
    const button = element.querySelector<HTMLButtonElement>('[aria-label="Sign out"]')!;
    button.focus();

    await open();
    expect(dialog()!.contains(document.activeElement)).toBe(true);
    await press('Escape');

    expect(document.activeElement).toBe(button);
  });

  it('says how many items it does not list', async () => {
    dispatcher.snapshot = state(1, {
      items: Array.from({ length: itemLimit + 3 }, (_, i) => ({ ...item(i + 1), title: 'Same' })),
    });
    await render();
    await open();

    await type('same');

    expect(options()).toHaveLength(itemLimit + 1);
    expect(labels().at(-1)).toContain('3 more items');
  });

  it('says when the repositories cannot be read', async () => {
    dispatcher.settingsReads.push(Dispatcher.answer({}, 500));
    await render();
    await open();

    await type('warehouse');

    expect(labels()).toEqual(['The repositories cannot be read']);
  });

  it('keeps the newest repositories when an earlier read answers late', async () => {
    let late!: (answer: Response) => void;
    dispatcher.settingsReads.push(new Promise<Response>((resolve) => (late = resolve)));
    await render();
    await open();
    await press('Escape');
    await open();

    late(Dispatcher.answer({ version: 1, settings: [] }));
    await settle();
    await type('warehouse');

    expect(labels()[0]).toContain('acme/warehouse');
  });

  it('moves the focus to a control of the page, without pressing it', async () => {
    await render('/items');
    await open();

    await choose('repository focus');

    expect(dialog()).toBeNull();
    const focused = document.activeElement as HTMLElement;
    expect(element.querySelector('.layout-main')!.contains(focused)).toBe(true);
    // An Enter still held from choosing it presses nothing.
    expect(await press('Enter', { repeat: true })).toBe(false);
  });

  it('shows the shortcuts with ?, and Escape gives the focus back', async () => {
    await render();
    const button = element.querySelector<HTMLButtonElement>('[aria-label="Sign out"]')!;
    button.focus();

    await press('?', { shiftKey: true });

    expect(dialog()!.textContent).toContain('Keyboard shortcuts');
    for (const page of pages) {
      expect(dialog()!.textContent).toContain(`Go to ${page.label}`);
    }
    expect(dialog()!.textContent).toContain('next row');

    await press('Escape');
    expect(dialog()).toBeNull();
    expect(document.activeElement).toBe(button);
  });

  it('opens the shortcuts from the palette', async () => {
    await render();
    await open();

    await choose('keyboard');

    expect(dialog()!.textContent).toContain('Go to Board');
  });

  it.each(pages.map((p) => [p.key, p.url]))('goes with g %s to %s', async (key, url) => {
    await render(url === '/' ? '/board' : '/');

    await press('g');
    await press(key);

    expect(address()).toBe(url);
  });

  it('forgets a g after a while, and after another key', async () => {
    await render();

    vi.useFakeTimers({ toFake: ['setTimeout', 'clearTimeout'] });
    document.body.dispatchEvent(new KeyboardEvent('keydown', { key: 'g', bubbles: true }));
    vi.advanceTimersByTime(sequenceWithin);
    document.body.dispatchEvent(new KeyboardEvent('keydown', { key: 'b', bubbles: true }));
    vi.useRealTimers();
    await settle();
    expect(address()).toBe('/');

    await press('g');
    await press('x');
    await press('b');
    expect(address()).toBe('/');
  });

  it('moves through the rows of the control room with j and k', async () => {
    dispatcher.snapshot = state(1, { items: [1, 2, 3].map((n) => item(n, 'handover')) });
    await render();
    const rows = () => [
      ...element.querySelectorAll<HTMLElement>('app-control-room app-rows li > a:not(.poimen)'),
    ];
    expect(rows().length).toBe(3);

    await press('j');
    expect(document.activeElement).toBe(rows()[0]);
    await press('j');
    expect(document.activeElement).toBe(rows()[1]);
    await press('k');
    await press('k');
    expect(document.activeElement).toBe(rows()[0]);
    await press('j');
    await press('j');
    await press('j');
    expect(document.activeElement).toBe(rows()[2]);
  });

  it.each(['input', 'textarea', 'select', 'combobox'])(
    'fires no shortcut while a %s has the focus',
    async (kind) => {
      await render();
      const field = document.createElement(kind === 'combobox' ? 'div' : kind);
      if (kind === 'combobox') {
        field.setAttribute('role', kind);
        field.tabIndex = 0;
      }
      element.querySelector('.layout-main')!.append(field);
      field.focus();

      for (const [key, more] of [
        ['k', { ctrlKey: true }],
        ['?', { shiftKey: true }],
        ['g', {}],
        ['b', {}],
        ['j', {}],
      ] as const) {
        expect(await press(key, more), key).toBe(true);
      }

      expect(dialog()).toBeNull();
      expect(address()).toBe('/');
      expect(document.activeElement).toBe(field);
    },
  );

  it('fires no shortcut while a dialog is open', async () => {
    await render();
    await press('?', { shiftKey: true });

    await press('g');
    await press('b');
    await open();

    expect(address()).toBe('/');
    expect(document.querySelectorAll('[role="dialog"]')).toHaveLength(1);
  });
});
