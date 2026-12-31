import { chooseRegion } from '../room/region';
import { TestBed } from '@angular/core/testing';
import { Router } from '@angular/router';
import { Dispatcher, event, FakeSession, item, origin, state } from '../../testing/dispatcher';
import { App } from '../app';
import { appConfig } from '../app.config';
import { BROWSER } from '../auth/browser';
import { Session } from '../auth/session';
import { FETCH } from '../data/api';
import { Follower, pollEvery } from '../data/follower';
import type { ReadState } from '../data/read';
import { FOLDS_STORAGE, foldsKey } from '../room/folds';
import { NOTIFICATION, NOTIFY_STORAGE } from './browser-notification';
import { notifyKey } from './notifications';

/** The notifications of a browser; a test sets what it does. */
class FakeNotification {
  static permission: NotificationPermission;
  /** What the person answers when asked. */
  static answer: NotificationPermission;
  static asked: number;
  /** The constructor throws, as in Chrome on Android. */
  static refuses: boolean;
  static shown: FakeNotification[];

  static async requestPermission(): Promise<NotificationPermission> {
    FakeNotification.asked++;
    return (FakeNotification.permission = FakeNotification.answer);
  }

  onclick: (() => void) | null = null;
  closed = false;

  constructor(
    readonly title: string,
    readonly options: NotificationOptions,
  ) {
    if (FakeNotification.refuses) {
      throw new TypeError('Illegal constructor');
    }
    // The probe of the switch is closed at once and tells nothing.
    if (options.tag !== 'partition probe') {
      FakeNotification.shown.push(this);
    }
  }

  close(): void {
    this.closed = true;
  }
}

let dispatcher: Dispatcher;
let element: HTMLElement;
let stored: Map<string, string>;
let visibility: DocumentVisibilityState;
let api: typeof FakeNotification | undefined;

async function settle(ms = 0): Promise<void> {
  await vi.advanceTimersByTimeAsync(ms);
  TestBed.tick();
  await vi.advanceTimersByTimeAsync(0);
}

const storage = {
  getItem: (key: string) => stored.get(key) ?? null,
  setItem: (key: string, value: string) => void stored.set(key, value),
};

async function render(snapshot: ReadState, path = '/'): Promise<void> {
  dispatcher.snapshot = snapshot;
  TestBed.configureTestingModule({
    providers: [
      appConfig.providers,
      { provide: Session, useValue: new FakeSession() },
      { provide: FETCH, useValue: dispatcher.fetch },
      { provide: NOTIFICATION, useValue: api },
      { provide: NOTIFY_STORAGE, useValue: storage },
      { provide: FOLDS_STORAGE, useValue: storage },
      { provide: BROWSER, useValue: { href: () => origin + path, assign: () => undefined } },
    ],
  });
  element = TestBed.createComponent(App).nativeElement as HTMLElement;
  // Focus needs the element in the page.
  document.body.append(element);
  // The code of the page is loaded before the navigation ends.
  await TestBed.inject(Router).navigateByUrl(path);
  await settle(1);
}

const toggle = () => element.querySelector<HTMLInputElement>('input[name="notify"]')!;
const problem = () =>
  element.querySelector('app-notify-problem')!.textContent!.replace(/\s+/g, ' ').trim();

async function switchOn(): Promise<void> {
  toggle().click();
  await settle();
}

let position = 10;
/** The next read of the state answers this; the interval brings it. */
async function read(more: Partial<ReadState>): Promise<void> {
  position++;
  dispatcher.snapshot = state(position, {
    read_at: new Date(Date.parse('2026-12-22T10:00:00Z') + position * 1000).toISOString(),
    ...more,
  });
  await settle(pollEvery);
}

const handover = (number: number, repo = 'acme/shop') => ({
  ...item(number, 'handover'),
  repo,
  title: `Item ${number}`,
  handover_reason: 'Checks are `red`.',
});

const shown = () => FakeNotification.shown.map((n) => [n.title, n.options.body]);

describe('Notifications', () => {
  beforeEach(() => {
    vi.useFakeTimers({ now: Date.parse('2026-12-22T10:00:00Z') });
    window.matchMedia = (query: string) =>
      ({
        matches: false,
        media: query,
        addEventListener: () => undefined,
        removeEventListener: () => undefined,
      }) as unknown as MediaQueryList;
    visibility = 'visible';
    vi.spyOn(document, 'visibilityState', 'get').mockImplementation(() => visibility);
    FakeNotification.permission = 'default';
    FakeNotification.answer = 'granted';
    FakeNotification.asked = 0;
    FakeNotification.refuses = false;
    FakeNotification.shown = [];
    api = FakeNotification;
    position = 10;
    dispatcher = new Dispatcher();
    stored = new Map();
  });

  afterEach(() => {
    TestBed.inject(Follower).stop();
    element.remove();
    vi.useRealTimers();
    chooseRegion('auto');
    vi.restoreAllMocks();
  });

  const unreadable = (code: string, since = '2026-12-22T09:55:00Z') => ({
    unreadable_repos: [
      { repo: 'acme/shop', code: code as 'not_reachable', reason: 'r', since, branch: 'main' },
    ],
  });

  async function hidden(): Promise<void> {
    await render(state(10));
    await switchOn();
    visibility = 'hidden';
  }

  it.each(['base_branch_missing', 'not_reachable', 'no_permission'])(
    'tells of %s once per failure, not once per poll',
    async (code) => {
      await hidden();

      await read(unreadable(code));
      await read(unreadable(code));
      // A read in between fails for another reason: the same failure.
      await read(unreadable('read_failed'));
      await read(unreadable(code));

      expect(FakeNotification.shown.map((n) => n.title)).toEqual([
        'Unreadable repository: acme/shop cannot be read',
      ]);

      // Read again, and failing anew later.
      await read({});
      await read(unreadable(code, '2026-12-22T10:05:00Z'));
      expect(FakeNotification.shown).toHaveLength(2);
    },
  );

  it('rings nobody for a single error of GitHub, but for what it turns out to be', async () => {
    await hidden();

    await read(unreadable('read_failed'));
    await read(unreadable('read_failed'));
    expect(FakeNotification.shown).toEqual([]);
    expect(element.querySelector('app-unreadable-banner')!.textContent).toContain('acme/shop');

    await read(unreadable('not_reachable'));
    expect(FakeNotification.shown).toHaveLength(1);
  });

  it('has a switch that is off at first, asks on a click only and remembers', async () => {
    await render(state(10));
    expect(toggle().checked).toBe(false);
    expect(FakeNotification.asked).toBe(0);

    await switchOn();
    expect(FakeNotification.asked).toBe(1);
    expect(toggle().checked).toBe(true);
    expect(stored.get(notifyKey)).toBe('on');

    toggle().click();
    await settle();
    expect(toggle().checked).toBe(false);
    expect(stored.get(notifyKey)).toBe('off');
  });

  it('is on at the next load when it was switched on and is still permitted', async () => {
    stored.set(notifyKey, 'on');
    FakeNotification.permission = 'granted';

    await render(state(10));

    expect(toggle().checked).toBe(true);
    expect(FakeNotification.asked).toBe(0);
  });

  const silentWorker = {
    user: 'alice',
    name: 'mac',
    tags: [],
    slots: 2,
    used: 0,
    free: 2,
    last_seen: '2026-12-22T09:00:00Z',
    accounts_at_limit: [],
  };

  it.each<[string, Partial<ReadState>, string, string]>([
    [
      'Handover',
      { items: [handover(1)] },
      'Handover: Item 1',
      'acme/shop#1 · Checks are red.',
    ],
    [
      'Release',
      {
        releases: [
          {
            repo: 'acme/shop',
            number: 3,
            user: 'alice',
            step: 'approval',
            open: true,
            items: [],
            waiting: 'your approval',
            needs_person: true,
          },
        ],
      },
      'Release: Release',
      'acme/shop · Waits for your approval.',
    ],
    [
      'Failed task',
      {
        tasks: [
          {
            repo: 'acme/shop',
            number: 1,
            kind: 'observe',
            user: 'alice',
            step: 'failed',
            reason: 'the session failed',
            sessions_used: 1,
            flow: { name: 'observe', version: 1 },
          },
        ],
      },
      'Failed task: Task 1: observe',
      'acme/shop · the session failed',
    ],
    [
      'Silent worker',
      {
        workers: [silentWorker],
        waiting_jobs: [
          {
            job: 'job-1',
            repo: 'acme/shop',
            number: 1,
            user: 'alice',
            role: 'implement',
            since: '2026-12-22T09:00:00Z',
          },
        ],
      },
      'Silent worker: alice / mac',
      'No heartbeat, while 1 job waits that it could take.',
    ],
    [
      'Cost limit',
      {
        cost_limit: {
          day: '2026-12-22',
          time_zone: 'UTC',
          limit_usd: 20,
          spent_usd: 21,
          state: 'reached',
          sessions_without_cost: 0,
          without_cost: [],
        },
      },
      'Cost limit: The cost limit of the day is reached',
      'At least $21.00 of $20.00 on 12/22/2026 (UTC). No new session starts.',
    ],
    [
      'Refused setting',
      { workers: [{ ...silentWorker, refused_settings: [{ key: 'slots', reason: 'too many' }] }] },
      'Refused setting: alice / mac',
      'slots: too many',
    ],
  ])('notifies once of a new row while hidden: %s', async (_, more, title, body) => {
    await render(state(10));
    await switchOn();
    visibility = 'hidden';

    await read(more);
    await read(more);

    expect(shown()).toEqual([[title, body]]);
    expect(FakeNotification.shown[0].options.tag).toBeTruthy();
  });

  it('notifies of no failed task that is overtaken or dismissed', async () => {
    const task = {
      repo: 'acme/shop',
      number: 1,
      kind: 'observe',
      user: 'alice',
      step: 'failed',
      sessions_used: 1,
      flow: { name: 'observe', version: 1 },
    };
    await render(state(10));
    await switchOn();
    visibility = 'hidden';

    await read({ tasks: [{ ...task, overtaken_by: 2 }, { ...task, number: 3, dismissed_by: 'bob' }] });

    expect(shown()).toEqual([]);
  });

  it('writes a notification in the chosen region', async () => {
    await render(state(10));
    await switchOn();
    visibility = 'hidden';
    chooseRegion('de-DE');

    await read({
      cost_limit: {
        day: '2026-12-22',
        time_zone: 'UTC',
        limit_usd: 20,
        spent_usd: 21,
        state: 'reached',
        sessions_without_cost: 0,
        without_cost: [],
      },
    });

    expect(shown()[0]![1]!.replace(/\u00a0/g, ' ')).toBe(
      'At least 21,00 $ of 20,00 $ on 22.12.2026 (UTC). No new session starts.',
    );
  });

  it('notifies of a handover the stream brings, with its reason', async () => {
    await render(state(10, { items: [item(1)] }));
    await switchOn();
    visibility = 'hidden';
    // As on a network, the read the event asks for takes its time.
    let answer!: (response: Response) => void;
    dispatcher.states.push(new Promise<Response>((resolve) => (answer = resolve)));

    dispatcher.stream.send(event(11, 'item.step_changed', { to: 'handover' }, 1));
    await settle();
    // The state the event changed has no reason yet and tells nothing.
    expect(shown()).toEqual([]);

    const later = state(11, { read_at: '2026-12-22T10:00:02Z', items: [handover(1)] });
    answer(Dispatcher.answer(later));
    await settle();

    expect(shown()).toEqual([['Handover: Item 1', 'acme/shop#1 · Checks are red.']]);
  });

  it('notifies whatever the repository filter shows', async () => {
    await render(state(10), '/?repo=acme%2Fshop');
    await switchOn();
    visibility = 'hidden';

    await read({ items: [handover(1, 'acme/app')] });

    expect(FakeNotification.shown).toHaveLength(1);
  });

  it('shows nothing for the rows of the load, and for a row that comes while visible', async () => {
    stored.set(notifyKey, 'on');
    FakeNotification.permission = 'granted';
    visibility = 'hidden';
    await render(state(10, { items: [handover(1)] }));

    await read({ items: [handover(1)] });
    expect(shown()).toEqual([]);

    visibility = 'visible';
    await read({ items: [handover(1), handover(2)] });
    visibility = 'hidden';
    await read({ items: [handover(1), handover(2)] });

    expect(shown()).toEqual([]);
  });

  it('takes a row that left and comes back as new', async () => {
    await render(state(10, { items: [handover(1)] }));
    await switchOn();
    visibility = 'hidden';

    await read({ items: [] });
    await read({ items: [handover(1)] });

    expect(FakeNotification.shown).toHaveLength(1);
  });

  it('shows nothing and forgets no row when a read fails', async () => {
    await render(state(10, { items: [handover(1)] }));
    await switchOn();
    visibility = 'hidden';

    dispatcher.states.push(Dispatcher.answer({}, 500));
    await settle(pollEvery);
    await read({ items: [handover(1)] });

    expect(shown()).toEqual([]);
  });

  it('shows nothing while it is off', async () => {
    FakeNotification.permission = 'granted';
    await render(state(10));
    visibility = 'hidden';
    dispatcher.snapshot = state(11, {
      read_at: '2026-12-22T10:00:02Z',
      items: [handover(1)],
    });

    dispatcher.stream.send(event(11, 'item.something_new', {}, 1));
    await settle();

    expect(shown()).toEqual([]);
  });

  describe('a click', () => {
    async function notified(path: string, rows: Partial<ReadState>): Promise<FakeNotification> {
      // The switch is in the control room.
      await render(state(10));
      await switchOn();
      await TestBed.inject(Router).navigateByUrl(path);
      await settle();
      visibility = 'hidden';
      await read(rows);
      visibility = 'visible';
      return FakeNotification.shown[0];
    }
    const focused = () => document.activeElement?.getAttribute('data-key');
    const needs = () => element.querySelector<HTMLElement>('#needs-list')!;

    it('focuses the tab and the row, unfolds its list and drops a filter that hides it', async () => {
      stored.set(foldsKey, '["needs","running"]');
      const focus = vi.spyOn(window, 'focus').mockImplementation(() => undefined);
      const notification = await notified('/board?repo=acme%2Fshop', {
        items: [handover(1, 'acme/app'), handover(2)],
      });

      notification.onclick!();
      await settle();

      expect(focus).toHaveBeenCalled();
      expect(notification.closed).toBe(true);
      expect(TestBed.inject(Router).url).toBe('/');
      expect(needs().hidden).toBe(false);
      expect(stored.get(foldsKey)).toBe('["running"]');
      expect(focused()).toBe('acme/app#1');
    });

    it('keeps a filter that shows the row, also on the control room itself', async () => {
      const notification = await notified('/?repo=acme%2Fshop', { items: [handover(2)] });
      element.querySelector<HTMLButtonElement>('h2#needs button')!.click();
      await settle();
      expect(needs().hidden).toBe(true);

      notification.onclick!();
      await settle();

      expect(TestBed.inject(Router).url).toBe('/?repo=acme%2Fshop');
      expect(needs().hidden).toBe(false);
      expect(focused()).toBe('acme/shop#2');
    });

    it('shows the control room without an error when the row is gone', async () => {
      const errors = vi.spyOn(console, 'error');
      const notification = await notified('/board', { items: [handover(1)] });
      await read({ items: [] });

      notification.onclick!();
      await settle();

      expect(TestBed.inject(Router).url).toBe('/');
      expect(element.querySelector('app-control-room')).not.toBeNull();
      expect(errors).not.toHaveBeenCalled();
    });
  });

  it('does not move the focus later when a page holds the person back', async () => {
    await render(state(10));
    await switchOn();
    const router = TestBed.inject(Router);
    await router.navigateByUrl('/board');
    await settle();
    visibility = 'hidden';
    await read({ items: [handover(1)] });
    visibility = 'visible';
    // As a form with changes does.
    const navigate = vi.spyOn(router, 'navigate').mockResolvedValueOnce(false);

    FakeNotification.shown[0].onclick!();
    await settle();
    expect(navigate).toHaveBeenCalled();
    await router.navigateByUrl('/');
    await settle();

    expect(document.activeElement?.getAttribute('data-key')).toBeFalsy();
  });

  it('follows the choice another tab of the browser made', async () => {
    await render(state(10));
    await switchOn();

    window.dispatchEvent(new StorageEvent('storage', { key: notifyKey, newValue: 'off' }));
    await settle();

    expect(toggle().checked).toBe(false);
  });

  it.each<[NotificationPermission, RegExp]>([
    ['denied', /blocked for this page\. Allow them in the settings of your browser/],
    ['default', /did not get your permission\. Switch notifications on again/],
  ])('says it in words when the permission is %s', async (answer, words) => {
    FakeNotification.answer = answer;
    await render(state(10));

    await switchOn();

    expect(problem()).toMatch(words);
    expect(toggle().checked).toBe(false);
    expect(stored.has(notifyKey)).toBe(false);
  });

  it('says at the load that a chosen permission was taken back', async () => {
    stored.set(notifyKey, 'on');
    FakeNotification.permission = 'denied';

    await render(state(10));

    expect(problem()).toContain('blocked');
    expect(toggle().checked).toBe(false);
  });

  it('says so and is off when the permission is taken back later', async () => {
    await render(state(10));
    await switchOn();
    FakeNotification.permission = 'denied';

    await read({});

    expect(problem()).toContain('blocked');
    expect(toggle().checked).toBe(false);
  });

  it('drops the message and is on again when the permission is given back', async () => {
    await render(state(10));
    await switchOn();
    FakeNotification.permission = 'denied';
    await read({});

    FakeNotification.permission = 'granted';
    await read({});

    expect(problem()).toBe('');
    expect(toggle().checked).toBe(true);
  });

  it('drops the message of a refused switch when the browser allows them after all', async () => {
    FakeNotification.answer = 'denied';
    await render(state(10));
    await switchOn();

    FakeNotification.permission = 'granted';
    await read({});

    expect(problem()).toBe('');
    expect(toggle().checked).toBe(false);
  });

  it('drops the message when another tab of the browser switches them on', async () => {
    FakeNotification.answer = 'default';
    await render(state(10));
    await switchOn();

    FakeNotification.permission = 'granted';
    window.dispatchEvent(new StorageEvent('storage', { key: notifyKey, newValue: 'on' }));
    await settle();

    expect(problem()).toBe('');
    expect(toggle().checked).toBe(true);

    window.dispatchEvent(new StorageEvent('storage', { key: notifyKey, newValue: 'off' }));
    await settle();

    expect(problem()).toBe('');
  });

  it('says that a browser without notifications cannot show them', async () => {
    api = undefined;
    await render(state(10));

    await switchOn();

    expect(problem()).toContain('cannot show notifications');
    expect(toggle().checked).toBe(false);
  });

  it('says so when the constructor throws at the switch', async () => {
    FakeNotification.refuses = true;
    await render(state(10));

    await switchOn();

    expect(problem()).toContain('cannot show notifications');
    expect(toggle().checked).toBe(false);
    expect(stored.get(notifyKey)).toBe('off');
  });

  it('says so when the constructor throws later, and goes on reading', async () => {
    await render(state(10));
    await switchOn();
    visibility = 'hidden';
    FakeNotification.refuses = true;

    await read({ items: [handover(1)] });

    expect(problem()).toContain('cannot show notifications');
    expect(toggle().checked).toBe(false);
    visibility = 'visible';
    await read({ items: [handover(1), handover(2)] });
    expect(element.querySelector('a[data-key="acme/shop#2"]')).not.toBeNull();
  });
});
