import { TestBed } from '@angular/core/testing';
import { Router } from '@angular/router';
import { Dispatcher, event, FakeSession, item, origin, state } from '../../testing/dispatcher';
import { App } from '../app';
import { appConfig } from '../app.config';
import { BROWSER } from '../auth/browser';
import { Session } from '../auth/session';
import { FETCH } from '../data/api';
import { Follower } from '../data/follower';
import { giveBackRefusals, giveBackWithin } from './give-back';

let dispatcher: Dispatcher;
let element: HTMLElement;
let session: FakeSession;

async function settle(ms = 0): Promise<void> {
  await vi.advanceTimersByTimeAsync(ms);
  TestBed.tick();
  await vi.advanceTimersByTimeAsync(0);
}

async function render(path: string): Promise<void> {
  TestBed.configureTestingModule({
    providers: [
      appConfig.providers,
      { provide: Session, useValue: session },
      { provide: FETCH, useValue: dispatcher.fetch },
      {
        provide: BROWSER,
        useValue: { href: () => origin + path, assign: () => undefined },
      },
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

const handedOver = (number = 42) => ({
  ...item(number, 'handover'),
  title: 'Add a <basket>',
  pull: 57,
  handover_reason: 'checks red',
  can_give_back: true,
});

const sent = () => dispatcher.requests.filter((r) => r.url.pathname === '/v1/give-back');
const button = (text: string, within: ParentNode = element) =>
  [...within.querySelectorAll('button')].find((b) => b.textContent!.trim() === text);
const offer = () => button('Give back to partition');
const dialog = () => document.querySelector<HTMLElement>('[role="dialog"]');
const dialogText = () => dialog()!.textContent!.replace(/\s+/g, ' ');
const answer = () => element.querySelector('app-give-back [role="status"]')!;

async function ask(): Promise<void> {
  offer()!.focus();
  offer()!.click();
  await settle(1);
}

async function confirm(): Promise<void> {
  await ask();
  button('Give back', dialog()!)!.click();
  await settle(1);
}

describe.each([
  ['the page of an item', '/items/acme/shop/42', ''],
  ['the row of "Needs you"', '/', 'acme/shop #42: '],
])('Give back to partition on %s', (_, path, about) => {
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
    dispatcher = new Dispatcher();
    session = new FakeSession();
    dispatcher.snapshot = state(16, { items: [handedOver()] });
    // The page of an item reads its past.
    dispatcher.itemParts = {
      0: Dispatcher.answer({
        version: 1,
        repo: 'acme/shop',
        number: 42,
        events: [],
        position: 16,
        more: false,
      }),
    };
  });

  afterEach(() => {
    TestBed.inject(Follower).stop();
    element.remove();
    vi.restoreAllMocks();
    vi.useRealTimers();
  });

  it.each([
    ['an operator, own item', ['operator'], 'alice', true],
    ['an operator and admin, the item of another', ['admin', 'operator'], 'bob', true],
    ['an operator, the item of another', ['operator'], 'bob', false],
    ['an admin alone', ['admin'], 'alice', false],
    ['no role', [], 'alice', false],
  ])('is offered to %s: %s', async (_, roles, user, offered) => {
    dispatcher.me = { user: 'alice', roles };
    dispatcher.snapshot = state(16, { items: [{ ...handedOver(), user }] });
    await render(path);

    expect(!!offer()).toBe(offered);
  });

  const permission = (allowed: boolean) => ({
    version: 1,
    repo: 'acme/shop',
    number: 42,
    may_change: false,
    body_sha256: 'abc',
    allowed,
    never: [],
    merged: [],
  });

  it.each([
    ['workflow_files', undefined, true],
    ['protected_path', undefined, true],
    ['protected_path', permission(false), true],
    ['protected_path', permission(true), false],
    ['workflow_files', permission(true), false],
    ['merge_failed', undefined, false],
  ])('says for %s whether the item will be handed over again', async (code, allowed, said) => {
    dispatcher.me = { user: 'alice', roles: ['operator'] };
    dispatcher.allowed = allowed;
    dispatcher.snapshot = state(16, { items: [{ ...handedOver(), handover_code: code }] });
    await render(path);

    await ask();

    expect(dialogText().includes('will be handed over again while pull request #57 changes')).toBe(
      said,
    );
  });

  it.each([
    { ...handedOver(), can_give_back: false },
    { ...handedOver(), can_give_back: undefined },
    { ...handedOver(), inactive: 'withdrawn' },
    { ...handedOver(), step: 'review' },
  ])('is not offered for an item that cannot be given back', async (shown) => {
    dispatcher.snapshot = state(16, { items: [shown] });
    await render(path);

    expect(offer()).toBeUndefined();
  });

  it.each([
    [handedOver(), 'a review of pull request #57', 'There is no pull request'],
    [{ ...handedOver(), pull: undefined }, 'starts a new implementation', 'a review of'],
  ])('says what happens next, with the focus on Cancel', async (shown, says, not) => {
    dispatcher.snapshot = state(16, { items: [shown] });
    await render(path);
    await ask();

    expect(dialogText()).toContain('Give back acme/shop #42 to partition?');
    expect(dialogText()).toContain('Add a <basket>');
    expect(dialogText()).toContain(says);
    expect(dialogText()).not.toContain(not);
    expect(document.activeElement!.textContent!.trim()).toBe('Cancel');
    expect(sent()).toHaveLength(0);
  });

  it('sends nothing on Cancel', async () => {
    await render(path);
    await ask();
    button('Cancel', dialog()!)!.click();
    await settle(1);

    expect(dialog()).toBeNull();
    expect(sent()).toHaveLength(0);
  });

  it('sends one request, and locks the button until the answer', async () => {
    let done!: (response: Response) => void;
    dispatcher.giveBacks.push(new Promise<Response>((resolve) => (done = resolve)));
    await render(path);
    await confirm();

    expect(offer()!.getAttribute('aria-busy')).toBe('true');
    offer()!.click();
    await settle(1);
    expect(dialog()).toBeNull();
    expect(sent()).toHaveLength(1);
    expect(sent()[0].init.method).toBe('POST');
    expect(JSON.parse(String(sent()[0].init.body))).toEqual({
      repo: 'acme/shop',
      number: 42,
    });

    const before = dispatcher.stateReads;
    done(Dispatcher.answer({ version: 1, repo: 'acme/shop', number: 42 }));
    await settle(1);
    expect(answer().textContent).toBe(`${about}Given back. partition goes on with it in a moment.`);
    expect(document.activeElement).toBe(answer());
    expect(dispatcher.stateReads).toBeGreaterThan(before);
    expect(sent()).toHaveLength(1);
  });

  it.each([
    [409, 'not_handed_over'],
    [409, 'handover_final'],
    [409, 'withdrawn'],
    [409, 'session_running'],
    [409, 'given_back_already'],
    [403, 'no_right'],
    [403, 'account_not_linked'],
  ])('says in a sentence why it is refused: %i %s', async (status, code) => {
    dispatcher.giveBacks.push(Dispatcher.answer({ error: code }, status));
    await render(path);
    await confirm();

    expect(giveBackRefusals[code]).toMatch(/^[A-Z].*\.$/);
    expect(answer().textContent).toBe(about + giveBackRefusals[code]);
  });

  it.each([
    [404, 'no_item', 'There is no such item, or you may not see it.'],
    [500, 'internal', 'The dispatcher failed, so it is not known'],
    [409, 'moon_phase', 'The dispatcher refused the give-back (status 409).'],
  ])('says what another answer means: %i %s', async (status, code, says) => {
    dispatcher.giveBacks.push(Dispatcher.answer({ error: code }, status));
    await render(path);
    await confirm();

    expect(answer().textContent).toContain(about + says);
  });

  it('keeps the sentence of a refusal when the item has left the list', async () => {
    dispatcher.giveBacks.push(Dispatcher.answer({ error: 'not_handed_over' }, 409));
    await render(path);
    await ask();
    dispatcher.snapshot = state(17, {
      items: [{ ...handedOver(), step: 'review' }],
    });
    button('Give back', dialog()!)!.click();
    await settle(1);

    expect(offer()).toBeUndefined();
    expect(answer().textContent).toBe(about + giveBackRefusals['not_handed_over']);
  });

  it('gives up a request without an answer, and sends nothing again', async () => {
    await render(path);
    // As fetch does, an answer that is still out fails when the request is aborted.
    dispatcher.giveBacks.push(new Promise<Response>(() => undefined));
    await confirm();
    await settle(giveBackWithin);

    expect(sent()).toHaveLength(1);
    expect(sent()[0].init.signal!.aborted).toBe(true);
    expect(answer().textContent).toContain(`${about}No answer came`);
  });

  it('says that the outcome is unknown when the connection breaks', async () => {
    dispatcher.giveBacks.push(new TypeError('connection reset'));
    await render(path);
    await confirm();

    expect(answer().textContent).toContain(`${about}No answer came, so it is not known`);
    expect(sent()).toHaveLength(1);
  });
});

describe('Give back to partition and the control room', () => {
  beforeEach(() => {
    vi.useFakeTimers({ now: Date.parse('2026-12-22T11:00:00Z') });
    window.matchMedia = (query: string) =>
      ({
        matches: false,
        media: query,
        addEventListener: () => undefined,
        removeEventListener: () => undefined,
      }) as unknown as MediaQueryList;
    vi.spyOn(HTMLElement.prototype, 'getClientRects').mockReturnValue([{}] as never);
    dispatcher = new Dispatcher();
    session = new FakeSession();
    dispatcher.snapshot = state(16, { items: [handedOver()] });
  });

  afterEach(() => {
    TestBed.inject(Follower).stop();
    element.remove();
    vi.restoreAllMocks();
    vi.useRealTimers();
  });

  const needs = () =>
    element.querySelector('section[aria-labelledby="needs"]')!.textContent!.replace(/\s+/g, ' ');

  it.each(['the next read', 'the stream'])(
    'takes the item out of "Needs you" without a reload, by %s',
    async (way) => {
      await render('/');
      expect(needs()).toContain('Add a <basket>');
      await confirm();
      // The dispatcher has not followed yet.
      expect(needs()).toContain('Add a <basket>');

      if (way === 'the stream') {
        dispatcher.stream.send(event(17, 'item.step_changed', { to: 'review' }));
        await settle(1);
      } else {
        dispatcher.snapshot = state(17, {
          items: [{ ...handedOver(), step: 'review' }],
        });
        await settle(15_000);
      }

      expect(needs()).toContain('Nothing needs you.');
      expect(needs()).toContain('acme/shop #42: Given back.');
    },
  );

  it('names the item of a button, and locks only that one', async () => {
    dispatcher.snapshot = state(16, { items: [handedOver(), handedOver(43)] });
    dispatcher.giveBacks.push(new Promise<Response>(() => undefined));
    await render('/');
    const buttons = () => [
      ...element.querySelectorAll<HTMLButtonElement>('app-rows button[aria-label]'),
    ];
    expect(buttons().map((b) => b.getAttribute('aria-label'))).toEqual([
      'Give back to partition: acme/shop #42',
      'Give back to partition: acme/shop #43',
    ]);
    // Outside of the link of the row.
    expect(element.querySelector('a button')).toBeNull();

    await confirm();

    expect(buttons().map((b) => b.getAttribute('aria-busy'))).toEqual(['true', null]);
  });
});
