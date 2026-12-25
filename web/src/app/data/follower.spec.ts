import { TestBed } from '@angular/core/testing';
import { Dispatcher, event, FakeSession, item, origin, state } from '../../testing/dispatcher';
import { BROWSER } from '../auth/browser';
import { Session } from '../auth/session';
import { Api, FETCH } from './api';
import { StateStore } from './state.store';
import { Follower, pollEvery } from './follower';
import { NOTIFICATION, NOTIFY_STORAGE } from '../notify/browser-notification';
import { Notifications } from '../notify/notifications';

const answer = Dispatcher.answer;

describe('Follower', () => {
  let dispatcher: Dispatcher;
  let session: FakeSession;
  let store: StateStore;
  let follower: Follower;
  let visibility: DocumentVisibilityState;

  /** Lets the answers and the stream arrive. */
  const settle = () => vi.advanceTimersByTimeAsync(0);
  const wait = (ms: number) => vi.advanceTimersByTimeAsync(ms);

  beforeEach(() => {
    vi.useFakeTimers();
    visibility = 'visible';
    vi.spyOn(document, 'visibilityState', 'get').mockImplementation(() => visibility);
    dispatcher = new Dispatcher();
    dispatcher.snapshot = state(10, { items: [item(42)] });
    session = new FakeSession();
    TestBed.configureTestingModule({
      providers: [
        { provide: Session, useValue: session },
        { provide: FETCH, useValue: dispatcher.fetch },
        { provide: BROWSER, useValue: { href: () => `${origin}/`, assign: () => undefined } },
        // A browser that permits notifications.
        {
          provide: NOTIFICATION,
          useValue: class {
            static permission = 'granted';
            static requestPermission = async () => 'granted';
            close() {}
          },
        },
        { provide: NOTIFY_STORAGE, useValue: undefined },
      ],
    });
    store = TestBed.inject(StateStore);
    follower = TestBed.inject(Follower);
  });

  afterEach(() => {
    follower.stop();
    vi.useRealTimers();
    vi.restoreAllMocks();
  });

  async function start() {
    void follower.start();
    await settle();
  }

  it.each([
    ['an error of the dispatcher', () => Dispatcher.answer({}, 500)],
    ['a refusal', () => Dispatcher.answer({ error: 'no_role' }, 403)],
    ['no answer', () => new Error('offline')],
    ['an answer that is none', () => new Response('<html>')],
  ])('says so while the stream lives when the state is not read: %s', async (_, failed) => {
    await start();
    expect(store.stale()).toBe(false);

    dispatcher.states.push(failed());
    await wait(pollEvery);
    expect(store.stale()).toBe(true);
    expect(store.connection()).toBe('live');
    expect(store.view()).toBe('ready');

    await wait(pollEvery);
    expect(store.stale()).toBe(false);
  });

  it('reads the state and follows the stream after its position', async () => {
    await start();

    expect(store.view()).toBe('ready');
    expect(store.position()).toBe(10);
    expect(store.connection()).toBe('live');
    expect(dispatcher.stream.after).toBe(10);

    dispatcher.stream.send(event(11, 'item.step_changed', { from: 'implement', to: 'review' }));
    await settle();

    expect(store.state()?.items[0].step).toBe('review');
    expect(store.position()).toBe(11);
  });

  it('drops the reason, the code and the time of a handover with the step', async () => {
    dispatcher.snapshot = state(10, {
      items: [
        {
          ...item(42, 'handover'),
          handover_reason: 'red',
          handover_code: 'budget_used',
          handover_since: '2026-12-22T09:00:00Z',
        },
      ],
    });
    await start();

    dispatcher.stream.send(event(11, 'item.step_changed', { from: 'handover', to: 'review' }));
    await settle();

    expect(store.state()?.items[0].handover_since).toBeUndefined();
    expect(store.state()?.items[0].handover_reason).toBeUndefined();
    expect(store.state()?.items[0].handover_code).toBeUndefined();
  });

  it('puts a message together that arrives in parts, between comments', async () => {
    await start();
    const text = `id: 11\ndata: ${JSON.stringify(event(11, 'item.step_changed', { to: 'merge' }))}\n\n`;

    dispatcher.stream.write(': keep-alive\n\n' + text.slice(0, 20));
    await settle();
    dispatcher.stream.write(text.slice(20));
    await settle();

    expect(store.state()?.items[0].step).toBe('merge');
  });

  it('moves a job from waiting to its lease without a new read', async () => {
    dispatcher.snapshot = state(10, {
      items: [item(42)],
      workers: [
        {
          user: 'alice',
          name: 'mac',
          tags: [],
          slots: 2,
          used: 0,
          free: 2,
          accounts_at_limit: [],
        },
      ],
      waiting_jobs: [
        {
          job: 'job-7',
          repo: 'acme/shop',
          number: 42,
          user: 'alice',
          role: 'implement',
          since: '2026-12-22T09:00:00Z',
        },
      ],
    });
    await start();
    const reads = dispatcher.stateReads;

    dispatcher.stream.send(event(11, 'job.leased', { job: 7, lease: 3, worker: 'mac' }));
    await settle();

    expect(store.state()?.waiting_jobs).toEqual([]);
    expect(store.state()?.leases.map((l) => l.lease)).toEqual(['lease-3']);
    expect(store.state()?.workers[0].used).toBe(1);
    expect(dispatcher.stateReads).toBe(reads);
  });

  it.each([
    ['an item', event(11, 'item.step_changed', { to: 'review' }, 99)],
    ['a job', event(11, 'job.leased', { job: 5, lease: 1, worker: 'mac' })],
    ['a worker', { ...event(11, 'step.started'), worker: { user: 'bob', name: 'x' } }],
    ['a type', event(11, 'item.something_new')],
  ])('reads the state again for %s it does not know', async (_, unknown) => {
    await start();
    const reads = dispatcher.stateReads;

    dispatcher.stream.send(unknown);
    await settle();

    expect(dispatcher.stateReads).toBe(reads + 1);
  });

  it('reads the state every 15 s while the page is visible only', async () => {
    await start();
    const reads = dispatcher.stateReads;

    await wait(15_000);
    expect(dispatcher.stateReads).toBe(reads + 1);

    visibility = 'hidden';
    // Shorter than the silence after which the stream is given up.
    await wait(20_000);
    expect(dispatcher.stateReads).toBe(reads + 1);

    visibility = 'visible';
    document.dispatchEvent(new Event('visibilitychange'));
    await settle();
    expect(dispatcher.stateReads).toBe(reads + 2);
  });

  it('reads on the interval in a hidden tab while notifications are on only', async () => {
    const notifications = TestBed.inject(Notifications);
    await notifications.enable();
    await start();
    visibility = 'hidden';
    const reads = dispatcher.stateReads;

    await wait(pollEvery);
    expect(dispatcher.stateReads).toBe(reads + 1);

    notifications.disable();
    await wait(pollEvery);
    expect(dispatcher.stateReads).toBe(reads + 1);
  });

  it('never shows an older state over a newer one', async () => {
    await start();
    let late!: (r: Response) => void;
    dispatcher.states.push(new Promise((resolve) => (late = resolve)));
    await wait(15_000);
    dispatcher.stream.send(event(12, 'item.step_changed', { to: 'review' }));
    await settle();
    dispatcher.snapshot = state(12, { items: [item(42, 'review')] });

    late(answer(state(11, { items: [item(42, 'implement')] })));
    await settle();

    expect(store.state()?.items[0].step).toBe('review');
    expect(store.position()).toBe(12);
    const reads = dispatcher.stateReads;
    await wait(1_000);
    expect(dispatcher.stateReads).toBe(reads + 1);
  });

  it('does not apply an event the state already contains', async () => {
    await start();
    dispatcher.snapshot = state(20, { items: [item(42, 'merge')] });
    await wait(15_000);

    dispatcher.stream.send(event(15, 'item.step_changed', { to: 'review' }));
    await settle();

    expect(store.state()?.items[0].step).toBe('merge');
    expect(store.position()).toBe(20);
  });

  it('resumes after a lost connection from the last event it handled', async () => {
    await start();
    dispatcher.stream.send(event(11, 'item.step_changed', { to: 'review' }));
    await settle();
    dispatcher.events.push(new TypeError('offline'), new TypeError('offline'));

    dispatcher.stream.drop();
    await settle();
    expect(store.connection()).toBe('lost');
    expect(store.view()).toBe('ready');
    await wait(60_000);

    expect(dispatcher.stream.after).toBe(11);
    expect(store.connection()).toBe('live');
    dispatcher.stream.send(event(12, 'item.step_changed', { to: 'merge' }));
    await settle();
    expect(store.state()?.items[0].step).toBe('merge');
  });

  it('waits longer with each try, up to 30 s', async () => {
    await start();
    dispatcher.events.push(...Array.from({ length: 9 }, () => new TypeError('offline')));
    const tries = () => dispatcher.requests.filter((r) => r.url.pathname === '/v1/events').length;
    const before = tries();

    dispatcher.stream.drop();
    await settle();
    for (const [i, seconds] of [1, 2, 4, 8, 16, 30, 30].entries()) {
      await wait(seconds * 1000 - 1);
      expect(tries()).toBe(before + i);
      await wait(1);
      expect(tries()).toBe(before + i + 1);
    }
  });

  it('opens a stream that held for a while at once again, without saying it was lost', async () => {
    await start();
    await wait(10_000);

    dispatcher.stream.end();
    await settle();

    expect(dispatcher.streams).toHaveLength(2);
    expect(store.connection()).toBe('live');
  });

  it('gives up a stream that is silent for 40 s, and says the connection is lost', async () => {
    await start();

    await wait(40_000);
    expect(store.connection()).toBe('lost');
    await wait(1_000);

    expect(dispatcher.streams).toHaveLength(2);
    expect(store.connection()).toBe('live');
  });

  it('gives up a stream that gets no answer, and goes on trying', async () => {
    await start();
    await wait(10_000);
    const silent = () => new Promise<Response>(() => undefined);
    dispatcher.events.push(silent(), silent());
    const tries = () => dispatcher.requests.filter((r) => r.url.pathname === '/v1/events').length;

    dispatcher.stream.end();
    await settle();
    expect(tries()).toBe(2);
    await wait(10_000);
    expect(store.connection()).toBe('lost');
    await wait(1_000);
    expect(tries()).toBe(3);
    await wait(10_000 + 2_000);

    expect(tries()).toBe(4);
    expect(store.connection()).toBe('live');
  });

  it('gives up a state read that gets no answer, and reads again', async () => {
    await start();
    dispatcher.states.push(new Promise<Response>(() => undefined));
    await wait(15_000);
    const reads = dispatcher.stateReads;

    await wait(15_000);

    expect(dispatcher.stateReads).toBe(reads + 1);
  });

  it('says that it cannot be reached when the first state read gets no answer', async () => {
    dispatcher.states.push(new Promise<Response>(() => undefined));

    await start();
    await wait(10_000);
    expect(store.view()).toBe('unreachable');
    await wait(1_000);

    expect(store.view()).toBe('ready');
  });

  it('says that the sign-in cannot be reached, and tries it again', async () => {
    session.starts = 'signedOut';
    session.reachable = false;
    await start();

    void follower.signIn();
    await settle();
    expect(store.view()).toBe('unreachable');
    follower.retry();
    await settle();
    expect(session.signIns).toBe(2);
    session.reachable = true;
    await wait(2_000);

    expect(session.signIns).toBe(3);
    await wait(60_000);
    expect(session.signIns).toBe(3);
    expect(dispatcher.requests).toEqual([]);
  });

  it('renews an ended token and goes on', async () => {
    await start();
    await wait(10_000);
    dispatcher.events.push(answer({}, 401));

    dispatcher.stream.end();
    await settle();

    expect(session.renewals).toBe(1);
    expect(dispatcher.stream.token).toBe('Bearer access-2');
    expect(store.view()).toBe('ready');
    expect(store.connection()).toBe('live');
  });

  it('says that the session ended when the token cannot be renewed', async () => {
    await start();
    session.renewal = 'ended';
    dispatcher.states.push(answer({}, 401));

    await wait(15_000);

    expect(store.view()).toBe('ended');
    const requests = dispatcher.requests.length;
    await wait(120_000);
    expect(dispatcher.requests).toHaveLength(requests);
  });

  it('reads the state anew after 409, also an older one', async () => {
    await start();
    await wait(10_000);
    dispatcher.events.push(answer({ error: 'beyond the last one' }, 409));
    dispatcher.snapshot = state(3, { items: [item(1)] });

    dispatcher.stream.end();
    await settle();

    expect(store.position()).toBe(3);
    expect(store.state()?.items[0].number).toBe(1);
    expect(dispatcher.stream.after).toBe(3);
  });

  it('names the id of an account that is linked to no user', async () => {
    dispatcher.states.push(answer({ error: 'account_not_linked', sub: 'sub-1' }, 403));

    await start();

    expect(store.view()).toBe('unlinked');
    expect(store.sub()).toBe('sub-1');
  });

  it('says that the dispatcher cannot be reached, and tries again', async () => {
    dispatcher.states.push(new TypeError('offline'));

    await start();
    expect(store.view()).toBe('unreachable');
    await wait(1_000);

    expect(store.view()).toBe('ready');
  });

  it('tries the sign-in again with growing waits while it is unreachable', async () => {
    let tries = 0;
    session.start = async () => (++tries < 4 ? 'unreachable' : 'signedIn');

    await start();
    for (const seconds of [1, 2, 4]) {
      expect(store.view()).toBe('unreachable');
      await wait(seconds * 1000);
    }

    expect(tries).toBe(4);
    expect(store.view()).toBe('ready');
  });

  it('shows the sign-in view without a session', async () => {
    session.starts = 'signedOut';

    await start();

    expect(store.view()).toBe('signedOut');
    expect(dispatcher.requests).toEqual([]);
  });

  it('knows an empty instance', async () => {
    dispatcher.snapshot = state(0);

    await start();

    expect(store.empty()).toBe(true);
  });

  it('sends the token to the own origin only', async () => {
    await start();
    const api = TestBed.inject(Api);

    for (const path of ['https://evil.example/v1/state', '//evil.example/v1/state', '/other']) {
      await expect(api.get(path)).rejects.toThrow('not a path of the API');
    }

    for (const request of dispatcher.requests) {
      expect(request.url.origin).toBe(origin);
      expect(request.authorization).toBe('Bearer access-1');
      expect(request.init.redirect).toBe('error');
    }
  });
});
