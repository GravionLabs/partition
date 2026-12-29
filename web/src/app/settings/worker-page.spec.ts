import { TestBed } from '@angular/core/testing';
import { Router } from '@angular/router';
import { Dispatcher, FakeSession, origin, state } from '../../testing/dispatcher';
import { App } from '../app';
import { appConfig } from '../app.config';
import { BROWSER } from '../auth/browser';
import { Session } from '../auth/session';
import { FETCH } from '../data/api';
import { Follower } from '../data/follower';

// The route loads the board when it is opened, which no fake time waits for.
beforeAll(async () => {
  await import('../room/board');
});

let dispatcher: Dispatcher;
let element: HTMLElement;

const base = 'workers/alice/mac';

async function settle(ms = 0): Promise<void> {
  await vi.advanceTimersByTimeAsync(ms);
  TestBed.tick();
  await vi.advanceTimersByTimeAsync(0);
  TestBed.tick();
}

async function open(path: string): Promise<void> {
  await TestBed.inject(Router).navigateByUrl(path ? `/settings/${path}` : '/settings');
  await settle(1);
}

async function render(path: string): Promise<void> {
  TestBed.configureTestingModule({
    providers: [
      appConfig.providers,
      { provide: Session, useValue: new FakeSession() },
      { provide: FETCH, useValue: dispatcher.fetch },
      { provide: BROWSER, useValue: { href: () => origin, assign: () => undefined } },
    ],
  });
  element = TestBed.createComponent(App).nativeElement as HTMLElement;
  document.body.append(element);
  await open(path);
}

const main = () => element.querySelector<HTMLElement>('.hx-settings-main')!;
const text = (e: Element = main()) => e.textContent!.replace(/\s+/g, ' ').trim();
const tabs = () => [...main().querySelectorAll('[role="tab"]')].map((t) => text(t));
const selected = () => text(main().querySelector('[role="tab"][aria-selected="true"]')!);
const url = () => TestBed.inject(Router).url.replace('/settings/', '');
const dialog = () => [...document.querySelectorAll<HTMLElement>('[role="dialog"]')].at(-1) ?? null;
const press = async (label: string, of: ParentNode = main()) => {
  [...of.querySelectorAll('button')].find((b) => text(b) === label)!.click();
  await settle(1);
};
const tab = async (label: string) => {
  [...main().querySelectorAll<HTMLElement>('[role="tab"]')].find((t) => text(t) === label)!.click();
  await settle(1);
};
const input = (selector: string) => main().querySelector<HTMLInputElement>(selector)!;
const type = async (selector: string, value: string) => {
  input(selector).value = value;
  input(selector).dispatchEvent(new Event('input', { bubbles: true }));
  await settle();
};
const search = async (query: string) => {
  const field = element.querySelector<HTMLInputElement>('.hx-settings-search')!;
  field.value = query;
  field.dispatchEvent(new Event('input', { bubbles: true }));
  await settle();
};
const treeItem = (label: string) =>
  [...element.querySelectorAll<HTMLElement>('[role="treeitem"] .hx-tree-node-label')].find(
    (e) => text(e) === label,
  )!;

const limit = 'form[aria-label="Limit of alice / mac"] input[name="until"]';
const timeLimit = 'input[name="time_limit"]';
const model = 'input[id="model-claude-strong"]';

/** What is typed in each tab with a text field, and the tab it stands in. */
const typedIn = [
  ['slots', 'Slots', limit, '2026-12-23T06:00'],
  ['settings', 'Settings', timeLimit, '2h'],
  ['models', 'Models', model, 'opus'],
] as const;

beforeEach(() => {
  Element.prototype.scrollIntoView = () => undefined;
  vi.useFakeTimers({ now: Date.parse('2026-12-22T10:00:00Z') });
  window.matchMedia = (query: string) =>
    ({
      matches: false,
      media: query,
      addEventListener: () => undefined,
      removeEventListener: () => undefined,
    }) as unknown as MediaQueryList;
  dispatcher = new Dispatcher();
  dispatcher.me = { user: 'alice', roles: ['admin', 'operator'] };
  dispatcher.snapshot = state(10, {
    workers: [
      {
        user: 'alice',
        name: 'mac',
        tags: [],
        slots: 2,
        used: 1,
        free: 1,
        accounts_at_limit: [],
        follows_settings: true,
        settings_current: true,
        last_seen: '2026-12-22T09:59:50Z',
        harnesses: [{ harness: 'claude', efforts: ['low', 'high'] }],
      },
    ],
  });
  dispatcher.settings = [
    { name: 'worker', user: 'alice', worker: 'mac', revision: 1, value: { slots: 2 } },
  ];
});

afterEach(() => {
  TestBed.inject(Follower).stop();
  element.remove();
  document.querySelectorAll('.cdk-overlay-container').forEach((e) => e.remove());
  vi.useRealTimers();
});

describe('the tabs of the page of a worker', () => {
  it('has the health, the heartbeat and the slots in use above the tabs', async () => {
    await render(`${base}/slots`);

    expect(tabs()).toEqual(['Slots', 'Settings', 'Models', 'Schedule', 'Token and removal']);
    const above = main().querySelector('app-worker-page .health')!;
    expect(text(above)).toContain('Live');
    expect(text(above)).toContain('Last heartbeat');
    expect(text(above)).toContain('In use: 1 slot');
    expect(above.compareDocumentPosition(main().querySelector('[role="tablist"]')!)).toBe(
      Node.DOCUMENT_POSITION_FOLLOWING,
    );
    // Said once.
    expect(text().match(/In use:/g)).toHaveLength(1);
  });

  it.each([
    ['slots', 'Slots', 'app-worker-slots'],
    ['settings', 'Settings', 'app-worker-settings'],
    ['models', 'Models', 'app-worker-tiers'],
    ['schedule', 'Schedule', 'app-schedule-form'],
    ['token', 'Token and removal', '.worker-actions'],
  ])('opens %s by its address', async (last, title, part) => {
    await render(`${base}/${last}`);

    expect(selected()).toBe(title);
    expect(main().querySelector(part)).not.toBeNull();
  });

  it('names a picked tab in the address', async () => {
    await render(`${base}/schedule`);
    await tab('Models');

    expect(url()).toBe(`${base}/models`);
    expect(selected()).toBe('Models');
  });

  it('has no tab of the token without the admin role', async () => {
    dispatcher.me = { user: 'alice', roles: ['operator'] };
    await render(`${base}/token`);

    expect(tabs()).not.toContain('Token and removal');
    expect(selected()).toBe('Slots');
  });

  it.each([
    ['models', 'Models'],
    ['schedule', 'Schedule'],
    ['token', 'Token and removal'],
  ])('opens the tab a search for %s names', async (query, title) => {
    await render('cost-limit');
    await search(query);
    TestBed.inject(Router).setUpLocationChangeListener();
    treeItem('alice / mac').click();
    await settle(1);

    expect(selected()).toBe(title);
  });

  it.each([
    ['slots', 'models', 'Models'],
    ['models', 'limit', 'Slots'],
  ])('opens from %s the tab a search for %s names on the same worker', async (from, query, title) => {
    await render(`${base}/${from}`);
    await search(query);
    TestBed.inject(Router).setUpLocationChangeListener();
    treeItem('alice / mac').click();
    await settle(1);

    expect(selected()).toBe(title);
  });

  it('keeps its tab when the worker is chosen again without a search', async () => {
    await render(`${base}/models`);
    treeItem('alice / mac').click();
    await settle(1);

    expect(url()).toBe(`${base}/models`);
  });

  it('opens the named tab when the worker is chosen again with Enter', async () => {
    await render(`${base}/slots`);
    await search('models');
    treeItem('alice / mac')
      .closest('[role="treeitem"]')!
      .dispatchEvent(new KeyboardEvent('keydown', { key: 'Enter', bubbles: true }));
    await settle(1);

    expect(url()).toBe(`${base}/models`);
  });

  it('asks before the worker, chosen again, takes what is typed', async () => {
    await render(`${base}/slots`);
    await type(limit, '2026-12-23T06:00');
    await search('models');
    treeItem('alice / mac').click();
    await settle(1);

    expect(text(dialog()!)).toContain('What you typed is not saved.');
    await press('Keep editing', dialog()!);
    expect(url()).toBe(`${base}/slots`);
    expect(input(limit).value).toBe('2026-12-23T06:00');
  });
});

describe('typed values on the page of a worker', () => {
  it.each(typedIn)(
    'are asked about before another tab takes %s',
    async (last, title, selector, value) => {
      await render(`${base}/${last}`);
      await type(selector, value);
      await tab('Schedule');

      expect(text(dialog()!)).toContain('What you typed is not saved.');
      await press('Keep editing', dialog()!);
      expect(url()).toBe(`${base}/${last}`);
      expect(selected()).toBe(title);
      expect(input(selector).value).toBe(value);

      await tab('Schedule');
      await press('Discard', dialog()!);
      expect(url()).toBe(`${base}/schedule`);
      expect(selected()).toBe('Schedule');
    },
  );

  it('of a schedule are asked about too', async () => {
    await render(`${base}/schedule`);
    await press('Add entry');
    await tab('Slots');

    expect(dialog()).not.toBeNull();
    await press('Discard', dialog()!);
    await tab('Schedule');
    expect(main().querySelector('tr.entry')).toBeNull();
  });

  it.each(typedIn)(
    'are asked about before another page takes %s',
    async (last, _, selector, value) => {
      await render(`${base}/${last}`);
      await type(selector, value);
      await open('labels');

      expect(text(dialog()!)).toContain('What you typed is not saved.');
      await press('Keep editing', dialog()!);
      expect(url()).toBe(`${base}/${last}`);
      expect(input(selector).value).toBe(value);

      await open('labels');
      await press('Discard', dialog()!);
      expect(url()).toBe('labels');
      expect(main().querySelector('app-worker-page')).toBeNull();
    },
  );

  it('of the defaults for all workers are asked about too', async () => {
    await render('all-workers');
    await type(timeLimit, '2h');
    await open('labels');

    expect(dialog()).not.toBeNull();
    await press('Keep editing', dialog()!);
    expect(url()).toBe('all-workers');
    expect(input(timeLimit).value).toBe('2h');
  });

  it('are not asked about when they are as they were', async () => {
    await render(`${base}/settings`);
    await type(timeLimit, '2h');
    await type(timeLimit, '');
    await tab('Schedule');

    expect(dialog()).toBeNull();
    expect(selected()).toBe('Schedule');
  });
});

describe('a schedule that someone else changes while a person types', () => {
  const schedule = (revision: number, value: unknown) => ({
    name: 'schedule' as const,
    user: 'alice',
    worker: 'mac',
    revision,
    value,
  });
  const entry = { days: ['Mon', 'Tue'], from: '08:00', to: '18:00' };
  const stale = () => text(main().querySelector('app-schedule-form p[role="status"]')!);

  it.each([
    [
      'the new value',
      { time_zone: 'UTC', schedule: [{ ...entry, slots: 0 }] },
      'It is now: Mon, Tue 08:00–18:00: 0 slots; Time zone UTC',
    ],
    ['that it is removed', null, 'It is now: No schedule: the maximum of the worker counts'],
  ])('says %s and keeps what is typed', async (_, value, said) => {
    dispatcher.settings = [schedule(1, { time_zone: 'UTC', schedule: [{ ...entry, slots: 1 }] })];
    await render(`${base}/schedule`);
    await press('Add entry');
    dispatcher.settings = [schedule(2, value)];
    dispatcher.snapshot = state(11, { workers: dispatcher.snapshot.workers });
    await settle(15_000);

    expect(stale()).toBe(`The setting changed while you were typing. ${said}`);
    expect(main().querySelectorAll('tr.entry')).toHaveLength(2);
    expect(input('input[name="slots"], [name="slots"] input').value).toBe('1');
  });
});

describe('the page of a worker without the right to change it', () => {
  beforeEach(() => (dispatcher.me = { user: 'bob', roles: ['operator'] }));

  it.each(['slots', 'settings', 'models', 'schedule'])(
    'shows %s as text, with the reason',
    async (last) => {
      await render(`${base}/${last}`);

      expect(main().querySelector('[role="tabpanel"]')!.querySelector('input, button')).toBeNull();
      expect(text()).toContain('the admin role is missing');
    },
  );
});

describe('the last change of the settings of a worker', () => {
  it('is one line under the settings, the models and the schedule', async () => {
    dispatcher.settings = [
      {
        name: 'worker',
        user: 'alice',
        worker: 'mac',
        revision: 1,
        value: { slots: 2 },
        by: 'alice',
        at: '2026-12-22T09:00:00Z',
      },
    ];
    await render(`${base}/settings`);

    for (const [title, said] of [
      ['Settings', 'Changed by alice, 1 h ago'],
      ['Models', 'Changed by alice, 1 h ago'],
      ['Schedule', 'Never changed'],
    ]) {
      await tab(title);
      const lines = main().querySelectorAll('app-last-change');
      expect(lines).toHaveLength(1);
      expect(text(lines[0])).toContain(said);
    }
  });
});
