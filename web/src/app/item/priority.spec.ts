import { TestBed } from '@angular/core/testing';
import { Router } from '@angular/router';
import { Dispatcher, FakeSession, item, origin, state } from '../../testing/dispatcher';
import { App } from '../app';
import { appConfig } from '../app.config';
import { BROWSER } from '../auth/browser';
import { Session } from '../auth/session';
import { FETCH } from '../data/api';
import { Follower } from '../data/follower';
import type { ReadState } from '../data/read';
import { priorityRefusals, setPriorityWithin } from './priority';

let dispatcher: Dispatcher;
let element: HTMLElement;
let session: FakeSession;

async function settle(ms = 0): Promise<void> {
  await vi.advanceTimersByTimeAsync(ms);
  TestBed.tick();
  await vi.advanceTimersByTimeAsync(0);
}

async function render(snapshot: ReadState, path = '/items/acme/shop/42'): Promise<void> {
  dispatcher.snapshot = snapshot;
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
  document.body.append(element);
  // The code of the page is loaded before the navigation ends.
  await TestBed.inject(Router).navigateByUrl(path);
  await settle(1);
}

const control = () => element.querySelector<HTMLElement>('app-priority')!;
const group = () => control().querySelector<HTMLElement>('[role="group"]');
const button = (name: string) =>
  [...control().querySelectorAll('button')].find((b) => b.textContent!.trim() === name)!;
const pressed = () =>
  [...control().querySelectorAll('button[aria-pressed="true"]')].map((b) => b.textContent!.trim());
const text = () => control().textContent!.replace(/\s+/g, ' ');
const tags = () =>
  [...element.querySelectorAll('app-item .facts hx-tag')].map((t) => t.textContent!.trim());
const said = () => control().querySelector('[role="status"]')!.textContent!.trim();
const writes = () => dispatcher.requests.filter((r) => r.url.pathname === '/v1/priority');

const issue = (priority?: 'high' | 'low', more = {}) => ({ ...item(42), priority, ...more });
const answer = (priority: string, more = {}) =>
  Dispatcher.answer({
    version: 1,
    repo: 'acme/shop',
    number: 42,
    old: 'normal',
    priority,
    changed: true,
    state: 'accepted',
    unreleased_blockers: [],
    ...more,
  });

async function press(name: string): Promise<void> {
  button(name).focus();
  button(name).click();
  await settle(1);
}

beforeEach(() => {
  vi.useFakeTimers({ now: Date.parse('2026-12-22T11:00:00Z') });
  window.matchMedia = (query: string) =>
    ({
      matches: false,
      media: query,
      addEventListener: () => undefined,
      removeEventListener: () => undefined,
    }) as unknown as MediaQueryList;
  dispatcher = new Dispatcher();
  session = new FakeSession();
  const past = { version: 1, repo: 'acme/shop', number: 42, events: [], position: 16 };
  dispatcher.itemParts = { 0: Dispatcher.answer({ ...past, more: false }) };
});

afterEach(() => {
  TestBed.inject(Follower).stop();
  element.remove();
  vi.useRealTimers();
});

describe('the priority on the page of an item', () => {
  it.each([
    ['an operator, own item', ['operator'], 'alice', true],
    ['an admin, the item of another', ['admin'], 'bob', true],
    ['an operator, the item of another', ['operator'], 'bob', false],
    ['no role', [], 'alice', false],
  ])('is a choice for %s: %s', async (_, roles, user, offered) => {
    dispatcher.me = { user: 'alice', roles };
    await render(state(16, { items: [issue('low', { user })] }));

    expect(!!group()).toBe(offered);
    if (offered) {
      expect([...control().querySelectorAll('button')].map((b) => b.textContent!.trim())).toEqual([
        'High',
        'Normal',
        'Low',
      ]);
      expect(pressed()).toEqual(['Low']);
      expect(group()!.getAttribute('aria-label')).toBe('Priority of acme/shop #42');
    }
    // The value is a tag on the page, whoever looks, and said once.
    expect(tags()).toContain('Low priority');
    expect(text()).not.toContain('Priority: Low');
  });

  it.each([
    { step: 'merged' },
    { step: 'closed' },
    { step: 'done' },
    { inactive: 'withdrawn' },
  ])('is only its value for %o', async (more) => {
    await render(state(16, { items: [issue(undefined, more)] }));

    expect(group()).toBeNull();
    expect(tags()).toContain('Normal priority');
  });

  it('names the issue that raises it', async () => {
    await render(state(16, { items: [issue('high', { raised_by: 'acme/shop#7' })] }));

    expect(text()).toContain('Raised by acme/shop#7');
  });

  it('sends the choice and shows the value of the dispatcher only', async () => {
    let done!: (response: Response) => void;
    dispatcher.priorities.push(new Promise<Response>((resolve) => (done = resolve)));
    await render(state(16, { items: [issue()] }));
    await press('High');

    // Not answered: what the dispatcher says is still normal, and a second press sends nothing.
    expect(pressed()).toEqual(['Normal']);
    expect(said()).toBe('Sending …');
    await press('Low');
    expect(writes()).toHaveLength(1);
    expect(JSON.parse(String(writes()[0].init.body))).toEqual({
      repo: 'acme/shop',
      number: 42,
      priority: 'high',
    });

    dispatcher.snapshot = state(17, { items: [issue('high')] });
    done(answer('high'));
    await settle(1);

    expect(pressed()).toEqual(['High']);
    expect(said()).toBe('The priority was set to high.');
    expect(document.activeElement).toBe(button('Low'));
  });

  it('sends nothing for the value it has', async () => {
    await render(state(16, { items: [issue()] }));
    await press('Normal');

    expect(writes()).toHaveLength(0);
    expect(pressed()).toEqual(['Normal']);
  });

  it('says what else the answer says', async () => {
    dispatcher.priorities.push(
      answer('low', { raised_by: 'acme/shop#7', unreleased_blockers: ['acme/shop#3'] }),
    );
    const raised = issue('high', { raised_by: 'acme/shop#7' });
    await render(state(16, { items: [raised] }));
    await press('Low');

    expect(pressed()).toEqual(['High']);
    expect(said()).toContain('It still counts as high, because acme/shop#7 is high.');
    expect(said()).toContain('Nobody released its blockers acme/shop#3');
  });

  it('says that someone else had set it already', async () => {
    dispatcher.priorities.push(answer('high', { old: 'high', changed: false }));
    await render(state(16, { items: [issue()] }));
    dispatcher.snapshot = state(17, { items: [issue('high')] });
    await press('High');

    expect(said()).toBe('It was set to high already, so nothing changed.');
    expect(pressed()).toEqual(['High']);
  });

  it('tells a change by someone else', async () => {
    await render(state(16, { items: [issue()] }));
    expect(said()).toBe('');

    dispatcher.snapshot = state(17, { items: [issue('low')] });
    await settle(15_000);

    expect(pressed()).toEqual(['Low']);
    expect(said()).toBe('The priority is now low: it was changed elsewhere.');
  });

  it('tells a change by someone else that came with its own', async () => {
    dispatcher.priorities.push(answer('high'));
    await render(state(16, { items: [issue()] }));
    dispatcher.snapshot = state(18, { items: [issue('low')] });
    await press('High');

    expect(pressed()).toEqual(['Low']);
    expect(said()).toBe(
      'The priority was set to high. The priority is now low: it was changed elsewhere.',
    );
  });

  it('tells a change by someone else that its own overwrote', async () => {
    dispatcher.priorities.push(answer('high', { old: 'low' }));
    await render(state(16, { items: [issue()] }));
    dispatcher.snapshot = state(17, { items: [issue('high')] });
    await press('High');

    expect(said()).toBe('The priority was set to high. Someone else had set it to low meanwhile.');
  });

  it('keeps why it was refused beside a change by someone else', async () => {
    dispatcher.priorities.push(Dispatcher.answer({ error: 'no_repo' }, 404));
    await render(state(16, { items: [issue()] }));
    dispatcher.snapshot = state(17, { items: [issue('low')] });
    await press('High');

    expect(said()).toBe(
      `${priorityRefusals['no_repo']} The priority is now low: it was changed elsewhere.`,
    );
  });

  it.each([
    [403, 'no_right', priorityRefusals['no_right']],
    [403, 'account_not_linked', priorityRefusals['account_not_linked']],
    [404, 'no_repo', priorityRefusals['no_repo']],
    [400, 'constructor', 'The dispatcher refused the change (status 400).'],
    [500, 'internal', 'it is not known whether'],
  ])('says why for %i %s and keeps the value', async (status, error, sentence) => {
    dispatcher.priorities.push(Dispatcher.answer({ error }, status));
    await render(state(16, { items: [issue()] }));
    const before = dispatcher.stateReads;
    await press('High');

    expect(said()).toContain(sentence);
    expect(pressed()).toEqual(['Normal']);
    expect(dispatcher.stateReads).toBeGreaterThan(before);
  });

  it('takes the choice away when the right is gone', async () => {
    dispatcher.priorities.push(Dispatcher.answer({ error: 'no_right' }, 403));
    await render(state(16, { items: [issue()] }));
    dispatcher.me = { user: 'alice', roles: [] };
    await press('High');
    await settle(15_000);

    expect(group()).toBeNull();
    expect(tags()).toContain('Normal priority');
    expect(said()).toContain('You may not set');
  });

  it('says that nothing was changed when the token cannot be renewed', async () => {
    dispatcher.priorities.push(Dispatcher.answer({}, 401));
    await render(state(16, { items: [issue()] }));
    session.renewal = 'unavailable';
    await press('High');

    expect(writes()).toHaveLength(1);
    expect(said()).toContain('Nothing was changed');
  });

  it('gives up on a missing answer, sends nothing again and reads the state', async () => {
    const fetch = dispatcher.fetch;
    Object.assign(dispatcher, {
      fetch: (input: string, init: RequestInit) =>
        Promise.race([
          fetch(input, init),
          new Promise<never>((_, reject) =>
            init.signal?.addEventListener('abort', () => reject(new Error('aborted'))),
          ),
        ]),
    });
    dispatcher.priorities.push(new Promise<Response>(() => undefined));
    await render(state(16, { items: [issue()] }));
    const before = dispatcher.stateReads;
    await press('High');
    // It was taken, only the answer is lost.
    dispatcher.snapshot = state(17, { items: [issue('high')] });
    await settle(setPriorityWithin);

    expect(writes()).toHaveLength(1);
    expect(said()).toContain('No answer came');
    expect(pressed()).toEqual(['High']);
    expect(dispatcher.stateReads).toBeGreaterThan(before);
  });
});

describe('the priority of a blocked issue in the control room', () => {
  const blocked = (number: number, priority?: 'high' | 'low') => ({
    repo: 'acme/shop',
    number,
    title: `Blocked ${number}`,
    user: 'alice',
    blockers: ['acme/shop#1'],
    read_at: '2026-12-22T10:00:00Z',
    priority,
  });
  // Without any item the control room is the checklist and has no list.
  const merged = [item(1, 'merged')];
  const rows = () =>
    [...element.querySelectorAll('section[aria-labelledby="blocked"] li.nested')].map((li) =>
      li.querySelector('.number')!.textContent!.replace('└', '').trim(),
    );

  it('is set from the row, and the focus stays on the control while the row moves', async () => {
    dispatcher.priorities.push(answer('high', { number: 3, state: 'blocked' }));
    await render(state(16, { items: merged, blocked_issues: [blocked(2), blocked(3)] }), '/');
    expect(rows()).toEqual(['#2', '#3']);

    const trigger = () =>
      element.querySelector<HTMLButtonElement>('button[aria-label="Priority of acme/shop #3"]')!;
    const choices = () => [...document.querySelectorAll<HTMLElement>('[role="menuitem"]')];
    // The choice is behind the menu, not open in the row.
    expect(element.querySelector('app-priority hx-select-button')).toBeNull();
    expect(choices()).toEqual([]);
    dispatcher.snapshot = state(17, { items: merged, blocked_issues: [blocked(2), blocked(3, 'high')] });
    trigger().focus();
    trigger().click();
    await settle(1);
    expect(choices().map((c) => c.textContent!.trim())).toEqual(['High', 'Normal', 'Low']);
    expect(choices()[1].getAttribute('aria-current')).toBe('true');
    choices()[0].click();
    await settle(1);

    expect(JSON.parse(String(writes()[0].init.body)).number).toBe(3);
    expect(rows()).toEqual(['#3', '#2']);
    expect(document.activeElement).toBe(trigger());
    const changed = trigger().closest('li')!;
    expect(changed.textContent).toContain('The priority was set to high.');
    expect(changed.textContent).toContain('High priority');
  });

  it('has no menu without a role, and keeps the mark', async () => {
    dispatcher.me = { user: 'alice', roles: [] };
    await render(state(16, { items: merged, blocked_issues: [blocked(2, 'low')] }), '/');

    expect(element.querySelector('button[aria-label^="Priority of"]')).toBeNull();
    expect(element.querySelector('section[aria-labelledby="blocked"] li.nested')!.textContent).toContain(
      'Low priority',
    );
  });
});

describe('the marks of high and low', () => {
  const marked = () =>
    state(16, {
      items: [
        { ...item(1, 'handover'), priority: 'low' as const },
        { ...item(2), priority: 'high' as const, raised_by: 'acme/shop#9' },
        item(3),
      ],
      waiting_jobs: [2, 3].map((number) => ({
        job: `job-${number}`,
        repo: 'acme/shop',
        number,
        user: 'alice',
        role: 'implement',
        since: '2026-12-22T10:00:00Z',
      })),
    });

  it.each([
    ['/', 'app-rows li'],
    ['/board', 'app-board li'],
  ])('are words on %s, and a raised issue says by which', async (path, rows) => {
    await render(marked(), path);

    const of = (number: number) =>
      [...element.querySelectorAll(rows)]
        .find((li) => li.querySelector('.number')!.textContent === `#${number}`)!
        .textContent!.replace(/\s+/g, ' ');
    expect(of(1)).toContain('Low priority');
    expect(of(2)).toContain('High priority raised by acme/shop#9');
    expect(of(3)).not.toContain('priority');
  });
});
