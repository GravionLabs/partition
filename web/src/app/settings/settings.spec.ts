import { Location } from '@angular/common';
import { exact } from '../room/time';
import { TestBed } from '@angular/core/testing';
import { Router } from '@angular/router';
import { Dispatcher, FakeSession, origin, reachable, state } from '../../testing/dispatcher';
import { App } from '../app';
import { appConfig } from '../app.config';
import { BROWSER } from '../auth/browser';
import { Docs } from '../data/docs';
import { Session } from '../auth/session';
import { FETCH } from '../data/api';
import { Me } from '../data/me';
import { Follower } from '../data/follower';
import type { ReadSetting, ReadWorker } from '../data/read';
import type { ReadPrompt } from '../data/read-prompts';
import {
  newRepository,
  repositoryChanges,
  repositoryDraft,
  repositoryField,
  withChanges,
  type Repository,
  describeRepository,
  ownLabels,
} from './repository';
import { switches } from './repository-switches';
import { groups } from './repository-groups';
import { chosen, pick, pick as chooseOption } from '../../testing/select';
import { acceptNotes, describeLabels, inForce } from './labels';
import { saveWithin } from './setting-save';
import { browserZone } from '../room/format';
import { nowAndNext } from './slots';
import { narrowBelow } from './settings-page';
import { costValue, refusedField, scheduleValue, type ScheduleEntry } from './values';

let dispatcher: Dispatcher;
let element: HTMLElement;
/** Whether the window is narrow. */
let narrow = false;

// The route loads the board when it is opened, which no fake time waits for.
beforeAll(async () => {
  await import('../room/board');
  // So is the grid of the repositories, when its page shows it.
  await import('./repository-table');
});

async function settle(ms = 0): Promise<void> {
  await vi.advanceTimersByTimeAsync(ms);
  TestBed.tick();
  await vi.advanceTimersByTimeAsync(0);
  TestBed.tick();
}

const mac = 'workers/alice/mac/schedule';
const server = 'workers/bob/server/schedule';

/** Goes to a page of the settings by its address. */
async function open(path: string): Promise<void> {
  // The code of the page is loaded before the navigation ends.
  await TestBed.inject(Router).navigateByUrl(path ? `/settings/${path}` : '/settings');
  await settle(1);
  // The grid draws its rows by timers of its own.
  if (path === 'repositories') {
    await settle(50);
  }
}

async function render(path = ''): Promise<void> {
  TestBed.configureTestingModule({
    providers: [
      appConfig.providers,
      { provide: Session, useValue: new FakeSession() },
      { provide: FETCH, useValue: dispatcher.fetch },
      {
        provide: BROWSER,
        useValue: { href: () => origin + '/settings', assign: () => undefined },
      },
    ],
  });
  const fixture = TestBed.createComponent(App);
  element = fixture.nativeElement as HTMLElement;
  // Focus needs the element in the page.
  document.body.append(element);
  await open(path);
}

/** The page the view shows, without its navigation. */
const main = () => page().querySelector<HTMLElement>('.hx-settings-main')!;
/** The controls of the page, without the search and the tree of the view. */
const controls = () => main().querySelector('form, input, button');
const crumb = () => text(main().querySelector('h1')!);
const tree = () =>
  [...page().querySelectorAll('[role="treeitem"] .hx-tree-node-label')].map((e) => text(e));
const search = async (query: string) =>
  type(page().querySelector<HTMLInputElement>('.hx-settings-search')!, query);

const worker = (user: string, name: string) => ({
  user,
  name,
  tags: [],
  slots: 2,
  used: 0,
  free: 2,
  accounts_at_limit: [],
});

const cost = (usd: number, revision: number, by = 'bob'): ReadSetting => ({
  name: 'daily_cost_limit',
  revision,
  value: { usd, time_zone: 'UTC' },
  by,
  at: '2026-12-21T10:00:00Z',
});

const page = () => element.querySelector('app-settings-page')!;
const text = (e: Element = page()) => e.textContent!.replace(/\s+/g, ' ').trim();
// A form of a dialog is in the overlay, outside the page.
const form = (label: string) =>
  document.querySelector<HTMLFormElement>(`form[aria-label="${label}"]`)!;
const costForm = () => form('Cost limit of the day');
// A number input and a time picker have the name on their element, around the field.
const field = (name: string, of: Element = costForm()) =>
  of.querySelector<HTMLInputElement>(
    `input[name="${name}"], [name="${name}"] input, input[id="${name}"]`,
  )!;
/** The entries of a list field. */
const entries = (input: HTMLInputElement) =>
  [...input.closest('hx-chips-input')!.querySelectorAll('hx-chip')].map((e) => text(e));
const type = async (input: HTMLInputElement, value: string) => {
  input.value = value;
  input.dispatchEvent(new Event('input', { bubbles: true }));
  // A number input shows the number it holds once the field is left.
  if (input.closest('hx-input-number')) {
    input.dispatchEvent(new FocusEvent('blur'));
  }
  // A list field takes the last text as an entry when it is left.
  if (input.closest('hx-chips-input')) {
    input.dispatchEvent(new FocusEvent('blur'));
  }
  // A time picker takes what is typed at Enter or when the field is left.
  if (input.closest('hx-time-picker')) {
    input.dispatchEvent(new KeyboardEvent('keydown', { key: 'Enter' }));
  }
  await settle();
};
const button = (label: string, of: ParentNode = page()) =>
  [...of.querySelectorAll('button')].find((b) => text(b) === label)!;
/** How a button looks: its variant and severity; nothing for a filled primary one. */
const look = (label: string, of?: ParentNode) =>
  [...button(label, of).classList]
    .map((name) => /^hx-button-(text|outlined|link|secondary|danger)$/.exec(name)?.[1])
    .filter(Boolean)
    .sort();
const press = async (label: string, of?: ParentNode) => {
  button(label, of).click();
  await settle(1);
};
/** The dialog on top. */
const dialog = () => [...document.querySelectorAll<HTMLElement>('[role="dialog"]')].at(-1) ?? null;
const values = (which: 'old' | 'new') =>
  [...dialog()!.querySelectorAll(`dd.${which}`)].map((e) => text(e));
/** Picks a time zone in the select with this id. */
const zone = (id: string, name: string) => pick(id, name, () => settle());
const posts = () =>
  dispatcher.requests
    .filter((r) => r.init.method === 'POST')
    .map((r) => JSON.parse(String(r.init.body)));
const answered = (body: unknown, status: number) => Dispatcher.answer(body, status);

/** The text an element is described by, as a screen reader gets it. */
const described = (input: HTMLElement) =>
  (input.getAttribute('aria-describedby') ?? '')
    .split(' ')
    .map((id) => document.getElementById(id)?.textContent ?? '')
    .join(' ');

function fakeBrowser(): void {
  // The listbox of Helix scrolls to the option that is picked, which jsdom cannot.
  Element.prototype.scrollIntoView = () => undefined;
  vi.useFakeTimers({ now: Date.parse('2026-12-22T10:00:00Z') });
  narrow = false;
  window.matchMedia = (query: string) =>
    ({
      matches: narrow && query === narrowBelow,
      media: query,
      addEventListener: () => undefined,
      removeEventListener: () => undefined,
    }) as unknown as MediaQueryList;
}

function tearDown(): void {
  TestBed.inject(Follower).stop();
  element.remove();
  document.querySelectorAll('.cdk-overlay-container').forEach((e) => e.remove());
  vi.useRealTimers();
}

describe('SettingsPage', () => {
  beforeEach(() => {
    fakeBrowser();
    dispatcher = new Dispatcher();
    dispatcher.me = { user: 'alice', roles: ['admin'] };
    dispatcher.snapshot = state(10, {
      workers: [worker('alice', 'mac'), worker('bob', 'server')],
      cost_limit: {
        day: '2026-12-22',
        time_zone: 'UTC',
        limit_usd: 10,
        spent_usd: 0,
        state: 'below',
        sessions_without_cost: 0,
        without_cost: [],
      },
    });
    dispatcher.settings = [
      cost(10, 3),
      {
        name: 'schedule',
        user: 'alice',
        worker: 'mac',
        revision: 2,
        value: {
          time_zone: 'Europe/Berlin',
          schedule: [{ days: ['mon', 'tue'], from: '22:00', to: '06:00', slots: 1 }],
        },
        by: 'alice',
        at: '2026-12-22T09:00:00Z',
      },
    ];
  });

  afterEach(tearDown);

  it('shows the cost limit and the schedules, with who changed them and when', async () => {
    await render();

    expect(text(main())).toContain('$10.00 a day');
    expect(text(main())).toContain('Changed by bob, 1 d ago');
    await open(mac);
    expect(text(main())).toContain('mon, tue 22:00–06:00: 1 slot');
    expect(text(main())).toContain('Changed by alice, 1 h ago');
    await open(server);
    expect(text(main())).toContain('No schedule');
    expect(text(main())).toContain('Never changed.');
  });

  const breadcrumb = () =>
    [...element.querySelectorAll('hx-topbar .hx-breadcrumb-link')].slice(1).map((e) => text(e));

  it('names the page at the end of the breadcrumb, and a worker by user and name', async () => {
    await render(mac);
    expect(breadcrumb()).toEqual(['Settings', 'alice / mac']);

    for (const [path, name] of [
      ['all-workers', 'All workers'],
      ['workers', 'Add a worker'],
      ['prompts', 'Prompts'],
      ['repositories', 'Repositories'],
    ]) {
      await open(path);
      expect(breadcrumb(), path).toEqual(['Settings', name]);
    }
  });

  it('names no page the person does not have in the breadcrumb', async () => {
    dispatcher.me = { user: 'alice', roles: ['operator'] };

    await render('workers');

    expect(breadcrumb()).toEqual(['Settings']);
  });

  it('takes who the person is from the one store, and stays when it is forgotten', async () => {
    await render();

    const me = TestBed.inject(Me);
    expect(me.me()).toEqual(dispatcher.me);
    expect(main().querySelector('app-cost-limit-form')).not.toBeNull();

    me.forget();
    TestBed.tick();
    // Also what only an admin is shown.
    expect(main().querySelector('app-cost-limit-form')).not.toBeNull();
    expect(tree()).toContain('alice / mac');
  });

  it('has a page for the cost limit, one for the repositories and one per worker', async () => {
    await render();

    expect(crumb()).toBe('General › Cost limit');
    expect(tree()).toEqual([
      'General',
      'Cost limit',
      'Repositories',
      'Labels',
      'Prompts',
      'Flows',
      'Tasks and backup',
      'Workers',
      'All workers',
      'Add a worker',
      'alice / mac',
      'bob / server',
    ]);
  });

  it('finds a page by the name of the worker', async () => {
    await render();
    await search('server');

    expect(tree()).toEqual(['Workers', 'bob / server']);
    await search('nobody');
    expect(tree()).toEqual([]);
    expect(text()).toContain('No settings match.');
  });

  it('names the page in the address, for a link, the back button and a reload', async () => {
    await render(server);
    const router = TestBed.inject(Router);
    expect(crumb()).toBe('Workers › bob / server');

    const node = [...page().querySelectorAll<HTMLElement>('[role="treeitem"]')].find(
      (e) => text(e) === 'alice / mac',
    )!;
    router.setUpLocationChangeListener();
    node.querySelector<HTMLElement>('.hx-tree-node-label')!.click();
    await settle(1);
    expect(router.url).toBe(`/settings/${mac}`);
    expect(crumb()).toBe('Workers › alice / mac');

    TestBed.inject(Location).back();
    await settle(1);
    expect(router.url).toBe(`/settings/${server}`);
    expect(crumb()).toBe('Workers › bob / server');
  });

  it('shows the first page for an address that names none', async () => {
    await render('workers/carol/gone/schedule');

    expect(crumb()).toBe('General › Cost limit');
    await open('nothing');
    expect(crumb()).toBe('General › Cost limit');
  });

  it('shows one sentence and Add entry for a worker without a schedule', async () => {
    await render(server);

    expect(text(main())).toContain('No schedule: the maximum of the worker counts');
    const schedule = () => form('Schedule of bob / server');
    expect(schedule().querySelector('input, table')).toBeNull();
    expect(
      [...main().querySelectorAll('button')]
        .filter((b) => !b.closest('app-worker-settings'))
        .map((b) => text(b)),
    ).toEqual(['Add entry', 'New token', 'Remove worker']);

    await press('Add entry');
    expect(main().querySelectorAll('tr.entry')).toHaveLength(1);
    expect(button('Change schedule', main())).not.toBeUndefined();

    await press('Remove', main());
    expect(schedule().querySelector('input, table')).toBeNull();
  });

  it('shows the entries of a schedule as rows of one table', async () => {
    await render(mac);
    await press('Add entry');

    expect(main().querySelectorAll('table')).toHaveLength(1);
    expect([...main().querySelectorAll('th')].map((h) => text(h))).toEqual([
      'Days',
      'From',
      'To (00:00 ends the day)',
      'Slots',
      'Remove',
    ]);
    expect(main().querySelectorAll('tr.entry')).toHaveLength(2);
  });

  it('does not take what was typed for one worker to another', async () => {
    await render(mac);
    await zone('schedule-zone-alice / mac', 'Europe/Paris');
    await open(server);
    await press('Add entry');

    expect(chosen('schedule-zone-bob / server')).not.toContain('Europe/Paris');
  });

  it('keeps what was typed when another worker appears', async () => {
    await render(mac);
    await zone('schedule-zone-alice / mac', 'Europe/Paris');
    dispatcher.snapshot = state(11, {
      workers: [worker('alice', 'mac'), worker('bob', 'server'), worker('carol', 'pi')],
    });
    await settle(15_000);

    expect(tree()).toContain('carol / pi');
    expect(chosen('schedule-zone-alice / mac')).toBe('Europe/Paris');
  });

  it('keeps what became of a change for a page that was left before the answer came', async () => {
    await render();
    let answer!: (response: Response) => void;
    dispatcher.changes.push(new Promise<Response>((resolve) => (answer = resolve)));
    await press('Remove limit');
    expect(look('Remove limit', dialog()!)).toEqual(['danger']);
    await press('Remove limit', dialog()!);
    await open(mac);
    await open('');

    // Still on its way, so it is not sent a second time.
    await type(field('usd'), '20');
    await press('Change limit');
    expect(dialog()).toBeNull();
    await open(mac);
    answer(answered({ error: 'no_right' }, 403));
    await settle(1);
    await open('');

    expect(text(main())).toContain('You may not change this setting.');
    expect(posts()).toHaveLength(1);

    // It is said once.
    await open(mac);
    await open('');
    expect(text(main())).not.toContain('You may not change this setting.');
  });

  it.each([
    ['saved', () => answered({ setting: cost(20, 4, 'alice') }, 200), 'Saved.'],
    [
      'changed by someone else',
      () => answered({ error: 'changed_since', setting: cost(15, 4, 'carol') }, 409),
      'carol changed this setting meanwhile. Nothing was changed.',
    ],
    [
      'refused at a field',
      () => answered({ error: 'invalid_value', message: 'usd: is too much' }, 400),
      'The change was refused: usd: is too much',
    ],
  ])('says on return that a change left behind was %s', async (_, response, said) => {
    await render();
    let answer!: (response: Response) => void;
    dispatcher.changes.push(new Promise<Response>((resolve) => (answer = resolve)));
    await type(field('usd'), '20');
    await press('Change limit');
    await press('Change', dialog()!);
    await open(mac);
    answer(response());
    await settle(1);
    await open('');

    expect(text(main())).toContain(said);
    expect(dialog()).toBeNull();
  });

  it('is one column when the window is narrow: the list, then the page, and a way back', async () => {
    narrow = true;
    await render();
    const rows = () => [...page().querySelectorAll<HTMLButtonElement>('.hx-settings-list button')];

    expect(rows().map((b) => text(b))).toContain('bob / server');
    expect(main()).toBeNull();

    rows()
      .find((b) => text(b) === 'bob / server')!
      .click();
    await settle(1);
    expect(TestBed.inject(Router).url).toBe(`/settings/${server}`);
    expect(crumb()).toBe('Workers › bob / server');

    await press('All settings');
    expect(TestBed.inject(Router).url).toBe('/settings');
    expect(main()).toBeNull();
  });

  it('lets an operator change their own schedules only, and says why', async () => {
    dispatcher.me = { user: 'alice', roles: ['operator'] };
    dispatcher.settings = dispatcher.settings.slice(1);
    await render();

    expect(costForm()).toBeNull();
    expect(controls()).toBeNull();
    expect(text(main())).toContain('$10.00 a day');
    expect(text(main())).toContain('only an admin changes the cost limit');
    await open(mac);
    expect(form('Schedule of alice / mac')).not.toBeNull();
  });

  it('is read-only without a role, and says why', async () => {
    dispatcher.me = { user: 'alice', roles: [] };
    dispatcher.snapshot = state(10, { workers: [worker('alice', 'mac')] });
    dispatcher.settings = dispatcher.settings.slice(1);
    await render();

    expect(controls()).toBeNull();
    expect(text(main())).toContain('No limit');
    await open(mac);
    expect(controls()).toBeNull();
    expect(text(main())).toContain('neither the operator nor the admin role');
    expect(text(main())).toContain('mon, tue 22:00–06:00: 1 slot');
  });

  it('shows old and new value before a change is sent', async () => {
    await render();
    await type(field('usd'), '12.50');
    await press('Change limit');

    expect(values('old')).toEqual(['$10.00 a day', 'Time zone UTC']);
    expect(values('new')).toEqual(['$12.50 a day', 'Time zone UTC']);
    expect(posts()).toEqual([]);

    await press('Cancel', dialog()!);
    expect(posts()).toEqual([]);
    expect(field('usd').value).toBe('12.50');

    await press('Change limit');
    await press('Change', dialog()!);
    expect(posts()).toEqual([
      {
        name: 'daily_cost_limit',
        revision: 3,
        value: { usd: 12.5, time_zone: 'UTC' },
      },
    ]);
    expect(dialog()).toBeNull();
    expect(text()).toContain('Saved.');
    expect(text()).toContain('Changed by alice, now');
  });

  it('does not guess at an amount that can be read two ways', async () => {
    await render();
    for (const amount of ['12,5', '1e3', '', '-1']) {
      await type(field('usd'), amount);
      await press('Change limit');
      expect(dialog()).toBeNull();
      expect(field('usd').getAttribute('aria-invalid')).toBe('true');
    }
  });

  it('shows no other amount than the typed one where it refuses it', async () => {
    await render();
    for (const amount of ['1,000.50', '12,5', '12,5', '1e3']) {
      // A browser renders between the typing and leaving the field.
      const usd = field('usd');
      usd.value = amount;
      usd.dispatchEvent(new Event('input', { bubbles: true }));
      await settle();
      usd.dispatchEvent(new FocusEvent('blur'));
      await settle();
      expect(usd.value, amount).toBe('');
      await press('Change limit');
      expect(dialog()).toBeNull();
      expect(field('usd').getAttribute('aria-invalid')).toBe('true');
    }
    await type(field('usd'), '12.50');
    expect(field('usd').value).toBe('12.50');
  });

  it('says what is wrong after the first submit, then on leaving a field', async () => {
    await render();
    const leave = async () => {
      field('usd').dispatchEvent(new FocusEvent('focusout', { bubbles: true }));
      await settle();
    };
    const invalid = () => field('usd').getAttribute('aria-invalid') === 'true';
    expect(costForm().hasAttribute('hxform')).toBe(true);

    await type(field('usd'), '');
    await leave();
    expect(invalid()).toBe(false);

    await press('Change limit');
    expect(invalid()).toBe(true);
    await type(field('usd'), '5');
    await type(field('usd'), '');
    expect(invalid()).toBe(false);
    await leave();
    expect(invalid()).toBe(true);
  });

  it('puts a refusal at its field and keeps the input', async () => {
    await render();
    const message = 'daily_cost_limit.time_zone: unknown time zone Mars/Base';
    dispatcher.changes.push(answered({ error: 'invalid_value', message }, 400));
    await zone('cost-zone', 'Europe/Paris');
    await press('Change limit');
    await press('Change', dialog()!);

    const select = document.getElementById('cost-zone')!;
    expect(chosen('cost-zone')).toBe('Europe/Paris');
    expect(select.getAttribute('aria-invalid')).toBe('true');
    expect(described(select)).toContain(message);
    expect(document.activeElement).toBe(select);
    expect(field('usd').getAttribute('aria-invalid')).not.toBe('true');

    await zone('cost-zone', 'UTC');
    expect(select.getAttribute('aria-invalid')).not.toBe('true');
  });

  it('puts a refusal of a schedule at the entry and field it names', async () => {
    await render(mac);
    const schedule = () => form('Schedule of alice / mac');
    const message = 'schedule[0].to: "23:00" is refused';
    dispatcher.changes.push(answered({ error: 'invalid_value', message }, 400));
    await type(field('to', schedule()), '23:00');
    await press('Change schedule', schedule());
    await press('Change', dialog()!);

    expect(field('to', schedule()).value).toBe('23:00');
    expect(described(field('to', schedule()))).toContain(message);
  });

  it('writes, adds and removes a schedule', async () => {
    await render(server);
    const schedule = () => form('Schedule of bob / server');
    await press('Add entry', schedule());
    await zone('schedule-zone-bob / server', 'UTC');
    schedule().querySelector<HTMLInputElement>('[data-day="sun"]')!.click();
    schedule().querySelector<HTMLInputElement>('[data-day="sat"]')!.click();
    await type(field('from', schedule()), '00:00');
    await type(field('to', schedule()), '24:00');
    await type(field('slots', schedule()), '0');
    await press('Change schedule', schedule());
    expect(values('new')).toEqual(['sat, sun 00:00–24:00: 0 slots', 'Time zone UTC']);
    await press('Change', dialog()!);
    expect(posts()[0]).toEqual({
      name: 'schedule',
      user: 'bob',
      worker: 'server',
      revision: 0,
      value: {
        time_zone: 'UTC',
        schedule: [{ days: ['sat', 'sun'], from: '00:00', to: '24:00', slots: 0 }],
      },
    });

    expect(look('Remove schedule', schedule())).toEqual(['danger', 'outlined']);
    await press('Remove schedule', schedule());
    expect(values('new')).toEqual(['No schedule: the maximum of the worker counts']);
    expect(look('Remove schedule', dialog()!)).toEqual(['danger']);
    await press('Remove schedule', dialog()!);
    expect(posts()[1]).toMatchObject({ revision: 1, value: null });
  });

  it('shows the new value and asks again when someone changed the setting meanwhile', async () => {
    await render();
    await type(field('usd'), '20');
    await press('Change limit');
    dispatcher.changes.push(
      answered({ error: 'changed_since', version: 1, setting: cost(15, 4, 'carol') }, 409),
    );
    dispatcher.settings = [cost(15, 4, 'carol')];
    await press('Change', dialog()!);

    expect(text(dialog()!)).toContain('carol changed this setting meanwhile');
    expect(values('old')).toEqual(['$15.00 a day', 'Time zone UTC']);
    expect(values('new')).toEqual(['$20.00 a day', 'Time zone UTC']);
    expect(posts()).toHaveLength(1);

    await press('Change', dialog()!);
    expect(posts()[1]).toMatchObject({ revision: 4, value: { usd: 20 } });
  });

  it('says so when the setting changes while the person types', async () => {
    await render();
    await type(field('usd'), '20');
    dispatcher.settings = [cost(15, 4, 'carol')];
    await settle(15_000);

    expect(text()).toContain('$15.00 a day');
    expect(text()).toContain('changed while you were typing');
    expect(field('usd').value).toBe('20.00');
  });

  it('says that the outcome is unknown when no answer comes, and sends nothing again', async () => {
    await render();
    dispatcher.changes.push(new Error('connection reset'));
    await press('Remove limit');
    await press('Remove limit', dialog()!);
    await settle(saveWithin);

    expect(text()).toContain('it is not known whether the change was made');
    expect(posts()).toHaveLength(1);
  });

  it('gives every control a name and works with buttons of the keyboard', async () => {
    await render();
    let seen = 0;
    for (const path of ['', mac]) {
      await open(path);
      for (const control of main().querySelectorAll<HTMLInputElement>('input, button')) {
        const name =
          control.getAttribute('aria-label') ||
          [...(control.labels ?? [])].map((l) => text(l)).join(' ') ||
          (control.tagName === 'BUTTON' ? text(control) : '');
        expect(name, control.outerHTML).not.toBe('');
        // Native controls, none taken out of the order of the Tab key.
        expect(control.getAttribute('tabindex')).not.toBe('-1');
        seen++;
      }
    }
    expect(seen).toBeGreaterThan(15);
  });
});

describe('the repositories on the page', () => {
  const shop = (value: Partial<Repository> = {}, revision = 5, by = 'bob'): ReadSetting => ({
    name: 'repository',
    repo: 'acme/shop',
    revision,
    value: { ...newRepository('main', 'alice'), ...value },
    by,
    at: '2026-12-21T10:00:00Z',
  });
  const sheet = () => document.querySelector<HTMLElement>('app-repository-settings')!;
  const groupForm = (title: string) => form(`${title} of acme/shop`);
  const tabs = () => [...sheet().querySelectorAll<HTMLElement>('[role="tab"]')];
  const tab = () => text(sheet().querySelector('[role="tab"][aria-selected="true"]')!);
  const go = async (title: string) => {
    tabs()
      .find((t) => text(t) === title)!
      .click();
    await settle(1);
  };
  const save = () => press('Save', sheet());
  const change = async () => {
    await save();
    await press('Change', dialog()!);
  };
  const addForm = () => form('Add repositories');
  const box = (name: string) => field(name, sheet());
  const flip = () => sheet().querySelector<HTMLInputElement>('input[role="switch"]')!;
  const notes = () => [...dialog()!.querySelectorAll('p.follows')].map((p) => text(p));
  const dialogs = () => document.querySelectorAll('[role="dialog"]').length;
  const names = () => [...page().querySelectorAll('[data-repo]')].map((e) => text(e));
  const row = (repo: string) =>
    page().querySelector(`[data-repo="${repo}"]`)!.closest<HTMLElement>('.ag-row')!;
  const address = () => TestBed.inject(Router).url;
  const shopAddress = '/settings/repositories/acme/shop/settings';
  const openShop = (group = 'settings') => render(`repositories/acme/shop/${group}`);
  const switchOn = async () => {
    flip().click();
    await settle();
    await save();
  };
  const openAdd = () => press('Add repositories');
  const options = () => [...document.querySelectorAll<HTMLElement>('[role="option"]')];
  const option = (name: string) => options().find((o) => text(o).startsWith(name))!;
  const pick = async (...names: string[]) => {
    for (const name of names) {
      option(name).click();
      await settle(1);
    }
  };
  const results = () =>
    [...document.querySelectorAll('ul[aria-label="Result"] li')].map((li) => text(li));
  const baseOf = (repo: string) => field(`base ${repo}`, addForm());
  const chooseName = async (repo: string, base: string) => {
    await type(field('repo', addForm()), repo);
    await press('Choose this name', addForm());
    await type(baseOf(repo), base);
  };
  /** Sends the chosen ones and confirms. */
  const send = async () => {
    await press('Add the chosen', addForm());
    await press('Add', dialog()!);
  };
  const closeButton = async () => {
    dialog()!.querySelector<HTMLButtonElement>('[aria-label="Close"]')!.click();
    await settle(1);
  };
  const two = () =>
    dispatcher.settings.push({
      ...shop({ on: true, user: 'bob', accept_label: 'go', skip_labels: [] }, 2),
      repo: 'acme/api',
    });

  beforeEach(() => {
    fakeBrowser();
    dispatcher = new Dispatcher();
    dispatcher.me = { user: 'alice', roles: ['admin'] };
    dispatcher.settings = [shop({ close_issues: true })];
  });

  afterEach(tearDown);

  const headings = () =>
    [...page().querySelectorAll('.ag-header-cell')].map((h) =>
      text(h.querySelector('button, span')!),
    );
  const sortBy = async (header: string) => {
    [...page().querySelectorAll<HTMLButtonElement>('button[data-sort]')]
      .find((b) => text(b) === header)!
      .click();
    await settle(50);
  };
  const byName = () => page().querySelector<HTMLInputElement>('[aria-label="Filter by name"]')!;

  it('lists the repositories in one grid on the wide page', async () => {
    two();
    await render('repositories');

    expect(page().querySelectorAll('ag-grid-angular')).toHaveLength(1);
    expect(page().querySelector('.hx-settings-page-wide')).not.toBeNull();
    expect(headings()).toEqual(['Name', 'State', 'Base', 'User', 'Labels', 'Switched on for it']);
    const cells = (repo: string) =>
      ['repo', 'state', 'base', 'user', 'labels', 'switched'].map((column) =>
        text(row(repo).querySelector(`[col-id="${column}"]`)!),
      );
    expect(cells('acme/api')).toEqual([
      'acme/api',
      'Switched on',
      'main',
      'bob',
      'Accept goSkip none',
      'Delete the branch of a merged item',
    ]);
    // The labels of the instance are not named.
    expect(cells('acme/shop')).toEqual([
      'acme/shop',
      'Switched off',
      'main',
      'alice',
      '',
      'Close the issue of a merged itemDelete the branch of a merged item',
    ]);
    expect(text()).toContain('docs/configuration.md');
    expect(page().querySelector('[name="faults"], [name="routes"]')).toBeNull();
  });

  it('is as high as its rows', async () => {
    await render('repositories');

    const grid = page().querySelector('app-grid')!;
    expect(grid.classList).not.toContain('fill');
    expect(grid.querySelector('.ag-layout-auto-height')).not.toBeNull();
  });

  it.each([
    ['Name', 'repo'],
    ['State', 'state'],
    ['Base', 'base'],
    ['User', 'user'],
  ])('sorts by %s', async (header, column) => {
    dispatcher.settings = [
      { ...shop({ on: true, base: 'next', user: 'bob' }), repo: 'acme/b' },
      { ...shop({ on: false, base: 'main', user: 'alice' }), repo: 'acme/a' },
    ];
    await render('repositories');
    const values = () =>
      [...page().querySelectorAll(`.ag-row [col-id="${column}"]`)].map((c) => text(c));
    // The name is sorted as the grid starts.
    if (column !== 'repo') {
      await sortBy(header);
    }
    const ascending = values();
    expect(ascending).toEqual([...ascending].sort());

    await sortBy(header);
    expect(values()).toEqual([...ascending].reverse());
    expect(page().querySelector(`[data-sort="${column}"]`)!.getAttribute('aria-label')).toBe(
      `Sort by ${header}, descending`,
    );
  });

  it('does not sort by the labels or by what is switched on', async () => {
    await render('repositories');

    expect([...page().querySelectorAll('[data-sort]')].map((b) => b.getAttribute('data-sort'))).toEqual(
      ['repo', 'state', 'base', 'user'],
    );
  });

  it('filters by a part of the name, and says when none fits', async () => {
    two();
    await render('repositories');
    expect(names()).toEqual(['acme/api', 'acme/shop']);

    const filter = async (value: string) => {
      await type(byName(), value);
      await settle(50);
    };
    await filter(' SHOP ');
    expect(names()).toEqual(['acme/shop']);
    await filter('none');
    expect(names()).toEqual([]);
    expect(text()).toContain('No repository fits the filters.');
    await filter('');
    expect(names()).toEqual(['acme/api', 'acme/shop']);
  });

  it.each([
    ['state', 'Switched on', 'All states', ['acme/api']],
    ['base', 'next', 'All bases', ['acme/web']],
    ['user', 'alice', 'All users', ['acme/shop', 'acme/web']],
  ])('filters by %s', async (name, value, all, found) => {
    two();
    dispatcher.settings.push({ ...shop({ base: 'next' }), repo: 'acme/web' });
    await render('repositories');

    await chooseOption(`filter-${name}`, value, () => settle(50));
    expect(names()).toEqual(found);
    await chooseOption(`filter-${name}`, all, () => settle(50));
    expect(names()).toHaveLength(3);
  });

  it('says that there is no repository to see', async () => {
    dispatcher.settings = [];
    await render('repositories');

    expect(text(main())).toContain('There is no repository you may see.');
    expect(page().querySelector('ag-grid-angular')).toBeNull();
  });

  it.each([
    ['a click', (tr: HTMLElement) => tr.click()],
    [
      'Enter',
      (tr: HTMLElement) => tr.dispatchEvent(new KeyboardEvent('keydown', { key: 'Enter' })),
    ],
    ['Space', (tr: HTMLElement) => tr.dispatchEvent(new KeyboardEvent('keydown', { key: ' ' }))],
  ])('opens the page of a row by %s and puts the focus back on it', async (_, activate) => {
    two();
    await render('repositories');
    const tr = row('acme/shop');
    expect(tr.getAttribute('tabindex')).toBe('0');
    tr.focus();
    activate(tr);
    await settle(1);
    expect(address()).toBe(shopAddress);
    expect(text(main())).toContain('acme/shop');
    expect(sheet()).not.toBeNull();
    expect(dialogs()).toBe(0);

    await open('repositories');
    expect(sheet()).toBeNull();
    expect(document.activeElement).toBe(row('acme/shop'));

    // The same row opens it again.
    activate(row('acme/shop'));
    await settle(1);
    expect(address()).toBe(shopAddress);
  });

  it('has a page with an address of its own for each group, one of which is seen', async () => {
    await openShop();
    expect(tabs().map((t) => text(t))).toEqual([
      'General',
      'Intake',
      'After the merge',
      'Disturbances',
      'Planning and refinement',
      'Release',
      'Project review',
      'Remove',
    ]);
    expect(tab()).toBe('General');
    const paths = ['intake', 'merge', 'disturbances', 'planning', 'release', 'review', 'remove'];
    for (const [index, path] of paths.entries()) {
      await go(text(tabs()[index + 1]));
      expect(address()).toBe(`/settings/repositories/acme/shop/${path}`);
      expect(sheet().querySelectorAll('[role="tabpanel"]')).toHaveLength(1);
      expect(sheet().querySelectorAll('form')).toHaveLength(path === 'remove' ? 0 : 1);
      // One primary button: Save, and Remove where nothing is saved.
      expect(
        [...sheet().querySelectorAll('button.hx-button')].map((button) => text(button)),
      ).toEqual([path === 'remove' ? 'Remove' : 'Save']);
    }
    await go('General');
    expect(address()).toBe(shopAddress);
  });

  it('opens the group its address names', async () => {
    await openShop('planning');

    expect(crumb()).toBe('General › Repositories');
    expect(tab()).toBe('Planning and refinement');
    expect(box('plan_issues')).not.toBeNull();
    expect(box('base')).toBeNull();
  });

  it('says that there is no such repository to see', async () => {
    await render('repositories/acme/gone/settings');

    expect(text(main())).toContain('There is no repository acme/gone that you may see.');
  });

  it('says beside each switch what partition does while it is on', async () => {
    dispatcher.settings = [
      shop({
        red_base_issues: true,
        plan_issues: true,
        refine_issues: true,
        release: {
          candidate_workflow: '',
          release_workflow: '',
          test: true,
          test_needs: null,
        },
      }),
    ];
    await openShop();
    const said: string[] = [];
    for (const group of tabs()
      .slice(0, -1)
      .map((t) => text(t))) {
      await go(group);
      for (const input of sheet().querySelectorAll<HTMLInputElement>('input[type="checkbox"]')) {
        expect(described(input).trim(), input.name).toMatch(/^partition .+\.$/);
        said.push(input.name);
      }
    }
    expect(said.sort()).toEqual(
      [...switches.map((s) => s.key), 'on', 'itemsOfReleaser', 'noSkip', 'releases', 'test'].sort(),
    );
  });

  it.each([
    ['disturbances', 'red_base_issues', ['red_base_repairs']],
    ['planning', 'plan_issues', ['plan_label']],
    ['planning', 'breakdown_issues', ['breakdown_label']],
    [
      'planning',
      'refine_issues',
      [
        'refine_label',
        'refine_limit',
        'refine_at',
        'refine_clears',
        'refine_on_label',
        'refine_proposals',
      ],
    ],
    [
      'release',
      'releases',
      ['candidate_workflow', 'release_workflow', 'release_check', 'test', 'test_needs'],
    ],
  ])('shows in %s what depends on %s only while it is on', async (group, name, dependents) => {
    await openShop(group);
    const shown = () => dependents.filter((d) => box(d) !== null);
    expect(shown()).toEqual([]);
    box(name).click();
    await settle();
    expect(shown()).toEqual(dependents);
    box(name).click();
    await settle();
    expect(shown()).toEqual([]);
  });

  it('shows the tags of the worker while it tries or checks after a release', async () => {
    dispatcher.settings = [
      shop({
        release: {
          candidate_workflow: '',
          release_workflow: '',
          release_check: 'docs/release-check.md',
          test: false,
          test_needs: ['browser'],
        },
      }),
    ];
    await openShop('release');

    expect(entries(box('test_needs'))).toEqual(['browser']);
    await type(box('release_check'), '');
    expect(box('test_needs')).toBeNull();
    box('test').click();
    await settle();
    expect(entries(box('test_needs'))).toEqual(['browser']);
  });

  it('does not send a refine time whose field is not shown', async () => {
    dispatcher.settings = [shop({ refine_issues: true, refine_at: '07:00 UTC' })];
    await openShop('planning');

    await type(box('refine_at'), '08:00');
    box('refine_issues').click();
    await change();

    expect(posts()[0].value).toMatchObject({ refine_issues: false, refine_at: '07:00 UTC' });
  });

  it('takes with a switch that is turned off what depends on it', async () => {
    dispatcher.settings = [
      shop({
        refine_issues: true,
        refine_label: 'refine-me',
        refine_limit: 5,
        refine_clears: ['a'],
        refine_proposals: true,
        refine_at: '07:00 UTC',
      }),
    ];
    await openShop('planning');
    box('refine_issues').click();
    await change();

    expect(posts()[0].value).toMatchObject({
      refine_issues: false,
      refine_label: null,
      refine_limit: null,
      refine_clears: [],
      refine_proposals: false,
      // The time may stay while the runs are off.
      refine_at: '07:00 UTC',
    });
  });

  it('comes back to the list with the back button', async () => {
    await render('repositories');
    TestBed.inject(Router).setUpLocationChangeListener();
    row('acme/shop').click();
    await settle(1);
    TestBed.inject(Location).back();
    await settle(1);

    expect(address()).toBe('/settings/repositories');
    expect(sheet()).toBeNull();
  });

  const toTheList = () => open('repositories');
  const toAnotherGroup = () => go('Release');
  const toAnotherPageOfTheSettings = async () => {
    [...page().querySelectorAll<HTMLElement>('[role="treeitem"] .hx-tree-node-label')]
      .find((label) => text(label) === 'Labels')!
      .click();
    await settle(1);
  };
  const toAnotherPageOfTheApp = async () => {
    void TestBed.inject(Router).navigateByUrl('/board');
    await settle(1);
  };
  it.each([
    ['to another group', toAnotherGroup, '/settings/repositories/acme/shop/release'],
    ['to the list', toTheList, '/settings/repositories'],
    ['to another page of the settings', toAnotherPageOfTheSettings, '/settings/labels'],
    ['to another page of the app', toAnotherPageOfTheApp, '/board'],
  ])('asks before it goes %s with a change that is not saved', async (_, leave, there) => {
    await openShop('intake');
    await type(box('accept_label'), 'go');
    await leave();
    expect(text(dialog()!)).toContain('What you typed is not saved.');
    await press('Keep editing', dialog()!);
    expect(dialogs()).toBe(0);
    expect(address()).toBe('/settings/repositories/acme/shop/intake');
    expect(tab()).toBe('Intake');
    expect(box('accept_label').value).toBe('go');

    await leave();
    await press('Discard', dialog()!);
    expect(dialogs()).toBe(0);
    expect(address()).toBe(there);
    expect(posts()).toEqual([]);
    await open('repositories/acme/shop/intake');
    expect(box('accept_label').value).toBe('');
  });

  it('asks nothing when what was typed is taken back', async () => {
    await openShop('intake');
    await type(box('accept_label'), 'go');
    await type(box('accept_label'), '');
    await go('General');

    expect(dialogs()).toBe(0);
    expect(tab()).toBe('General');
  });

  it('asks before the back button leaves a group with a change', async () => {
    await render('repositories');
    TestBed.inject(Router).setUpLocationChangeListener();
    row('acme/shop').click();
    await settle(1);
    await type(box('base'), 'next');
    TestBed.inject(Location).back();
    await settle(1);
    expect(text(dialog()!)).toContain('What you typed is not saved.');
    await press('Keep editing', dialog()!);
    expect(address()).toBe(shopAddress);
    expect(box('base').value).toBe('next');

    TestBed.inject(Location).back();
    await settle(1);
    await press('Discard', dialog()!);
    expect(dialogs()).toBe(0);
    expect(address()).toBe('/settings/repositories');
  });

  it('asks before it closes the dialog to add with something typed', async () => {
    await render('repositories');
    await openAdd();
    await type(field('repo', addForm()), 'acme/new');
    await closeButton();
    await press('Keep editing', dialog()!);
    expect(field('repo', addForm()).value).toBe('acme/new');

    await closeButton();
    await press('Discard', dialog()!);
    expect(dialogs()).toBe(0);
    await openAdd();
    expect(field('repo', addForm()).value).toBe('');
    await closeButton();
    expect(dialogs()).toBe(0);
  });

  it('switches the issues of dependency alerts, off for a setting without the key', async () => {
    const stored = shop();
    delete (stored.value as Partial<Repository>).dependency_issues;
    dispatcher.settings = [stored];
    await openShop('disturbances');

    const toggle = box('dependency_issues');
    expect(toggle.checked).toBe(false);
    expect(text(sheet())).toContain('Issues for dependency alerts');
    toggle.click();
    await change();

    expect(posts()).toMatchObject([{ repo: 'acme/shop', value: { dependency_issues: true } }]);
    await open('repositories');
    expect(text(row('acme/shop'))).toContain('Issues for dependency alerts');
  });

  it('has the deletion of merged branches on until a person switches it off', async () => {
    await openShop('merge');

    expect(box('delete_branches').checked).toBe(true);
    box('delete_branches').click();
    await change();

    expect(posts()).toMatchObject([{ repo: 'acme/shop', value: { delete_branches: false } }]);
    expect(box('delete_branches').checked).toBe(false);
  });

  it('switches refine runs on and saves their label and limit', async () => {
    await openShop('planning');

    box('refine_issues').click();
    await settle();
    await type(box('refine_label'), 'refine-me');
    await type(box('refine_limit'), '25');
    await change();

    expect(posts()[0]).toMatchObject({
      value: { refine_issues: true, refine_label: 'refine-me', refine_limit: 25 },
    });
    expect(text(sheet())).toContain('Overridden, instead of partition:refine (default)');
  });

  it('saves the limit and the refinement of the proposals of project reviews', async () => {
    dispatcher.settings = [shop({ refine_issues: true })];
    await openShop('planning');

    box('refine_proposals').click();
    await change();
    await go('Project review');
    await type(box('review_proposals_limit'), '5');
    await change();

    expect(posts()[0]).toMatchObject({ value: { refine_proposals: true } });
    expect(posts()[1]).toMatchObject({ value: { review_proposals_limit: 5 } });
  });

  it('switches the sub-issues of breakdowns on', async () => {
    await openShop('planning');

    box('breakdown_issues').click();
    await change();

    expect(posts()[0]).toMatchObject({ value: { breakdown_issues: true } });
    expect(text(sheet())).toContain('Sub-issues from breakdowns');
  });

  it('shows and changes the breakdown label', async () => {
    await openShop('planning');
    expect(box('breakdown_label')).toBeNull();
    box('breakdown_issues').click();
    await settle();
    await type(box('breakdown_label'), 'team:break');
    await change();

    expect(posts()[0]).toMatchObject({
      value: { breakdown_issues: true, breakdown_label: 'team:break' },
    });
    expect(text(sheet())).toContain('Overridden, instead of partition:breakdown (default)');
  });

  it('switches the observation of patterns on', async () => {
    await openShop('disturbances');

    box('observe_patterns').click();
    await change();

    expect(posts()[0]).toMatchObject({ value: { observe_patterns: true } });
    expect(text(sheet())).toContain('Observe patterns of disturbances');
  });

  it('lets an admin mark the repository as a sandbox', async () => {
    await openShop();

    box('sandbox').click();
    await change();

    expect(posts()[0]).toMatchObject({ value: { sandbox: true } });
  });

  it('does not let an operator change the sandbox mark', async () => {
    dispatcher.me = { user: 'alice', roles: ['operator'] };
    dispatcher.settings = [shop({ sandbox: true })];
    await openShop();

    expect(box('sandbox')).toBeNull();
    expect(text(sheet())).toContain('Sandbox of replays');
    await go('After the merge');
    expect(box('close_issues').disabled).toBe(false);
  });

  it('shows and changes whom an item belongs to', async () => {
    dispatcher.me = { user: 'alice', roles: ['operator'] };
    await openShop();
    expect(box('itemsOfReleaser').checked).toBe(true);

    box('itemsOfReleaser').click();
    await settle();
    await change();

    expect(posts()[0]).toMatchObject({ value: { item_user: 'repository' } });
  });

  it('shows that every item belongs to the user of the repository', async () => {
    dispatcher.settings = [shop({ item_user: 'repository' })];
    await openShop();

    expect(box('itemsOfReleaser').checked).toBe(false);
  });

  it('saves how many items may be in work, also none', async () => {
    await openShop('intake');

    await type(box('open_items_limit'), '0');
    await change();

    expect(posts()[0]).toMatchObject({ value: { open_items_limit: 0 } });
  });

  it('sets the labels a refine release takes off', async () => {
    dispatcher.settings = [shop({ refine_issues: true })];
    await openShop('planning');

    await type(box('refine_clears'), ' needs-refinement, ,needs-decision ');
    await change();

    expect(posts()[0]).toMatchObject({
      value: { refine_clears: ['needs-refinement', 'needs-decision'] },
    });
    expect(entries(box('refine_clears'))).toEqual(['needs-refinement', 'needs-decision']);
    expect(
      describeRepository({ ...newRepository('main', 'alice'), refine_clears: ['a', 'b'] }),
    ).toContain('A refine release takes off a, b');
    expect(repositoryField('repos[0].refine_clears: holds an empty label')).toBe('refine_clears');
  });

  it('sets when refine runs start by themselves, at a time and after the label', async () => {
    dispatcher.settings = [shop({ refine_issues: true })];
    await openShop('planning');

    box('refine_on_label').click();
    await type(box('refine_at'), '07:00');
    await zone('refine-zone', 'Europe/Berlin');
    await change();

    expect(posts()[0]).toMatchObject({
      value: { refine_on_label: true, refine_at: '07:00 Europe/Berlin' },
    });
    expect(box('refine_at').value).toBe('07:00');
    expect(chosen('refine-zone')).toBe('Europe/Berlin');
    expect(
      describeRepository({
        ...newRepository('main', 'alice'),
        refine_at: '07:00 Europe/Berlin',
      }),
    ).toContain('Refine runs start at 07:00 Europe/Berlin');
  });

  it('sends only what the group changed, one change after the other', async () => {
    await openShop();
    await type(box('base'), 'next');
    await change();
    await go('Intake');
    await type(box('accept_label'), 'go');
    await change();

    expect(posts()[0]).toMatchObject({ value: { base: 'next', accept_label: null } });
    expect(posts()[1]).toMatchObject({ revision: 6, value: { base: 'next', accept_label: 'go' } });
    // The person's own save is no change of someone else.
    expect(text(sheet())).not.toContain('changed while you were typing');
    await go('General');
    expect(dialogs()).toBe(0);
  });

  it('says that nothing is changed in a group', async () => {
    await openShop('release');
    await save();

    expect(text(groupForm('Release'))).toContain('Nothing is changed yet.');
    expect(dialogs()).toBe(0);
  });

  it('lists the reachable repositories to search and choose, those there already marked', async () => {
    dispatcher.reachable = reachable([
      { repo: 'ACME/Shop', stored: false },
      { repo: 'acme/api', stored: true },
      'acme/new',
      { repo: 'acme/old', archived: true },
    ]);
    await render('repositories');
    await openAdd();

    expect(options().map((o) => text(o))).toEqual([
      'ACME/Shop (added already)',
      'acme/api (added already)',
      'acme/new',
      'acme/old (archived)',
    ]);
    expect(options().map((o) => o.getAttribute('aria-disabled') === 'true')).toEqual([
      true,
      true,
      false,
      false,
    ]);
    await pick('ACME/Shop', 'acme/api', 'acme/new');
    expect(addForm().querySelectorAll('input[name^="base "]')).toHaveLength(1);

    const searched = field('search', dialog()!);
    await type(searched, 'OLD');
    expect(options().map((o) => text(o))).toEqual(['acme/old (archived)']);
    await pick('acme/old');
    await type(searched, '');
    // What the search hid stays chosen.
    expect(option('acme/new').getAttribute('aria-selected')).toBe('true');
    expect(option('acme/old').getAttribute('aria-selected')).toBe('true');
    await pick('acme/new');
    expect(addForm().querySelectorAll('input[name^="base "]')).toHaveLength(1);
    expect(baseOf('acme/old')).toBeTruthy();
  });

  it('asks user and base once, the base beginning at each default branch', async () => {
    dispatcher.settings = [];
    dispatcher.reachable = reachable([
      { repo: 'acme/a', default_branch: 'trunk' },
      { repo: 'acme/b', default_branch: 'develop' },
    ]);
    await render('repositories');
    await openAdd();
    await pick('acme/a', 'acme/b');

    expect(addForm().querySelectorAll('input[name="user"]')).toHaveLength(1);
    expect(baseOf('acme/a').value).toBe('trunk');
    expect(baseOf('acme/b').value).toBe('develop');
    await type(baseOf('acme/b'), 'release/next');
    await type(field('user', addForm()), 'alice');
    await press('Add the chosen', addForm());
    expect(notes()[0]).toContain('starts switched off');
    expect(posts()).toEqual([]);
    await press('Cancel', dialog()!);
    expect(posts()).toEqual([]);
    await send();

    expect(posts()).toEqual([
      {
        name: 'repository',
        repo: 'acme/a',
        revision: 0,
        value: newRepository('trunk', 'alice'),
      },
      {
        name: 'repository',
        repo: 'acme/b',
        revision: 0,
        value: newRepository('release/next', 'alice'),
      },
    ]);
    // Switched off, and what is missing.
    expect(results()).toHaveLength(2);
    expect(results()[0]).toContain('acme/a: Added. It is switched off.');
    expect(results()[0]).toContain('partition user grant alice acme/a');
    expect(results()[1]).toContain('partition user grant alice acme/b');
    expect(text(row('acme/b'))).toContain('Switched off');
    expect(option('acme/a').getAttribute('aria-disabled')).toBe('true');
    expect(addForm().querySelectorAll('input[name^="base "]')).toHaveLength(0);
    // Nothing of it is unsent.
    await closeButton();
    expect(dialogs()).toBe(0);
    await openAdd();
    expect(results()).toEqual([]);
  });

  it('adds the others when some are refused, each refusal beside its name', async () => {
    dispatcher.settings = [];
    dispatcher.reachable = reachable(['acme/a', 'acme/b', 'acme/c', 'acme/d']);
    await render('repositories');
    await openAdd();
    await pick('acme/a', 'acme/b', 'acme/c', 'acme/d');
    await type(field('user', addForm()), 'alice');
    dispatcher.changes.push(
      answered({ error: 'invalid_value', message: 'there is no user "alice"' }, 400),
      answered({ setting: { ...shop({}, 1, 'alice'), repo: 'acme/b' } }, 200),
      new Error('connection reset'),
      answered(
        {
          error: 'changed_since',
          setting: { ...shop({}, 1, 'carol'), repo: 'acme/d' },
        },
        409,
      ),
    );
    // What the dispatcher holds afterwards.
    dispatcher.settings = ['acme/b', 'acme/d'].map((repo) => ({
      ...shop(),
      repo,
    }));
    await send();

    expect(posts()).toHaveLength(4);
    expect(results()).toEqual([
      'acme/a: there is no user "alice"',
      expect.stringContaining('acme/b: Added.'),
      expect.stringContaining('acme/c: No answer came, so it is not known'),
      'acme/d: carol added it meanwhile. Nothing was changed.',
    ]);
    // What was not added stays chosen, but not what partition has now.
    expect(baseOf('acme/a')).toBeTruthy();
    expect(baseOf('acme/b')).toBeNull();
    await press('Add the chosen', addForm());
    expect([...dialog()!.querySelectorAll('li.new')].map((li) => text(li))).toEqual([
      'acme/a, base main',
      'acme/c, base main',
    ]);
  });

  it.each([
    [answered({}, 500), 'The dispatcher failed, so it is not known'],
    [answered({ error: 'too_large' }, 413), 'The dispatcher refused the change (status 413).'],
  ])('says of an addition what an unexpected answer means (%#)', async (answer, said) => {
    dispatcher.settings = [];
    await render('repositories');
    await openAdd();
    await chooseName('acme/new', 'main');
    await type(field('user', addForm()), 'alice');
    dispatcher.changes.push(answer);
    await send();

    expect(results()[0]).toContain(`acme/new: ${said}`);
    expect(baseOf('acme/new').value).toBe('main');
  });

  it.each([
    [answered({ error: 'no_github' }, 404), 'This instance has no GitHub App.'],
    [answered({ error: 'github_read_failed' }, 502), 'The dispatcher could not read GitHub.'],
    [answered({ error: 'request timeout' }, 503), 'The dispatcher answered with status 503.'],
    [new Error('connection reset'), 'No answer came.'],
  ])('says why the list cannot be read and takes a typed name (%#)', async (answer, why) => {
    dispatcher.settings = [];
    dispatcher.lists.push(answer);
    await render('repositories');
    await openAdd();

    expect(text(dialog()!)).toContain(`The list of repositories cannot be read. ${why}`.trim());
    expect(document.querySelector('hx-listbox')).toBeNull();
    await chooseName('acme/typed', 'main');
    await type(field('user', addForm()), 'alice');
    await send();
    expect(posts()).toMatchObject([{ repo: 'acme/typed', value: newRepository('main', 'alice') }]);
  });

  it('reads the list again, past what the dispatcher keeps, and names what is not in it', async () => {
    dispatcher.lists.push(new Error('connection reset'));
    dispatcher.reachable = reachable(['acme/new'], {
      unread: [
        {
          account: 'globex',
          url: 'https://github.example/globex',
          error: 'suspended',
        },
      ],
      missing: {
        note: 'A repository is missing when.',
        install_url: 'https://github.example/install',
        selected: [{ account: 'acme', url: 'https://github.example/acme' }],
      },
    });
    await render('repositories');
    await openAdd();
    await press('Read the list again', dialog()!);

    const read = dispatcher.requests.filter((r) => r.url.pathname === '/v1/github/repositories');
    expect(read.map((r) => r.url.search)).toEqual(['', '?refresh=true']);
    expect(options().map((o) => text(o))).toEqual(['acme/new']);
    expect(text(dialog()!)).toContain('The repositories of globex are not in the list: suspended');
    expect([...dialog()!.querySelectorAll('a')].map((a) => a.getAttribute('href'))).toEqual([
      'https://github.example/install',
      'https://github.example/acme',
    ]);
  });

  it('checks the chosen ones before it asks', async () => {
    dispatcher.reachable = reachable(['acme/new']);
    await render('repositories');
    await openAdd();
    await press('Add the chosen', addForm());
    expect(text(addForm())).toContain('Choose a repository or type a name.');

    await type(field('repo', addForm()), 'ACME/Shop');
    await press('Add the chosen', addForm());
    expect(text(addForm())).toContain('added already');
    expect(document.activeElement).toBe(field('repo', addForm()));

    await type(field('repo', addForm()), 'shop');
    await press('Choose this name', addForm());
    expect(text(addForm())).toContain('as owner/name');

    // A typed name that the list has takes its name and default branch.
    await type(field('repo', addForm()), 'ACME/NEW');
    await press('Choose this name', addForm());
    expect(option('acme/new').getAttribute('aria-selected')).toBe('true');
    expect(baseOf('acme/new').value).toBe('main');
    await type(baseOf('acme/new'), ' ');
    await press('Add the chosen', addForm());
    expect(baseOf('acme/new').getAttribute('aria-invalid')).toBe('true');
    expect(field('user', addForm()).getAttribute('aria-invalid')).toBe('true');
    expect(dialogs()).toBe(1);
    expect(posts()).toEqual([]);

    await press('Leave out', addForm());
    expect(addForm().querySelectorAll('input[name^="base "]')).toHaveLength(0);
    expect(option('acme/new').getAttribute('aria-selected')).toBe('false');
  });

  it('counts a typed name when a field is left after the first send', async () => {
    dispatcher.reachable = reachable(['acme/new']);
    await render('repositories');
    await openAdd();
    await press('Add the chosen', addForm());
    const leave = async () => {
      field('repo', addForm()).dispatchEvent(new FocusEvent('focusout', { bubbles: true }));
      await settle();
    };

    await type(field('repo', addForm()), 'acme/other');
    await leave();
    expect(text(addForm())).not.toContain('Choose a repository or type a name.');

    await type(field('repo', addForm()), 'other');
    await leave();
    expect(text(addForm())).toContain('as owner/name');
    expect(text(addForm())).not.toContain('Choose a repository or type a name.');
  });

  /** Asks for two additions and holds the answer of the first until the function is called. */
  async function addUnanswered(): Promise<(response: Response) => void> {
    dispatcher.settings = [];
    await render('repositories');
    await openAdd();
    let answer!: (response: Response) => void;
    dispatcher.changes.push(new Promise<Response>((resolve) => (answer = resolve)));
    await chooseName('acme/new', 'main');
    await chooseName('acme/more', 'main');
    await type(field('user', addForm()), 'alice');
    await send();
    return answer;
  }

  it('goes on when the dialog is closed, and says on return what became of each', async () => {
    const answer = await addUnanswered();
    expect(results()).toEqual(['acme/new: Waiting …', 'acme/more: Waiting …']);
    // What was sent is on its way, so nothing is asked.
    await closeButton();
    expect(dialogs()).toBe(0);
    answer(answered({ error: 'no_right' }, 403));
    await settle(1);
    await openAdd();

    expect(posts()).toHaveLength(2);
    expect(results()).toEqual([
      'acme/new: You may not change this setting.',
      expect.stringContaining('acme/more: Added.'),
    ]);
  });

  it('asks no second addition while one is on its way', async () => {
    const answer = await addUnanswered();
    await chooseName('acme/other', 'main');
    await type(field('user', addForm()), 'alice');
    addForm().requestSubmit();
    await settle(1);
    expect(dialogs()).toBe(1);
    expect(posts()).toHaveLength(1);
    answer(answered({ error: 'no_right' }, 403));
    await settle(1);

    expect(posts()).toHaveLength(2);
    expect(baseOf('acme/new')).toBeTruthy();
    expect(baseOf('acme/other')).toBeTruthy();
  });

  it('removes a repository after it says what stays and goes, and asks', async () => {
    two();
    await openShop('remove');
    expect(text(sheet())).toContain('partition forgets the settings of acme/shop');
    expect(text(sheet())).toContain('What stays:');
    expect(look('Remove', sheet())).toEqual(['danger', 'outlined']);
    await press('Remove', sheet());
    expect(notes().join(' ')).toContain('What stays:');
    expect(dialog()!.querySelector('dl')).toBeNull();
    await press('Cancel', dialog()!);
    expect(posts()).toEqual([]);

    await press('Remove', sheet());
    expect(look('Remove repository', dialog()!)).toEqual(['danger']);
    expect(look('Cancel', dialog()!)).toEqual(['secondary', 'text']);
    await press('Remove repository', dialog()!);

    expect(posts()).toEqual([{ name: 'repository', repo: 'acme/shop', revision: 5, value: null }]);
    expect(dialogs()).toBe(0);
    expect(address()).toBe('/settings/repositories');
    expect(names()).toEqual(['acme/api']);
    expect(text(main())).toContain('Removed acme/shop.');
    expect(document.activeElement).toBe(button('Add repositories'));
  });

  it('shows what is still open when the removal is refused', async () => {
    await openShop('remove');
    const message = 'repository acme/shop is not removed: it is switched on, item 12 is in work';
    dispatcher.changes.push(answered({ error: 'invalid_value', message }, 400));
    await press('Remove', sheet());
    await press('Remove repository', dialog()!);

    expect(dialogs()).toBe(0);
    expect(text(sheet().querySelector('[role="alert"]')!)).toBe(message);
  });

  it('asks again when the repository changed before the removal', async () => {
    await openShop('remove');
    const theirs = shop({ on: true }, 6, 'carol');
    dispatcher.changes.push(answered({ error: 'changed_since', setting: theirs }, 409));
    dispatcher.settings = [theirs];
    await press('Remove', sheet());
    await press('Remove repository', dialog()!);

    expect(text(dialog()!)).toContain('carol changed this setting meanwhile');
    await press('Remove repository', dialog()!);
    expect(posts()[1]).toMatchObject({ revision: 6, value: null });
    expect(names()).toEqual([]);
  });

  it('takes a repository that someone else removed out of the list', async () => {
    await openShop('remove');
    const gone = {
      name: 'repository',
      repo: 'acme/shop',
      revision: 0,
      value: null,
    };
    dispatcher.changes.push(answered({ error: 'changed_since', setting: gone }, 409));
    dispatcher.settings = [];
    await press('Remove', sheet());
    await press('Remove repository', dialog()!);

    expect(dialogs()).toBe(0);
    expect(names()).toEqual([]);
  });

  it('offers neither adding nor removing without the admin role', async () => {
    dispatcher.me = { user: 'alice', roles: ['operator'] };
    await openShop('remove');

    expect(tabs().map((t) => text(t))).not.toContain('Remove');
    expect(tab()).toBe('General');
    expect(sheet().querySelector('button[name="remove"]')).toBeNull();
    expect(text(sheet())).not.toContain('What stays:');
    await open('repositories');
    expect(button('Add repositories')).toBeUndefined();
  });

  it('says what follows and asks before base or user change', async () => {
    dispatcher.settings = [shop({ on: true })];
    await openShop();
    await type(box('base'), 'release/next');
    await type(box('user'), 'bob');
    await save();

    expect(notes().join(' ')).toContain('merged into release/next');
    expect(notes().join(' ')).toContain('keep the base main');
    expect(notes().join(' ')).toContain('The workers of bob take the jobs');
    expect(posts()).toEqual([]);
    await press('Cancel', dialog()!);
    expect(posts()).toEqual([]);
    expect(box('base').value).toBe('release/next');

    await change();
    expect(posts()[0]).toMatchObject({
      name: 'repository',
      repo: 'acme/shop',
      revision: 5,
      value: { base: 'release/next', user: 'bob', on: true },
    });
    expect(posts()[0]).not.toHaveProperty('user');
  });

  it('says what follows and asks before it switches on', async () => {
    dispatcher.settings.push({
      name: 'accept_label',
      revision: 1,
      value: 'agent:auto',
    });
    await openShop();
    expect(text(sheet())).toContain('partition user grant alice acme/shop');
    await switchOn();

    expect(notes()[0]).toContain('with the label partition:auto or agent:auto');
    expect(notes()[0]).toContain('merged into main');
    expect(posts()).toEqual([]);
    await press('Change', dialog()!);
    expect(posts()[0]).toMatchObject({
      value: { on: true, close_issues: true },
    });
    expect(flip().checked).toBe(true);

    flip().click();
    await settle();
    await save();
    expect(notes()[0]).toContain('accepts no new item');
    await press('Cancel', dialog()!);
    expect(posts()).toHaveLength(1);
  });

  it('shows a refusal to switch on in the group', async () => {
    await openShop();
    const message = 'repository acme/shop: it is not switched on before its user has the grant';
    dispatcher.changes.push(answered({ error: 'invalid_value', message }, 400));
    await switchOn();
    await press('Change', dialog()!);

    expect(text(groupForm('General').querySelector('[role="alert"]')!)).toBe(message);
  });

  it('says at an empty field what is in force and where it comes from', async () => {
    await openShop('intake');
    expect(described(box('open_items_limit'))).toContain('In force: no limit (default)');
    expect(described(box('accept_label'))).toContain('In force: ready (instance)');
    expect(described(box('skip_labels'))).toContain(
      'In force: interactive, needs-decision, needs-refinement (instance)',
    );
    await go('Project review');
    expect(described(box('review_proposals_limit'))).toContain('In force: 10 (default)');
  });

  it.each<[string, string, Partial<Repository>, string, string]>([
    ['intake', 'accept_label', { accept_label: 'go' }, 'Accept label', 'ready (instance)'],
    ['intake', 'open_items_limit', { open_items_limit: 3 }, 'Items in work', 'no limit (default)'],
    [
      'intake',
      'skip_labels',
      { skip_labels: ['a'] },
      'Skip labels',
      'interactive, needs-decision, needs-refinement (instance)',
    ],
    [
      'planning',
      'refine_clears',
      { refine_issues: true, refine_clears: ['a'] },
      'Labels a refine release takes off',
      'none (default)',
    ],
  ])(
    'marks in %s an own value of %s and sets it back',
    async (group, key, own, label, inherited) => {
      dispatcher.settings = [shop(own)];
      await openShop(group);
      expect(described(box(key))).toContain(`Overridden, instead of ${inherited}`);

      await press('Reset', box(key).closest('hx-field')!);
      expect(described(box(key))).toContain(`In force: ${inherited}`);
      await change();

      expect(posts()[0].value[key]).toEqual(key === 'refine_clears' ? [] : null);
    },
  );

  it('sets the tags of the worker entry by entry, and back with Reset', async () => {
    const release = {
      candidate_workflow: '',
      release_workflow: '',
      test: true,
      test_needs: ['browser'],
    };
    dispatcher.settings = [shop({ release })];
    await openShop('release');

    await type(box('test_needs'), 'docker');
    expect(entries(box('test_needs'))).toEqual(['browser', 'docker']);
    await press('Reset', box('test_needs').closest('hx-field')!);
    expect(entries(box('test_needs'))).toEqual([]);
    await change();

    expect(posts()[0].value.release.test_needs).toBeNull();
  });

  it('tells no skip label of a repository from those of the instance', async () => {
    await openShop('intake');

    box('noSkip').click();
    await settle();
    expect(box('skip_labels')).toBeNull();
    await change();

    expect(posts()[0].value.skip_labels).toEqual([]);
  });

  it('has a number input with its bounds, a time picker and a zone of the browser', async () => {
    await openShop('review');
    const weeks = box('every_weeks');
    expect(weeks.closest('hx-input-number')).not.toBeNull();
    expect([weeks.getAttribute('aria-valuemin'), weeks.getAttribute('aria-valuemax')]).toEqual([
      '1',
      '26',
    ]);
    expect(box('at').closest('hx-time-picker')).not.toBeNull();
    expect(box('at').getAttribute('role')).toBe('combobox');
    expect(chosen('review-zone')).toBe(browserZone());
    document.getElementById('review-zone')!.click();
    await settle();
    expect(document.querySelector('.hx-select-overlay input')).not.toBeNull();
  });

  it('sends the rhythm with the zone of the browser when no other is picked', async () => {
    await openShop('review');
    await type(box('every_weeks'), '4');
    await type(box('at'), '02:00');
    await change();

    expect(posts()[0].value.rhythms).toEqual({
      'project-review': { every_weeks: 4, at: '02:00', time_zone: browserZone() },
    });
  });

  it('sends no value for a number that is emptied', async () => {
    dispatcher.settings = [shop({ open_items_limit: 3, review_proposals_limit: 4 })];
    await openShop('intake');
    await type(box('open_items_limit'), '');
    await change();

    expect(posts()[0].value).toMatchObject({ open_items_limit: null, review_proposals_limit: 4 });
  });

  it('shows the label names in force in their groups', async () => {
    dispatcher.settings = [
      shop({ accept_label: 'agent:auto', plan_issues: true }),
      ...dispatcher.settings.filter((s) => s.repo !== 'acme/shop'),
    ];
    await openShop('intake');
    expect(text(groupForm('Intake'))).toContain('Counts as partition:auto or agent:auto');
    await go('Planning and refinement');
    expect(text(groupForm('Planning and refinement'))).toContain(
      'In force: partition:plan or agent:plan (default)',
    );
  });

  it('keeps what someone else changed and asks again', async () => {
    await openShop('intake');
    await type(box('accept_label'), 'go');
    await save();
    const theirs = shop({ close_issues: false, base: 'next' }, 6, 'carol');
    dispatcher.changes.push(answered({ error: 'changed_since', version: 1, setting: theirs }, 409));
    dispatcher.settings = [theirs];
    await press('Change', dialog()!);

    expect(text(dialog()!)).toContain('carol changed this setting meanwhile');
    await press('Change', dialog()!);
    expect(posts()[1]).toMatchObject({
      revision: 6,
      value: { base: 'next', close_issues: false, accept_label: 'go' },
    });
  });

  it('sends only what the person changed over what holds now', async () => {
    await openShop('intake');
    await type(box('accept_label'), 'go');
    dispatcher.settings = [shop({ base: 'next' }, 6, 'carol')];
    await settle(15_000);
    expect(text(groupForm('Intake'))).toContain('changed while you were typing');
    expect(text(groupForm('Intake'))).toContain('Base next');
    await change();

    expect(posts()[0]).toMatchObject({
      revision: 6,
      value: { base: 'next', accept_label: 'go' },
    });
  });

  it('puts a refusal at its field', async () => {
    await openShop('release');
    const message = 'repos[0].release.release_workflow: "x" is not the name of a workflow file';
    dispatcher.changes.push(answered({ error: 'invalid_value', message }, 400));
    box('releases').click();
    await settle();
    await type(box('release_workflow'), 'x');
    await change();

    expect(box('release_workflow').getAttribute('aria-invalid')).toBe('true');
    expect(described(box('release_workflow'))).toContain(message);
    expect(document.activeElement).toBe(box('release_workflow'));
  });

  it('sets the review rhythm and says when the next one is due and why none starts', async () => {
    dispatcher.snapshot = state(10, {
      rhythms: [
        {
          repo: 'acme/shop',
          kind: 'project-review',
          every_weeks: 4,
          at: '02:00',
          time_zone: 'UTC',
          next_due: '2027-01-19T02:00:00Z',
          code: 'paused',
          reason: 'the instance is paused',
          skipped: 'main has no commit since acme/shop#task-3',
        },
      ],
    });
    await openShop('review');
    expect(text(sheet())).toContain('Next review due');
    expect(text(sheet())).toContain('None starts: the instance is paused.');
    expect(text(sheet())).toContain('The last one was skipped: main has no commit since');

    await type(box('every_weeks'), '4');
    await type(box('at'), '02:00');
    await zone('review-zone', 'Europe/Berlin');
    const message =
      'repository acme/shop.rhythms.project-review.time_zone: unknown time zone Europe/Berlin';
    dispatcher.changes.push(answered({ error: 'invalid_value', message }, 400));
    await change();

    const select = document.getElementById('review-zone')!;
    expect(select.getAttribute('aria-invalid')).toBe('true');
    expect(described(select)).toContain(message);
  });

  it('keeps the other rhythms when the page saves that of the reviews', async () => {
    const observe = { every_days: 1, at: '02:00', time_zone: 'UTC' };
    dispatcher.settings = [shop({ rhythms: { observe } })];
    await openShop('review');
    await type(box('every_weeks'), '4');
    await type(box('at'), '03:00');
    await zone('review-zone', 'UTC');
    await change();

    expect(posts().at(-1).value.rhythms).toEqual({
      observe,
      'project-review': { every_weeks: 4, at: '03:00', time_zone: 'UTC' },
    });
  });

  it('says a refusal that came after the person went to another group', async () => {
    await openShop('intake');
    let answer!: (response: Response) => void;
    dispatcher.changes.push(new Promise<Response>((resolve) => (answer = resolve)));
    await type(box('accept_label'), 'x');
    await change();
    await go('General');
    expect(dialogs()).toBe(0);
    answer(
      answered({ error: 'invalid_value', message: 'repos[0].accept_label: is not a label' }, 400),
    );
    await settle(1);

    expect(text(sheet())).toContain(
      'The change of Intake was refused: repos[0].accept_label: is not a label',
    );
  });

  it('lets an operator change their own repository, not base and user', async () => {
    dispatcher.me = { user: 'alice', roles: ['operator'] };
    await openShop();

    expect(box('base')).toBeNull();
    expect(box('user')).toBeNull();
    expect(flip()).not.toBeNull();
    expect(text(sheet())).toContain('Base main');
    expect(text(sheet())).toContain(
      'Only an admin changes the base, the user and the sandbox mark.',
    );
    await go('Intake');
    await type(box('accept_label'), 'go');
    await change();
    expect(posts()).toHaveLength(1);
    await go('General');
    await switchOn();
    await press('Change', dialog()!);
    expect(posts()[1]).toMatchObject({ value: { on: true, base: 'main', user: 'alice' } });
  });

  it('is read-only without a role', async () => {
    dispatcher.me = { user: 'alice', roles: [] };
    await openShop();

    expect(sheet().querySelector('form, input, button')).toBeNull();
    expect(text(sheet())).toContain('Switched on for it: Close the issue of a merged item');
    expect(text(sheet())).toContain('neither the operator nor the admin role');
  });

  it('gives every control a name and keeps them in the order of the Tab key', async () => {
    await openShop();
    for (const group of tabs().map((t) => text(t))) {
      await go(group);
      const controls = [
        ...sheet().querySelectorAll<HTMLElement>('input, button:not([role="tab"])'),
      ];
      expect(controls.length).toBeGreaterThan(0);
      for (const control of controls) {
        const name =
          control.getAttribute('aria-label') ||
          [...((control as HTMLInputElement).labels ?? [])].map((l) => text(l)).join(' ') ||
          text(control);
        expect(name, control.outerHTML).not.toBe('');
        expect(control.getAttribute('tabindex')).not.toBe('-1');
      }
    }
  });
});

describe('the values of a repository', () => {
  it('has each key of the setting in exactly one group', () => {
    // Every key, so that a new one does not compile without a place here.
    const all: Required<Repository> = {
      ...newRepository('main', 'alice'),
      item_user: '',
      delete_branches: true,
      red_base_repairs: true,
      dependency_issues: true,
      breakdown_issues: false,
      breakdown_label: null,
      observe_patterns: false,
      review_proposals_limit: null,
      open_items_limit: null,
      refine_proposals: false,
      refine_issues: false,
      refine_label: null,
      refine_limit: null,
      refine_at: null,
      refine_on_label: false,
      refine_clears: null,
      old_labels_ended: false,
      sandbox: false,
      rhythms: null,
    };
    // The web app sets none of these.
    const unset = ['old_labels_ended'];
    const grouped = groups.flatMap((g) => [...g.keys]);
    expect([...grouped].sort()).toEqual(
      Object.keys(all)
        .filter((key) => !unset.includes(key))
        .sort(),
    );
  });

  it('sends no key that was not changed', () => {
    const from: Repository = {
      ...newRepository('main', 'alice'),
      release: {
        candidate_workflow: '',
        release_workflow: '',
        test: null,
        test_needs: null,
      },
      skip_labels: [],
    };
    expect(repositoryChanges(from, repositoryDraft(from))).toEqual({});
    const draft = {
      ...repositoryDraft(from),
      reviewEvery: '4',
      reviewAt: ' 02:00 ',
      reviewZone: 'UTC',
    };
    const rhythms = {
      'project-review': { every_weeks: 4, at: '02:00', time_zone: 'UTC' },
    };
    expect(repositoryChanges(from, draft)).toEqual({ rhythms });
    const set = { ...from, rhythms };
    expect(repositoryChanges(set, { ...repositoryDraft(set), reviewEvery: '' })).toEqual({
      rhythms: null,
    });
    expect(describeRepository(set)).toContain('Project review every 4 weeks at 02:00 (UTC)');
    expect(repositoryChanges(from, { ...repositoryDraft(from), noSkip: false })).toEqual({
      skip_labels: null,
    });
  });

  it('says which items count against the limit of items in work', () => {
    const limited = (limit: number | null) =>
      describeRepository({ ...newRepository('main', 'alice'), open_items_limit: limit }).filter(
        (line) => line.includes('new item'),
      );
    expect(limited(5)).toEqual([
      'No new item is started with 5 in work. One that only waits for its merge does not count, unless the base is red; with those, at most 10 are in work',
    ]);
    expect(limited(0)).toEqual(['No new item is started']);
    expect(limited(null)).toEqual([]);
  });

  it('sets, shows and removes the check after a release', () => {
    const release = {
      candidate_workflow: '',
      release_workflow: '',
      test: true,
      test_needs: null,
    };
    const from: Repository = { ...newRepository('main', 'alice'), release };
    const set = { ...release, release_check: 'docs/release-check.md' };
    const draft = { ...repositoryDraft(from), releaseCheck: ' docs/release-check.md ' };
    expect(repositoryChanges(from, draft)).toEqual({ release: set });
    const checked = { ...from, release: set };
    expect(repositoryChanges(checked, repositoryDraft(checked))).toEqual({});
    expect(describeRepository(checked)).toContain(
      'After a release a session checks it by docs/release-check.md',
    );
    expect(repositoryChanges(checked, { ...repositoryDraft(checked), releaseCheck: '' })).toEqual({
      release,
    });
  });

  it('keeps who starts a release, which it does not set, when the section changes', () => {
    const release = {
      candidate_workflow: '',
      release_workflow: '',
      test: true,
      test_needs: null,
      release_start: 'milestone',
    };
    const from: Repository = { ...newRepository('main', 'alice'), release };
    expect(repositoryChanges(from, repositoryDraft(from))).toEqual({});
    expect(repositoryChanges(from, { ...repositoryDraft(from), test: false })).toEqual({
      release: { ...release, test: false },
    });
  });

  it('keeps the other rhythms when it sets or ends that of the reviews', () => {
    const observe = { every_days: 1, at: '02:00', time_zone: 'UTC' };
    const review = { every_weeks: 4, at: '03:00', time_zone: 'UTC' };
    const from: Repository = {
      ...newRepository('main', 'alice'),
      rhythms: { observe, 'project-review': review },
    };
    const draft = repositoryDraft(from);
    expect(repositoryChanges(from, draft)).toEqual({});
    const changed = repositoryChanges(from, { ...draft, reviewEvery: '2' });
    expect(withChanges(from, changed).rhythms).toEqual({
      observe,
      'project-review': { ...review, every_weeks: 2 },
    });
    const ended = repositoryChanges(from, { ...draft, reviewEvery: '' });
    expect(withChanges(from, ended).rhythms).toEqual({ observe });
    const only = { ...from, rhythms: { 'project-review': review } };
    expect(withChanges(only, ended).rhythms).toBeNull();
    expect(withChanges(from, { base: 'next' }).rhythms).toEqual(from.rhythms);
  });

  it('finds the field of a refusal', () => {
    expect(repositoryField('repos[0].base: is required')).toBe('base');
    expect(repositoryField('repository a/b: there is no user "x"; add it')).toBe('user');
    expect(repositoryField('repos[1].plan_label: is empty')).toBe('plan_label');
    expect(repositoryField('repos[0].refine_label: "ready" is the accept label')).toBe(
      'refine_label',
    );
    expect(repositoryField('repository a/b.refine_at: "07:00" names no time zone')).toBe(
      'refine_at',
    );
    expect(repositoryField('repos[0].refine_limit: 51 is not between 1 and 50')).toBe(
      'refine_limit',
    );
    expect(repositoryField('repos[0].review_proposals_limit: 0 is not between 1 and 50')).toBe(
      'review_proposals_limit',
    );
    expect(repositoryField('repos[0].open_items_limit: 101 is not between 0 and 100')).toBe(
      'open_items_limit',
    );
    expect(repositoryField('repos[0]: the accept label "x" is also a skip label')).toBe('');
  });
});

describe('SettingsPage, the slots of a worker', () => {
  const schedule = {
    time_zone: 'Europe/Berlin',
    schedule: [{ days: ['tue'], from: '08:00', to: '18:00', slots: 1 }],
  };
  const set = (value = schedule): ReadSetting => ({
    name: 'schedule',
    user: 'alice',
    worker: 'mac',
    revision: 1,
    value,
    by: 'alice',
    at: '2026-12-22T09:00:00Z',
  });
  const byHand = {
    ...worker('alice', 'mac'),
    used: 1,
    free: 0,
    limit: 0,
    limit_until: '2026-12-22T12:00:00Z',
    slots_by: 'by_hand' as const,
    slots_until: '2026-12-22T12:00:00Z',
  };
  const limit = () => form('Limit of alice / mac');
  const input = (name: string) => field(name, limit());
  const shown = () => text(main());
  const at = (time: string) => exact(Date.parse(time));
  const workers = (...list: ReadWorker[]) => {
    dispatcher.snapshot = state(10, { workers: list });
  };

  beforeEach(() => {
    // The browser is in the zone of the schedule, so no time names a zone.
    vi.stubEnv('TZ', schedule.time_zone);
    fakeBrowser();
    dispatcher = new Dispatcher();
    dispatcher.me = { user: 'alice', roles: ['operator'] };
    dispatcher.settings = [set()];
    workers(worker('alice', 'mac'));
  });

  afterEach(() => {
    tearDown();
    vi.unstubAllEnvs();
  });

  it.each([
    ['the maximum', {}, ['May use now: 2 slots', 'Decided by: the maximum']],
    [
      'the schedule',
      { limit: 1, slots_by: 'schedule' as const },
      ['May use now: 1 slot', 'Decided by: the schedule'],
    ],
    [
      'a limit by hand',
      byHand,
      ['May use now: 0 slots', 'In use: 1 slot', 'Decided by: a limit set by hand, until'],
    ],
  ])('shows the slots and that %s decides', async (_, more, lines) => {
    workers({ ...worker('alice', 'mac'), slots_by: 'maximum', ...more });
    await render(mac);

    expect(shown()).toContain('Maximum: 2 slots');
    for (const line of lines) {
      expect(shown()).toContain(line);
    }
  });

  it('sets a limit without an end, after showing old and new value', async () => {
    await render(mac);
    dispatcher.states.push(Dispatcher.answer(state(11, { workers: [byHand] }), 200));
    await type(input('slots'), '0');
    await press('Set limit', limit());

    expect(values('old')).toEqual(['No limit by hand']);
    expect(values('new')).toEqual(['0 slots, without an end']);
    expect(posts()).toEqual([]);
    await press('Change', dialog()!);

    expect(posts()).toEqual([{ user: 'alice', worker: 'mac', slots: 0 }]);
    expect(shown()).toContain('The limit is set.');
    expect(shown()).toContain('May use now: 0 slots');
    expect(input('slots').value).toBe('');
  });

  it('sets a limit until a time, up to the maximum', async () => {
    await render(mac);
    await type(input('slots'), '2');
    await type(input('until'), '2026-12-23T06:00');
    await press('Set limit', limit());
    await press('Change', dialog()!);

    expect(posts()).toEqual([
      {
        user: 'alice',
        worker: 'mac',
        slots: 2,
        until: new Date('2026-12-23T06:00').toISOString(),
      },
    ]);
  });

  it('removes a limit set by hand, and offers that only then', async () => {
    await render(mac);
    expect(button('Remove limit', limit())).toBeUndefined();

    workers(byHand);
    await settle(15_000);
    expect(look('Remove limit', limit())).toEqual(['danger', 'outlined']);
    await press('Remove limit', limit());
    expect(values('new')).toEqual(['No limit by hand']);
    await press('Cancel', dialog()!);
    expect(posts()).toEqual([]);

    await press('Remove limit', limit());
    expect(look('Remove limit', dialog()!)).toEqual(['danger']);
    await press('Remove limit', dialog()!);
    expect(posts()).toEqual([{ user: 'alice', worker: 'mac', slots: null }]);
    expect(shown()).toContain('The limit is removed.');
  });

  it.each(['', 'two'])('sends no limit of "%s"', async (slots) => {
    await render(mac);
    await type(input('slots'), slots);
    await press('Set limit', limit());

    expect(dialog()).toBeNull();
    expect(input('slots').getAttribute('aria-invalid')).toBe('true');
  });

  it.each([
    ['-1', '0'],
    ['1.5', '2'],
    ['7', '2'],
  ])('holds a limit of "%s" to the bounds and whole numbers: %s', async (typed, held) => {
    await render(mac);
    await type(input('slots'), typed);

    expect(input('slots').value).toBe(held);
  });

  it('does not take a time filled in only in part for no end', async () => {
    await render(mac);
    await type(input('slots'), '1');
    Object.defineProperty(input('until'), 'validity', {
      value: { badInput: true },
    });
    await press('Set limit', limit());

    expect(dialog()).toBeNull();
    expect(input('until').getAttribute('aria-invalid')).toBe('true');
  });

  it.each([
    ['slots', 'store: alice/mac takes at most 2 slots, not 3'],
    ['until', 'store: 2026-12-22T09:00:00Z is not in the future'],
  ])('puts a refusal at the field %s and keeps the input', async (name, message) => {
    await render(mac);
    dispatcher.slots.push(Dispatcher.answer({ error: 'invalid_value', message }, 400));
    await type(input('slots'), '2');
    await press('Set limit', limit());
    await press('Change', dialog()!);

    expect(input(name).getAttribute('aria-invalid')).toBe('true');
    expect(described(input(name))).toContain(message);
    expect(document.activeElement).toBe(input(name));
    expect(input('slots').value).toBe('2');
  });

  it.each([
    [Dispatcher.answer({ error: 'no_right' }, 403), 'You may not limit the slots'],
    [Dispatcher.answer({ error: 'no_worker' }, 404), 'There is no such worker any more.'],
    [Dispatcher.answer({}, 500), 'The dispatcher failed'],
    [new TypeError('offline'), 'No answer came'],
  ])('says what became of a limit that was not taken (%#)', async (answer, said) => {
    await render(mac);
    dispatcher.slots.push(answer);
    await type(input('slots'), '1');
    await press('Set limit', limit());
    await press('Change', dialog()!);

    expect(shown()).toContain(said);
    expect(posts()).toHaveLength(1);
  });

  it('keeps what became of a limit for a page left before the answer', async () => {
    workers(worker('alice', 'mac'), worker('bob', 'server'));
    await render(mac);
    let answer!: (response: Response) => void;
    dispatcher.slots.push(new Promise<Response>((resolve) => (answer = resolve)));
    await type(input('slots'), '1');
    await press('Set limit', limit());
    await press('Change', dialog()!);
    await open(server);
    answer(Dispatcher.answer({ error: 'no_right' }, 403));
    await settle(1);
    expect(shown()).not.toContain('You may not limit');
    await open(mac);

    expect(shown()).toContain('You may not limit the slots');
  });

  it('says that a limit by hand holds beside the schedule, and which number applies', async () => {
    workers(byHand);
    await render(mac);

    expect(shown()).toContain('A limit set by hand holds beside the schedule.');
    expect(shown()).toContain('While both hold, the number set by hand applies');
    expect(shown()).toContain('Now: the limit set by hand applies: 0 slots.');
    expect(shown()).toContain(
      `the limit ends on ${at('2026-12-22T12:00:00Z')}; then the schedule counts again.`,
    );
  });

  it('names the entries, what applies now and what comes next', async () => {
    workers({
      ...worker('alice', 'mac'),
      limit: 1,
      slots_by: 'schedule',
      slots_until: '2026-12-22T17:00:00Z',
    });
    await render(mac);

    expect(shown()).toContain('tue 08:00–18:00: 1 slot');
    expect(shown()).toContain('Now: an entry of the schedule applies: 1 slot.');
    expect(shown()).toContain(
      `Next: on ${at('2026-12-22T17:00:00Z')} the maximum applies again: 2 slots.`,
    );
  });

  it('marks a silent worker with the time of its last heartbeat', async () => {
    workers({ ...worker('alice', 'mac'), last_seen: '2026-12-22T09:00:00Z' });
    await render(mac);

    const state = () => main().querySelector('.heartbeat hx-tag')!;
    expect(state().textContent!.trim()).toBe('Silent');
    expect(state().querySelector('.hx-tag-icon')!.className).toContain('pi-exclamation-triangle');
    expect(shown()).toContain('Last heartbeat 1 h ago');
    expect(main().querySelector('.heartbeat time')!.getAttribute('datetime')).toBe(
      '2026-12-22T09:00:00Z',
    );

    workers({ ...worker('alice', 'mac'), last_seen: '2026-12-22T10:00:10Z' });
    await settle(15_000);
    expect(state().textContent!.trim()).toBe('Live');
  });

  it.each([
    [['operator'], 'alice', true, true],
    [['operator', 'admin'], 'bob', true, true],
    [['admin'], 'bob', 'the operator role is missing; the admin role alone', true],
    [['admin'], 'alice', 'the operator role is missing; the admin role alone', true],
    [['operator'], 'bob', 'the admin role is missing', 'the admin role is missing'],
    [[], 'alice', 'the operator role is missing.', 'neither the operator nor the admin role'],
    [[], 'bob', 'the operator and admin roles are missing', 'neither the operator nor the admin'],
  ])(
    'offers %j on a worker of %s what the roles allow',
    async (roles, user, ofLimit, ofSchedule) => {
      dispatcher.me = { user: 'alice', roles };
      dispatcher.settings = [];
      workers(worker(user, 'mac'));
      await render(`workers/${user}/mac/schedule`);

      if (ofLimit === true) {
        expect(form(`Limit of ${user} / mac`)).not.toBeNull();
      } else {
        expect(form(`Limit of ${user} / mac`)).toBeNull();
        expect(shown()).toContain(ofLimit);
      }
      if (ofSchedule === true) {
        expect(form(`Schedule of ${user} / mac`)).not.toBeNull();
      } else {
        expect(form(`Schedule of ${user} / mac`)).toBeNull();
        expect(shown()).toContain(ofSchedule);
      }
    },
  );
});

describe('what applies now and next', () => {
  const next = (more: Partial<ReadWorker>, entries: ScheduleEntry[] | null, zone = 'UTC') =>
    nowAndNext(
      { ...worker('a', 'b'), ...more },
      entries && { time_zone: zone, schedule: entries },
    ).join(' ');
  const night = { days: ['sun'], from: '22:00', to: '06:00', slots: 5 };

  beforeEach(() => vi.stubEnv('TZ', 'UTC'));
  afterEach(() => vi.unstubAllEnvs());

  it('names both zones where the schedule has another one than the browser', () => {
    const starts = {
      slots_by: 'maximum' as const,
      slots_until: '2026-12-27T21:00:00Z',
    };
    expect(next(starts, [night], 'Europe/Berlin')).toContain(
      'Next: on 12/27/2026, 09:00:00 PM in UTC the entry from 22:00 to 06:00 in Europe/Berlin ' +
        'applies: 2 slots.',
    );
    expect(next({ ...starts, slots_by: 'by_hand', limit: 1 }, [night], 'Europe/Berlin')).toContain(
      'the limit ends on 12/27/2026, 09:00:00 PM in UTC;',
    );
    // One zone under two names needs no name.
    expect(next(starts, [night], 'Etc/UTC')).not.toContain(' in ');
  });

  it('names the entry that starts, never with more than the maximum', () => {
    expect(next({ slots_by: 'maximum', slots_until: '2026-12-27T22:00:00Z' }, [night])).toContain(
      'the entry from 22:00 to 06:00 applies: 2 slots.',
    );
  });

  it('finds the end of an entry on the next day, also from Sunday to Monday', () => {
    expect(
      next({ slots_by: 'schedule', limit: 1, slots_until: '2026-12-28T06:00:00Z' }, [night]),
    ).toContain('the maximum applies again: 2 slots.');
  });

  it('names no number for a change no entry explains or a zone it does not know', () => {
    const until = {
      slots_by: 'maximum' as const,
      slots_until: '2026-12-27T03:00:00Z',
    };
    expect(next(until, [night])).toContain('another number may apply.');
    expect(next(until, [night], 'Mars/Base')).toContain('another number may apply.');
  });

  it('says so when nothing changes by itself', () => {
    expect(next({ slots_by: 'maximum' }, null)).toBe(
      'Now: without a schedule the maximum applies: 2 slots. Next: nothing changes by itself.',
    );
    expect(next({ slots_by: 'by_hand', limit: 1 }, null)).toContain(
      'holds until someone removes it; then the maximum counts again.',
    );
  });
});

describe('the values of the settings', () => {
  it('reads an amount only in one way', () => {
    expect(costValue({ usd: ' 0.5 ', timeZone: 'UTC' })).toEqual({
      value: { usd: 0.5, time_zone: 'UTC' },
    });
    expect('errors' in costValue({ usd: '9'.repeat(400), timeZone: 'UTC' })).toBe(true);
  });

  it('wants a whole number of slots', () => {
    const entry = { days: ['mon'], from: '01:00', to: '02:00', slots: '1.5' };
    expect(scheduleValue({ timeZone: 'UTC', entries: [entry] })).toHaveProperty([
      'errors',
      '0.slots',
    ]);
  });

  it('finds the field of a refusal', () => {
    expect(refusedField('daily_cost_limit.usd: is required')).toBe('usd');
    expect(refusedField('time_zone: is required')).toBe('timeZone');
    expect(refusedField('schedule[1].days: names no day')).toBe('1.days');
    expect(refusedField('schedule[1]: overlaps schedule[0] on mon')).toBe('1.entry');
    expect(refusedField('schedule: names no entry')).toBe('');
  });
});

describe('SettingsPage, the labels', () => {
  const accept = (value: string | null, revision = 1, by = 'bob'): ReadSetting => ({
    name: 'accept_label',
    revision,
    value,
    by,
    at: '2026-12-22T09:00:00Z',
  });
  const skip = (value: string[] | null, revision = 1): ReadSetting => ({
    name: 'skip_labels',
    revision,
    value,
    by: 'bob',
    at: '2026-12-22T09:00:00Z',
  });
  const repository = (repo: string, label: string | null): ReadSetting => ({
    name: 'repository',
    repo,
    revision: 1,
    value: { ...newRepository('main', 'alice'), accept_label: label },
  });
  const acceptForm = () => form('Accept label of the instance');
  const skipForm = () => form('Skip labels of the instance');
  const input = (name: 'accept_label' | 'skip_labels') =>
    field(name, name === 'accept_label' ? acceptForm() : skipForm());
  const none = () => skipForm().querySelector<HTMLInputElement>('input[name="no-skip"]')!;
  const toggleNone = async () => {
    none().click();
    await settle();
  };
  /** The button of `hx-field` that sets a value back. */
  const reset = async (input: HTMLInputElement) => {
    button('Reset', input.closest('hx-field')!).click();
    await settle();
  };
  const submitAccept = () => press('Change accept label');
  const submitSkip = () => press('Change skip labels');
  const notes = () => [...dialog()!.querySelectorAll('.follows')].map((e) => text(e));

  beforeEach(() => {
    fakeBrowser();
    dispatcher = new Dispatcher();
    dispatcher.me = { user: 'alice', roles: ['admin'] };
    dispatcher.settings = [];
  });

  afterEach(tearDown);

  it('is a page of General that the search finds', async () => {
    await render('labels');

    expect(crumb()).toBe('General › Labels');
    await search('skip');
    expect(tree()).toEqual(['General', 'Labels']);
  });

  it('sets and removes the accept label, from the defaults that were never set', async () => {
    await render('labels');
    expect(text(main())).toContain('The default: ready');
    expect(text(main())).toContain('Never changed.');
    expect(described(input('accept_label'))).toContain('In force: ready (default)');

    await type(input('accept_label'), ' go ');
    expect(described(input('accept_label'))).toContain('Overridden, instead of ready (default)');
    await submitAccept();
    expect(values('old')).toEqual(['The default: ready']);
    expect(values('new')).toEqual(['go']);
    await press('Change', dialog()!);
    expect(posts()).toEqual([{ name: 'accept_label', revision: 0, value: 'go' }]);
    expect(text(main())).toContain('Saved. It holds at once.');
    expect(input('accept_label').value).toBe('go');

    await reset(input('accept_label'));
    await submitAccept();
    await press('Change', dialog()!);
    expect(posts()[1]).toEqual({
      name: 'accept_label',
      revision: 1,
      value: null,
    });
  });

  it('tells no skip label from the default', async () => {
    dispatcher.settings = [skip([])];
    await render('labels');
    expect(text(main())).toContain('No skip label');
    expect(none().checked).toBe(true);

    await toggleNone();
    expect(described(input('skip_labels'))).toContain(
      'In force: interactive, needs-decision, needs-refinement (default)',
    );
    await submitSkip();
    expect(values('old')).toEqual(['No skip label']);
    expect(values('new')).toEqual(['The default: interactive, needs-decision, needs-refinement']);
    await press('Change', dialog()!);
    expect(none().checked).toBe(false);

    await toggleNone();
    await submitSkip();
    await press('Change', dialog()!);
    await toggleNone();
    await type(input('skip_labels'), ' a, ,b ');
    expect(entries(input('skip_labels'))).toEqual(['a', 'b']);
    await submitSkip();
    await press('Change', dialog()!);
    await reset(input('skip_labels'));
    await submitSkip();
    await press('Change', dialog()!);
    expect(posts().map((p) => p.value)).toEqual([null, [], ['a', 'b'], null]);
  });

  it('asks before a new version drops an entry that left its field', async () => {
    dispatcher.settings = [skip(null)];
    dispatcher.snapshot = { ...dispatcher.snapshot, dispatcher_version: '1.0.0' };
    await render('labels');
    const assign = vi.spyOn(TestBed.inject(BROWSER), 'assign');
    await type(input('skip_labels'), 'later');
    expect(input('skip_labels').value).toBe('');

    dispatcher.snapshot = { ...dispatcher.snapshot, dispatcher_version: '1.1.0' };
    await TestBed.inject(Follower).reread();
    await settle();
    expect(assign).not.toHaveBeenCalled();
    expect(text(element.querySelector('app-new-version')!)).toContain('version 1.1.0 now');
  });

  it('asks nothing for what is already set, and takes a blank label as the default', async () => {
    dispatcher.settings = [accept('go')];
    await render('labels');

    await submitAccept();
    expect(described(input('accept_label'))).toContain('Nothing is changed yet.');
    await submitSkip();
    expect(described(input('skip_labels'))).toContain('Nothing is changed yet.');
    expect(dialog()).toBeNull();
    await type(input('accept_label'), '  ');
    await submitAccept();
    expect(values('new')).toEqual(['The default: ready']);
  });

  it('says what a new accept label does, and names the repositories that keep their own', async () => {
    dispatcher.settings = [
      repository('acme/shop', null),
      repository('acme/web', 'web-go'),
      repository('acme/api', 'api-go'),
    ];
    await render('labels');
    await type(input('accept_label'), 'go');
    await submitAccept();

    expect(notes()).toEqual([
      'Open issues without the label go are not accepted any more.',
      'These repositories have a label of their own and stay as they are: ' +
        'acme/api (api-go), acme/web (web-go).',
    ]);
    expect(posts()).toEqual([]);
  });

  it('warns about the default too, and not when the label stays the same', async () => {
    dispatcher.settings = [accept('go')];
    await render('labels');
    await reset(input('accept_label'));
    await submitAccept();
    expect(notes()).toEqual(['Open issues without the label ready are not accepted any more.']);
    await press('Cancel', dialog()!);

    await type(input('accept_label'), 'GO');
    await submitAccept();
    expect(notes()).toEqual([]);
  });

  it.each(['operator', 'none'])('shows no form to a person with the role %s', async (role) => {
    dispatcher.me = { user: 'alice', roles: role === 'none' ? [] : [role] };
    await render('labels');

    expect(controls()).toBeNull();
    expect(text(main())).toContain('only an admin changes them');
    expect(text(main())).toContain('agent:handover');
  });

  it('lists the labels with a fixed name, and says the ready mark is needed', async () => {
    await render('labels');

    expect([...main().querySelectorAll('dt')].map((e) => text(e))).toEqual(
      expect.arrayContaining(['agent:handover', 'partition:proposal', 'partition:plan']),
    );
    expect([...main().querySelectorAll('dd')].every((e) => text(e).endsWith('.'))).toBe(true);
    expect(main().querySelector('dl')!.querySelector('input, button')).toBeNull();
    expect(text(main())).toContain(
      'Whatever the accept label is, an issue also needs the ready mark',
    );
  });

  it('shows a refusal of the dispatcher at the field of its label', async () => {
    await render('labels');
    dispatcher.changes.push(
      answered(
        {
          error: 'invalid_value',
          message: 'repository acme/shop: the accept label "ready" is also a skip label',
        },
        400,
      ),
    );
    await type(input('skip_labels'), 'ready');
    await submitSkip();
    await press('Change', dialog()!);

    expect(input('skip_labels').getAttribute('aria-invalid')).toBe('true');
    expect(described(input('skip_labels'))).toContain('is also a skip label');
    expect(entries(input('skip_labels'))).toEqual(['ready']);
    expect(input('accept_label').getAttribute('aria-invalid')).not.toBe('true');
  });

  it('asks again when someone else changed the label meanwhile', async () => {
    await render('labels');
    dispatcher.changes.push(
      answered({ error: 'changed_since', setting: accept('theirs', 1, 'carol') }, 409),
    );
    await type(input('accept_label'), 'mine');
    await submitAccept();
    await press('Change', dialog()!);

    expect(text(dialog()!)).toContain('carol changed this setting meanwhile.');
    expect(values('old')).toEqual(['theirs']);
    expect(values('new')).toEqual(['mine']);
    await press('Change', dialog()!);
    expect(posts()[1]).toEqual({
      name: 'accept_label',
      revision: 1,
      value: 'mine',
    });
  });

  it('says that the label changed while a person was typing', async () => {
    await render('labels');
    await type(input('accept_label'), 'mine');
    dispatcher.settings = [accept('theirs')];
    dispatcher.snapshot = state(11);
    await settle(15_000);

    expect(text(acceptForm())).toContain('The setting changed while you were typing.');
    expect(input('accept_label').value).toBe('mine');
  });
});

describe('SettingsPage, adding and removing workers', () => {
  beforeEach(() => {
    fakeBrowser();
    dispatcher = new Dispatcher();
    dispatcher.me = { user: 'alice', roles: ['admin'] };
    dispatcher.snapshot = state(10, {
      workers: [worker('alice', 'mac'), worker('bob', 'server')],
    });
  });

  afterEach(tearDown);

  const addForm = () => form('Add a worker');
  const workers = () => element.querySelector('app-workers')!;
  const dialogText = () => text(dialog()!);

  async function addWorker(name: string): Promise<void> {
    await open('workers');
    await press('Add worker', main());
    await type(field('worker', addForm()), name);
    await press('Add worker', addForm());
  }

  it.each(['operator', 'no role'])('offers nothing of it to %s', async (role) => {
    dispatcher.me = {
      user: 'alice',
      roles: role === 'operator' ? ['operator'] : [],
    };

    await render(mac);

    expect(tree()).not.toContain('Add a worker');
    expect(text()).not.toContain('Remove worker');
    expect(text()).not.toContain('New token');
  });

  it('says that the worker is started on its machine', async () => {
    await render('workers');

    expect(text(main())).toContain('partition starts no process there');
    await open(mac);
    expect(text(main())).toContain('partition starts and stops no process there');
  });

  it('asks for the user and the name, and shows the token and the steps once', async () => {
    await render('workers');
    const kept = () => JSON.stringify([{ ...localStorage }, { ...sessionStorage }, location.href]);

    await press('Add worker', main());
    expect(field('user', addForm()).value).toBe('alice');
    await press('Add worker', addForm());
    expect(text(addForm())).toContain('Name the worker.');
    expect(posts()).toEqual([]);
    // After the first submit, leaving a field says again what is missing.
    await type(field('worker', addForm()), 'x');
    await type(field('worker', addForm()), '');
    field('worker', addForm()).dispatchEvent(new FocusEvent('focusout', { bubbles: true }));
    await settle();
    expect(field('worker', addForm()).getAttribute('aria-invalid')).toBe('true');
    await type(field('worker', addForm()), ' laptop ');
    await press('Add worker', addForm());

    expect(posts()).toEqual([{ action: 'add', user: 'alice', worker: 'laptop' }]);
    expect(dialog()!.querySelector('pre.token')!.textContent).toBe('ptn_token-of-laptop');
    expect(dialog()!.querySelector('pre.command')!.textContent).toBe(
      'partition worker --token-file laptop.token',
    );
    expect(dialog()!.querySelector('pre.config')!.textContent).toContain(
      'dispatcher_fingerprint: sha256:00ff',
    );
    expect(dialogText()).toContain('(umask 077; cat > laptop.token)');
    expect(dialogText()).toContain('shown only now');
    expect(dialogText()).toContain('partition starts no process there');
    expect(kept()).not.toContain('ptn_');
    expect(TestBed.inject(Location).path()).toBe('/settings/workers');

    // Escape does not lose it; Done does, and it is nowhere then.
    dialog()!.dispatchEvent(new KeyboardEvent('keydown', { key: 'Escape', bubbles: true }));
    await settle(1);
    expect(dialogText()).toContain('ptn_token-of-laptop');
    await press('Done', dialog()!);
    expect(document.body.textContent).not.toContain('ptn_');
    expect(kept()).not.toContain('ptn_');
  });

  it.each([
    ['worker_exists', 409, 'alice / mac is a worker already.'],
    ['no_user', 404, 'There is no user alice.'],
    ['no_listener', 404, 'no token was made'],
  ])('says a refusal of an addition in the form: %s', async (error, status, said) => {
    dispatcher.workerChanges.push(answered({ error }, status));
    await render('workers');

    await addWorker('mac');

    expect(text(addForm())).toContain(said);
    expect(document.body.textContent).not.toContain('ptn_');
  });

  it('offers a new token when the answer with one is lost', async () => {
    dispatcher.workerChanges.push(new Error('connection reset'));
    await render('workers');

    await addWorker('laptop');

    expect(text(addForm())).toContain('A token cannot be read again');
    expect(text(addForm())).toContain('make a new one on its page');
  });

  it('asks before a new token, and says that the running worker ends', async () => {
    await render(mac);

    await press('New token', main());
    expect(dialogText()).toContain('The running worker ends at its next request');
    await press('Cancel', dialog()!);
    expect(posts()).toEqual([]);
    await press('New token', main());
    await press('Make a new token', dialog()!);

    expect(posts()).toEqual([{ action: 'new_token', user: 'alice', worker: 'mac' }]);
    expect(dialog()!.querySelector('pre.token')!.textContent).toBe('ptn_token-of-mac');
  });

  it('names the running sessions of a worker that is not removed', async () => {
    dispatcher.workerChanges.push(
      answered(
        {
          error: 'running_sessions',
          sessions: [
            { repo: 'acme/shop', number: 42, kind: 'issue', role: 'writer' },
            { repo: 'acme/shop', number: 3, kind: 'release', role: 'reviewer' },
          ],
        },
        409,
      ),
    );
    await render(mac);

    await press('Remove worker', main());
    await press('Remove worker', dialog()!);

    expect(text(workers())).toContain(
      'alice / mac was not removed: it runs writer of acme/shop#42, reviewer of acme/shop#3 (release).',
    );
    expect(crumb()).toContain('alice / mac');
  });

  it('takes a removed worker and its schedule out of the list', async () => {
    dispatcher.settings = [
      {
        name: 'schedule',
        user: 'alice',
        worker: 'mac',
        revision: 2,
        value: { time_zone: 'UTC', schedule: [] },
        by: 'alice',
        at: '2026-12-22T09:00:00Z',
      },
    ];
    await render(mac);

    await press('Remove worker', main());
    expect(dialogText()).toContain('History and figures stay.');
    // What the dispatcher holds after the removal.
    dispatcher.settings = [];
    dispatcher.snapshot = state(11, { workers: [worker('bob', 'server')] });
    expect(look('Remove worker', dialog()!)).toEqual(['danger']);
    await press('Remove worker', dialog()!);
    await settle(2000);

    expect(posts()).toEqual([{ action: 'remove', user: 'alice', worker: 'mac' }]);
    expect(tree()).not.toContain('alice / mac');
    expect(tree()).toContain('bob / server');
    expect(text(workers())).toContain('Removed alice / mac.');
    expect(TestBed.inject(Location).path()).toBe('/settings/workers');
  });
});

describe('the settings of the workers', () => {
  const mine = 'Settings of alice / mac';
  const all = 'Defaults of all workers';
  const settingsForm = () => form(mine);
  const following = (more: Partial<ReadWorker> = {}): ReadWorker => ({
    ...worker('alice', 'mac'),
    version: '1.2.3',
    last_seen: '2026-12-22T09:59:30Z',
    follows_settings: true,
    settings_revision: 5,
    settings_current: true,
    ...more,
  });
  const setting = (
    name: 'worker' | 'worker_defaults',
    value: object | null,
    revision = 4,
  ): ReadSetting => ({
    name,
    ...(name === 'worker' ? { user: 'alice', worker: 'mac' } : {}),
    revision,
    value,
  });
  /** The field of a label, with its hint and what stands beside it. */
  const row = (label: string, of: ParentNode = main()) =>
    [...of.querySelectorAll('app-worker-settings hx-field')].find(
      (f) => text(f.querySelector('.hx-field-label')!) === label,
    )!;
  const input = (name: string, of: Element = settingsForm()) =>
    of.querySelector<HTMLInputElement>(
      `input[name="${name}"], textarea[name="${name}"], [name="${name}"] input`,
    )!;
  const notes = () => [...dialog()!.querySelectorAll('.follows')].map((e) => text(e));
  const start = async (path = mac, more: Partial<ReadWorker> = {}) => {
    dispatcher.snapshot = state(10, {
      workers: [following(more), { ...worker('bob', 'server'), used: 1 }],
    });
    await render(path);
  };

  beforeEach(() => {
    fakeBrowser();
    dispatcher = new Dispatcher();
    dispatcher.me = { user: 'alice', roles: ['admin'] };
    dispatcher.settings = [
      setting('worker_defaults', { time_limit: '1h' }),
      setting('worker', { slots: 3, shares: [{ repo: 'acme/shop', slots: 2 }] }),
    ];
  });

  afterEach(tearDown);

  it('has a table of the workers and the defaults on All workers', async () => {
    await start('all-workers');

    expect(crumb()).toBe('Workers › All workers');
    const cells = [...main().querySelectorAll('app-worker-table tbody tr')].map((tr) =>
      [...tr.children].map((c) => text(c)),
    );
    expect(cells.map((c) => c.slice(0, 4))).toEqual([
      ['alice / mac', 'Version1.2.3', 'Slots2 slots', 'StateLive idle'],
      ['bob / server', 'Versionunknown', 'Slots2 slots', 'StateSilent'],
    ]);
    const tags = [...main().querySelectorAll('app-worker-table tbody hx-tag')];
    expect(tags.map((t) => t.querySelector('.hx-tag-icon')!.className)).toEqual([
      expect.stringContaining('pi-circle-fill'),
      expect.stringContaining('pi-exclamation-triangle'),
    ]);
    expect(cells[0][4]).toContain('30 s ago');
    expect(cells[1][4]).toBe('Last heartbeat never');
    expect(input('time_limit', form(all)).value).toBe('1h');
    expect(text(row('Time limit'))).toContain('Default for all workers: 1h');
    expect(text(row('Grace time'))).toContain('In force: 10m, built in');
    expect(row('Shares')).toBeDefined();
  });

  it('shows each setting of a worker with where it comes from', async () => {
    await start();

    for (const label of [
      'Maximum of the slots',
      'Shares',
      'Time limit',
      'Grace time',
    ]) {
      expect(row(label), label).toBeDefined();
    }
    expect(input('shares').value).toBe('acme/shop 2');
    expect(text(row('Shares'))).toContain(', own value of the worker');
    expect(text(row('Maximum of the slots'))).toContain(', own value of the worker');
    expect(text(row('Time limit'))).toContain('In force: 1h, from the defaults for all workers');
    expect(text(row('Grace time'))).toContain(
      'In force: 10m, built in, unless worker.yaml still sets it',
    );
    expect(button('Reset', row('Time limit'))).toBeUndefined();
  });

  it('does not call a refused value in force', async () => {
    await start(mac, {
      slots: 2,
      refused_settings: [
        { key: 'slots', reason: 'above max_slots of worker.yaml' },
        { key: 'shares', reason: 'their sum is above the slots' },
      ],
    });

    expect(text(row('Maximum of the slots'))).toContain(
      'Set, but not in force: 3, own value of the worker',
    );
    expect(text(row('Shares'))).toContain(
      'Set, but not in force: acme/shop 2, own value of the worker',
    );
    expect(text(row('Time limit'))).toContain('In force: 1h, from the defaults for all workers');
  });

  it('calls nothing of the dispatcher in force for a worker that does not follow it', async () => {
    await start(mac, { follows_settings: false });

    expect(text(row('Maximum of the slots'))).toContain('Set, but not in force: 3');
    expect(text(row('Maximum of the slots'))).toContain('In force: 2 slots, from worker.yaml');
    expect(text(row('Time limit'))).toContain(
      'Set, but not in force: 1h, from the defaults for all workers',
    );
    expect(text(row('Grace time'))).toContain('In force: what its worker.yaml says');
    expect(text(main())).not.toMatch(/In force: (3|1h)/);
  });

  it.each<[string, string[], Partial<ReadWorker>, string]>([
    ['by nobody', ['admin'], {}, 'In force: 2 slots, built in, unless worker.yaml still sets it'],
    [
      'of a worker that does not follow settings',
      ['operator'],
      { follows_settings: false },
      'In force: 2 slots, from worker.yaml',
    ],
    [
      'of earlier settings',
      ['admin'],
      { settings_current: false },
      'In force: 2 slots, until the worker applies the latest settings',
    ],
    [
      'to an operator, who is not shown the defaults',
      ['operator'],
      {},
      'In force: 2 slots, from the defaults for all workers or built in',
    ],
    [
      'to an operator, after a refused default',
      ['operator'],
      { refused_settings: [{ key: 'slots', reason: 'above max_slots of worker.yaml' }] },
      'In force: 2 slots, as before the value the worker refused',
    ],
  ])('names the slots in force where none are set: %s', async (_, roles, more, hint) => {
    dispatcher.me = { user: 'alice', roles };
    dispatcher.settings = [
      ...(roles.includes('admin') ? [setting('worker_defaults', { time_limit: '1h' })] : []),
      setting('worker', { grace: '5m' }),
    ];
    await start(mac, { slots: 2, ...more });

    expect(input('slots').value).toBe('');
    expect(text(row('Maximum of the slots'))).toContain(hint);
  });

  it('sets a value back with Reset, which is sent as not set', async () => {
    await start();
    await type(input('grace'), '5m');
    await press('Reset', row('Maximum of the slots'));
    await press('Change settings');
    expect(values('new')).toEqual(['Shares: acme/shop 2', 'Grace time: 5m']);
    await press('Change', dialog()!);

    expect(posts()).toEqual([
      {
        name: 'worker',
        user: 'alice',
        worker: 'mac',
        revision: 4,
        value: { shares: [{ repo: 'acme/shop', slots: 2 }], grace: '5m' },
      },
    ]);
    expect(input('slots').value).toBe('');
    expect(input('grace').value).toBe('5m');
    // The person's own save does not make the form stale.
    expect(text(settingsForm())).not.toContain('changed while you were typing');
    await press('Reset', row('Shares'));
    await press('Reset', row('Grace time'));
    await press('Change settings');
    await press('Change', dialog()!);
    expect(posts()[1].value).toBeNull();
  });

  it('sets the lending back with Reset', async () => {
    dispatcher.settings = [setting('worker', { lend: false })];
    await start();

    await press('Reset', row('Lending'));
    expect(text(row('Lending'))).toContain('Without a value of its own');
    await press('Change settings', settingsForm());
    await press('Change', dialog()!);

    expect(posts()[0].value).toBeNull();
  });

  it('sends what was typed with their types, and nothing when nothing changed', async () => {
    await start();
    await press('Change settings', settingsForm());
    expect(text(settingsForm())).toContain('Nothing is changed yet.');

    // The number input holds its lower bound.
    await type(input('slots'), '0');
    expect(input('slots').value).toBe('1');
    await type(input('slots'), '4');
    await type(input('shares'), 'acme/shop 2\nacme/app 1');
    button('Off', row('Lending')).click();
    await settle();
    await press('Change settings', settingsForm());
    await press('Change', dialog()!);

    expect(posts().map((p) => p.value)).toEqual([
      {
        slots: 4,
        shares: [
          { repo: 'acme/shop', slots: 2 },
          { repo: 'acme/app', slots: 1 },
        ],
        lend: false,
      },
    ]);
  });

  it('shows what the worker applies while it differs, and why it refused a setting', async () => {
    await start(mac, {
      slots: 2,
      refused_settings: [{ key: 'shares', reason: 'their sum is above the slots' }],
    });

    expect(text(row('Maximum of the slots'))).toContain('The worker applies: 2 slots');
    expect(text(row('Shares'))).toContain(
      'The worker refused it: their sum is above the slots. It keeps the value before.',
    );
    expect(text(row('Shares'))).not.toContain('Not applied yet');
    expect(text(row('Grace time'))).not.toContain('applied');
  });

  it('shows the registered slots beside the reason it refused the number set', async () => {
    await start(mac, {
      slots: 2,
      refused_settings: [{ key: 'slots', reason: 'above max_slots of worker.yaml' }],
    });

    const slots = text(row('Maximum of the slots'));
    expect(slots).toContain('The worker refused it: above max_slots of worker.yaml.');
    expect(slots).toContain('The worker applies: 2 slots');
  });

  it('says that a refusal is of earlier settings while the latest are not applied', async () => {
    await start(mac, {
      slots: 2,
      settings_current: false,
      refused_settings: [
        { key: 'shares', reason: 'their sum is above the slots' },
        { key: 'grace', reason: 'not a duration' },
      ],
    });

    expect(text(main())).toContain('has not applied the latest settings');
    expect(text(row('Maximum of the slots'))).toContain('The worker applies: 2 slots');
    expect(text(row('Time limit'))).toContain('Not applied yet');
    const shares = text(row('Shares'));
    expect(shares).toContain(
      'The worker refused a value of earlier settings: their sum is above the slots.',
    );
    expect(shares).toContain('Not applied yet');
    expect(shares).not.toContain('refused it');
    // Also for a refused value that was removed since.
    expect(text(row('Grace time'))).toContain('earlier settings: not a duration.');
    expect(text(row('Grace time'))).toContain('Not applied yet');
  });

  it('shows nothing beside a setting the worker applies', async () => {
    await start(mac, { slots: 3 });

    expect(main().querySelector('app-worker-settings .applied')).toBeNull();
    expect(text(main())).not.toContain('not applied');
  });

  it('names the workers a default holds for before it is saved', async () => {
    await start('all-workers');
    await type(input('grace', form(all)), '5m');
    await type(input('slots', form(all)), '2');
    await press('Change defaults', form(all));

    expect(notes()).toEqual([
      'Maximum of the slots: the change holds for bob / server.',
      'Grace time: the change holds for alice / mac, bob / server.',
    ]);
    await press('Change', dialog()!);
    expect(posts()).toEqual([
      {
        name: 'worker_defaults',
        revision: 4,
        value: {
          time_limit: '1h',
          grace: '5m',
          slots: 2,
        },
      },
    ]);
  });

  it('names the keys of worker.yaml with a link, on both pages', async () => {
    await start();

    for (const path of [mac, 'all-workers']) {
      await open(path);
      const keys = main().querySelector('app-worker-file-keys')!;
      for (const key of ['name', 'tags', 'repositories', 'worktree_dir', 'harnesses', 'inherit']) {
        expect(text(keys)).toContain(key);
      }
      expect(keys.querySelector('a')).toBeNull();
      TestBed.inject(Docs).set('https://docs.example/p');
      await vi.waitFor(() =>
        expect(keys.querySelector('a')?.href).toBe('https://docs.example/p/worker#configuration'),
      );
      TestBed.inject(Docs).set('');
    }
  });

  it('is read-only for another worker of an operator, without the defaults', async () => {
    dispatcher.me = { user: 'bob', roles: ['operator'] };
    dispatcher.settings = [setting('worker', { slots: 3 })];
    await start();

    const settings = main().querySelector('app-worker-settings')!;
    expect(settings.querySelector('form, input, textarea, button')).toBeNull();
    expect(text(settings)).toContain('the admin role is missing');
    expect(text(row('Maximum of the slots'))).toContain('3');
    await open('all-workers');
    expect(main().querySelector('app-worker-settings')).toBeNull();
    expect(text(main())).toContain('only an admin changes them');
  });

  it('puts a refusal of the dispatcher at its field and keeps the input', async () => {
    await start();
    const message = 'time_limit: "soon" is not a positive duration such as 30s';
    dispatcher.changes.push(answered({ error: 'invalid_value', message }, 400));
    await type(input('time_limit'), 'soon');
    await press('Change settings', settingsForm());
    await press('Change', dialog()!);

    expect(input('time_limit').value).toBe('soon');
    expect(described(input('time_limit'))).toContain(message);
  });

  it('asks again over the value of someone else, keeping their other keys', async () => {
    await start();
    dispatcher.changes.push(
      answered(
        {
          error: 'conflict',
          setting: { ...setting('worker', { grace: '1m' }, 9), by: 'carol' },
        },
        409,
      ),
    );
    await type(input('slots'), '5');
    await press('Change settings', settingsForm());
    await press('Change', dialog()!);

    expect(text(dialog()!)).toContain('carol changed this setting meanwhile');
    await press('Change', dialog()!);
    expect(posts()[1]).toMatchObject({
      revision: 9,
      value: { grace: '1m', slots: 5 },
    });
  });
});

describe('the names of the labels in force', () => {
  const repository = (accept: string | null, plan: string | null, ended?: boolean) => ({
    ...newRepository('main', 'alice'),
    accept_label: accept,
    plan_label: plan,
    old_labels_ended: ended,
  });

  it('counts the old name until the changeover ends, and only for a renamed label', () => {
    expect(inForce('Agent:Auto')).toBe('partition:auto or agent:auto');
    expect(inForce('partition:plan')).toBe('partition:plan or agent:plan');
    expect(inForce('agent:auto', true)).toBe('partition:auto');
    expect(inForce('ready')).toBe('ready');
    expect(inForce('agent:handover')).toBe('agent:handover');
  });

  it('shows them for a repository', () => {
    expect(ownLabels(repository('agent:auto', 'partition:plan'))).toEqual([
      'Accept partition:auto or agent:auto',
      'Plan partition:plan or agent:plan',
    ]);
    expect(ownLabels(repository('agent:auto', 'agent:plan', true))).toEqual([
      'Accept partition:auto',
      'Plan partition:plan',
    ]);
    expect(describeRepository(repository('agent:auto', null, true))).toContain(
      'The old label names agent:<action> no longer count',
    );
    expect(describeRepository(repository('agent:auto', null))).toContain(
      'Accept label partition:auto or agent:auto',
    );
  });

  it('shows them for the labels of the instance', () => {
    expect(describeLabels('accept_label', 'agent:auto')).toEqual(['partition:auto or agent:auto']);
    expect(acceptNotes([], 'agent:auto', 'partition:auto')).toEqual([]);
    expect(acceptNotes([], null, 'agent:auto')[0]).toContain('partition:auto or agent:auto');
  });
});

describe('the page of the prompts', () => {
  const stored = 'Stored {item}\nsecond';
  const prompt = (): ReadPrompt => ({
    role: 'implement',
    placeholders: ['{item}'],
    source: 'stored',
    texts: [{ source: 'stored', text: stored }],
    otherwise: [{ source: 'default', text: 'Default {item}' }],
    revision: 7,
    by: 'bob',
    at: '2026-12-22T09:00:00Z',
    versions: [
      { version: 7, text: stored, by: 'bob', at: '2026-12-22T09:00:00Z' },
      {
        version: 3,
        text: 'Former {item}',
        by: 'alice',
        at: '2026-12-21T09:00:00Z',
      },
    ],
  });
  const area = () => main().querySelector<HTMLTextAreaElement>('textarea[name="prompt"]')!;
  const open_ = async (mayChange: boolean) => {
    dispatcher.prompts = {
      ...dispatcher.prompts,
      may_change: mayChange,
      prompts: [prompt()],
    };
    await render('prompts');
    await press('implement', main());
  };

  beforeEach(() => {
    fakeBrowser();
    dispatcher = new Dispatcher();
    dispatcher.me = { user: 'alice', roles: ['admin'] };
    dispatcher.settings = [];
  });

  afterEach(tearDown);

  it('is read-only without the role of its own and names it', async () => {
    await open_(false);

    expect(crumb()).toBe('General › Prompts');
    expect(text(main())).toContain('lacks the role partition-prompt-editor');
    expect(text(main())).toContain('Stored text');
    expect(text(main())).toContain('Version 7 by bob');
    const cells = [...main().querySelectorAll('app-prompt-table tbody td')].map(text);
    expect(cells[0]).toBe('In force Stored text');
    expect(cells[1]).toMatch(/^Last change bob, /);
    expect(main().querySelector('textarea, form')).toBeNull();
    expect(text(main())).not.toContain('Bring back');
  });

  it('saves a text after the person saw what changes', async () => {
    await open_(true);
    area().value = 'New {item}';
    area().dispatchEvent(new Event('input'));
    await settle();
    await press('Save prompt', main());

    expect(posts()).toEqual([]);
    expect(text(dialog()!)).toContain('Added: New {item}');
    expect(text(dialog()!)).toContain('Removed: second');
    await press('Change', dialog()!);
    expect(posts()).toEqual([{ role: 'implement', revision: 7, text: 'New {item}' }]);
    expect(text(main())).toContain('Saved.');
  });

  it('asks before a new version drops a draft whose field was replaced', async () => {
    dispatcher.prompts = {
      ...dispatcher.prompts,
      may_change: true,
      prompts: [prompt(), { ...prompt(), role: 'review' }],
    };
    dispatcher.snapshot = { ...dispatcher.snapshot, dispatcher_version: '1.0.0' };
    // As over a network: the page has nothing of the other role until the answer is there.
    const { fetch } = dispatcher;
    const late: typeof fetch = async (input, init) => {
      const answer = await fetch(input, init);
      if (String(input).includes('/v1/prompts')) {
        await new Promise((done) => setTimeout(done, 30));
      }
      return answer;
    };
    Object.assign(dispatcher, { fetch: late });
    await render('prompts');
    await settle(40);
    const assign = vi.spyOn(TestBed.inject(BROWSER), 'assign');
    const version = async (dispatcher_version: string) => {
      dispatcher.snapshot = { ...dispatcher.snapshot, dispatcher_version };
      await TestBed.inject(Follower).reread();
      await settle(40);
    };
    await press('implement', main());
    await settle(40);
    const typedIn = area();
    typedIn.value = 'New {item}';
    typedIn.dispatchEvent(new Event('input', { bubbles: true }));
    await settle();

    await press('review', main());
    await settle(40);
    expect(typedIn.isConnected).toBe(false);
    await version('1.1.0');
    expect(assign).not.toHaveBeenCalled();
    expect(text(element.querySelector('app-new-version')!)).toContain('version 1.1.0 now');

    await press('implement', main());
    await settle(40);
    expect(area().value).toBe('New {item}');
    await version('1.2.0');
    expect(assign).not.toHaveBeenCalled();

    await press('Save prompt', main());
    await press('Change', dialog()!);
    await settle(40);
    await version('1.3.0');
    expect(assign).toHaveBeenCalledTimes(1);
  });

  it('keeps what was typed and says why a text is refused', async () => {
    await open_(true);
    dispatcher.promptChanges.push(
      answered(
        {
          error: 'invalid_value',
          message: 'the prompt of implement lacks {item}',
        },
        400,
      ),
    );
    area().value = 'no placeholder';
    area().dispatchEvent(new Event('input'));
    await settle();
    await press('Save prompt', main());
    await press('Change', dialog()!);

    expect(text(main())).toContain('lacks {item}');
    expect(area().value).toBe('no placeholder');
  });

  it('shows a stored text against the built-in one and says that this changed since', async () => {
    dispatcher.prompts = { ...dispatcher.prompts, prompts: [prompt()] };
    await render('prompts');
    const show = async (more: Partial<ReadPrompt>) => {
      dispatcher.prompts = {
        ...dispatcher.prompts,
        prompts: [{ ...prompt(), default: 'Built in {item}\nsecond', ...more }],
      };
      await press('implement', main());
      return text(main().querySelector('app-prompt-built-in')!);
    };

    const changed = await show({ default_changed: true });
    expect(changed).toContain('The built-in text changed after this text was stored');
    expect(changed).toContain('Removed: Built in {item}');
    expect(changed).toContain('Added: Stored {item}');
    expect(text(main().querySelector('table')!)).toContain('the built-in text changed since');
    expect(await show({ default_changed: false })).not.toContain('changed');
    expect(await show({})).toContain('not known whether that changed since');
    expect(await show({ default_changed: false, default: stored })).toContain(
      'The stored text is the built-in one.',
    );
    expect(await show({ source: 'default', texts: [], otherwise: undefined })).toBe('');
  });

  it('lists what the flow adds by its name and changes it like a role', async () => {
    const plain = { source: 'default' as const, otherwise: undefined, versions: [], revision: 0 };
    dispatcher.prompts = {
      ...dispatcher.prompts,
      may_change: true,
      prompts: [
        { ...prompt(), role: 'review' },
        {
          ...prompt(),
          ...plain,
          role: 'evidence',
          part: { roles: ['review'], when: 'every session' },
          placeholders: [],
          fields: ['evidence', 'met'],
        },
        {
          ...prompt(),
          ...plain,
          role: 'conflict',
          part: { roles: ['fix'], when: 'only a conflict', replaces: 'fix', yields: true },
        },
      ],
    };
    await render('prompts');
    const [roles, added] = [...main().querySelectorAll('table')].map(text);
    expect(roles).not.toContain('evidence');
    expect(added).toContain('review: every session');
    expect(added).toContain('The text of fix');

    await press('conflict', main());
    expect(text(main())).toContain('Used in place of the prompt of fix: only a conflict.');
    expect(text(main())).toContain('Not used now: fix has a text of its own');

    await press('review', main());
    const texts = main().querySelector('ul[aria-label="Texts the flow adds to this role"]')!;
    expect(text(texts)).toContain('evidence');
    expect(text(texts)).not.toContain('conflict');
    await press('evidence', texts);
    expect(text(main())).toContain('Added to the prompt of review: every session.');
    expect(text(main())).toContain('name these fields of the result');
    area().value = 'Give "evidence" with "met".';
    area().dispatchEvent(new Event('input'));
    await settle();
    await press('Save prompt', main());
    await press('Change', dialog()!);
    expect(posts()).toEqual([
      { role: 'evidence', revision: 0, text: 'Give "evidence" with "met".' },
    ]);
  });

  it('removes the stored text and brings a former version back', async () => {
    await open_(true);
    expect(look('Remove stored prompt', main())).toEqual(['danger', 'outlined']);
    await press('Remove stored prompt', main());
    expect(text(dialog()!)).toContain('Added: Default {item}');
    expect(look('Remove stored prompt', dialog()!)).toEqual(['danger']);
    await press('Remove stored prompt', dialog()!);
    await press('Bring back version 3', main());
    await press('Change', dialog()!);

    expect(posts()).toEqual([
      { role: 'implement', revision: 7, text: null },
      { role: 'implement', revision: 7, text: 'Former {item}' },
    ]);
  });
});

describe('the models of the workers', () => {
  const harnesses = [{ harness: 'claude', efforts: ['low', 'high'] }];
  const models = () => form('Models of alice / mac');
  const start = async (more: Partial<ReadWorker> = {}, path = mac) => {
    dispatcher.snapshot = state(10, {
      workers: [
        {
          ...worker('alice', 'mac'),
          follows_settings: true,
          settings_revision: 5,
          settings_current: true,
          harnesses,
          ...more,
        },
      ],
    });
    await render(path);
  };
  const field = (id: string) => document.getElementById(id)!.closest('hx-field')!;
  const options = async (id: string) => {
    Element.prototype.scrollIntoView ??= () => undefined;
    document.getElementById(id)!.click();
    await settle();
    const all = [...document.querySelectorAll('[role="option"]')].map((o) => text(o));
    document.getElementById(id)!.click();
    await settle();
    return all;
  };

  beforeEach(() => {
    fakeBrowser();
    dispatcher = new Dispatcher();
    dispatcher.me = { user: 'alice', roles: ['admin'] };
    dispatcher.settings = [
      {
        name: 'worker_defaults',
        revision: 4,
        value: { tiers: { claude: { strong: { effort: 'high' } } } },
      },
      { name: 'worker', user: 'alice', worker: 'mac', revision: 4, value: { slots: 3 } },
    ];
  });

  afterEach(tearDown);

  it('offers the efforts the worker named and names what is built in', async () => {
    await start();

    expect(text(field('model-claude-fast'))).toContain('In force: haiku, built in');
    expect(text(field('effort-claude-fast'))).toContain('In force: low, built in');
    expect(await options('effort-claude-standard')).toEqual(['low', 'high']);
    expect(text(models())).toContain('In force: effort high, from the defaults for all workers');
  });

  it('asks before it changes them and keeps the other settings', async () => {
    await start();

    await type(document.getElementById('model-claude-standard') as HTMLInputElement, ' sonnet ');
    await press('Change models', models());

    expect(text(dialog()!)).toContain('claude, tier standard: model sonnet');
    await press('Change', dialog()!);
    expect(posts().map((p) => p.value)).toEqual([
      { slots: 3, tiers: { claude: { standard: { model: 'sonnet' } } } },
    ]);
  });

  const refusal = (reason: string) => ({ key: 'tiers', reason });
  const inForce = 'In force: effort high, from the defaults for all workers';

  it('does not call an effort in force that the worker refused', async () => {
    await start({
      refused_settings: [refusal('claude, tier strong: args of worker.yaml name the effort')],
    });

    expect(text(models())).toContain(
      'Set, but not in force: effort high, from the defaults for all workers',
    );
    expect(text(models())).not.toContain(inForce);
  });

  it('calls a value in force beside a refusal of another tier, harness or field', async () => {
    await start({
      refused_settings: [
        refusal('codex, tier strong: worker.yaml has no such harness'),
        refusal('claude, tier standard: args of worker.yaml name the effort'),
        refusal('claude, tier strong: the model is not in models of worker.yaml'),
      ],
    });

    expect(text(models())).toContain(inForce);
    expect(text(models())).not.toContain('Set, but not in force');
  });

  it('says only that it is set when the worker may have left a refusal out', async () => {
    const other = refusal('codex, tier strong: worker.yaml has no such harness');
    await start({ refused_settings: Array.from({ length: 16 }, () => other) });

    expect(text(models())).toContain('Set: effort high, from the defaults for all workers');
    expect(text(models())).not.toContain(inForce);
  });

  it('says why the worker refused one', async () => {
    await start({ refused_settings: [{ key: 'tiers', reason: 'not in models' }] });

    expect(text(main())).toContain('The worker refused: not in models.');
  });

  it('says that a worker that names no harness takes none', async () => {
    dispatcher.settings = [];
    await start({ harnesses: undefined });

    expect(text(main())).toContain('names no harness whose model and effort the settings change');
    expect(document.getElementById('model-claude-strong')).toBeNull();
  });

  it('marks an own model, and sets it back with Reset', async () => {
    dispatcher.settings = [
      {
        name: 'worker',
        user: 'alice',
        worker: 'mac',
        revision: 4,
        value: { slots: 3, tiers: { claude: { standard: { model: 'opus' } } } },
      },
    ];
    await start();
    expect(text(field('model-claude-standard'))).toContain(
      'Overridden, instead of sonnet (built in',
    );

    await press('Reset', field('model-claude-standard'));
    await press('Change models', models());
    await press('Change', dialog()!);

    expect(posts()[0].value).toEqual({ slots: 3 });
  });

  it('offers no effort for a harness the worker does not name', async () => {
    await start({ harnesses: undefined });

    expect(await options('effort-claude-strong')).toEqual([]);
  });

  it('offers the efforts of every worker for the defaults', async () => {
    await start({}, 'all-workers');

    expect(await options('effort-claude-standard')).toEqual(['low', 'high']);
    expect(text(form('Models of all workers'))).toContain('Default for all workers: high');
  });
});
