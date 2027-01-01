import { TestBed } from '@angular/core/testing';
import { Router } from '@angular/router';
import { Dispatcher, FakeSession, origin, state } from '../../testing/dispatcher';
import { App } from '../app';
import { appConfig } from '../app.config';
import { BROWSER } from '../auth/browser';
import { Session } from '../auth/session';
import { FETCH } from '../data/api';
import { Follower } from '../data/follower';
import type { ReadRefineQuestion, ReadRefineRun } from '../data/read-refine';
import { refineQuestionsEvery } from './refine-questions';

let dispatcher: Dispatcher;
let element: HTMLElement;
/** What GET /v1/refine-questions answers now. */
let runs: ReadRefineRun[];
/** Answers of POST /v1/refine-answers, in order; without one they are recorded. */
let posts: (Response | Error)[];
let sent: unknown[];
let listFails: boolean;

const json = (body: unknown, status = 200) => new Response(JSON.stringify(body), { status });

const fetchOf: typeof fetch = async (input, init = {}) => {
  const path = new URL(String(input)).pathname;
  if (path === '/v1/refine-questions') {
    if (listFails) {
      throw new TypeError('lost');
    }
    return json({ version: 1, runs });
  }
  if (path === '/v1/refine-answers') {
    const body = JSON.parse(String(init.body));
    sent.push(body);
    const answer = posts.shift();
    if (answer instanceof Error) {
      throw answer;
    }
    return answer ?? json({ version: 1, repo: body.repo, run: body.run, questions: [] });
  }
  return dispatcher.fetch(input, init);
};

const question = (number: number, more: Partial<ReadRefineQuestion> = {}): ReadRefineQuestion => ({
  number,
  issue: 12,
  question: `Question text ${number}?`,
  options: ['one way', 'another way'],
  recommendation: 2,
  reason: 'it is shorter',
  pending: false,
  ...more,
});

const run = (more: Partial<ReadRefineRun> = {}): ReadRefineRun => ({
  repo: 'acme/shop',
  run: 3,
  collecting: 20,
  no_more_answers: false,
  comment_pending: false,
  issues: [{ issue: 12, title: 'A title', body: 'A body' }],
  questions: [question(1), question(2)],
  ...more,
});

async function settle(): Promise<void> {
  for (let i = 0; i < 3; i++) {
    await vi.advanceTimersByTimeAsync(1);
    TestBed.tick();
  }
}

async function render(path = '/intake'): Promise<void> {
  dispatcher.snapshot = state(10);
  TestBed.configureTestingModule({
    providers: [
      appConfig.providers,
      { provide: Session, useValue: new FakeSession() },
      { provide: FETCH, useValue: fetchOf },
      { provide: BROWSER, useValue: { href: () => origin + path, assign: () => undefined } },
    ],
  });
  const fixture = TestBed.createComponent(App);
  element = fixture.nativeElement as HTMLElement;
  document.body.append(element);
  void TestBed.inject(Router).navigateByUrl(path);
  await vi.waitFor(() => expect(element.querySelector('app-refine-questions')).not.toBeNull());
  await settle();
  await settle();
}

const clean = (e: Element) => e.textContent!.replace(/\s+/g, ' ').trim();
const cards = () => [...element.querySelectorAll('[data-run]')];
const card = () => cards()[0];
const asked = (n: number) => card().querySelector(`[data-question="${n}"]`)!;
const radios = (n: number) => [...asked(n).querySelectorAll<HTMLInputElement>('input[type=radio]')];
const own = (n: number) => asked(n).querySelector<HTMLTextAreaElement>('textarea')!;
const send = () => card().querySelector<HTMLButtonElement>('button.send')!;
const said = () => clean(card().querySelector('.said')!);

async function write(n: number, text: string): Promise<void> {
  own(n).value = text;
  own(n).dispatchEvent(new Event('input'));
  await settle();
}

async function pick(n: number, option: number): Promise<void> {
  radios(n)[option - 1].click();
  await settle();
}

async function readAgain(): Promise<void> {
  await vi.advanceTimersByTimeAsync(refineQuestionsEvery);
  await settle();
}

describe('the questions of refine runs on the page of the intake', () => {
  beforeEach(() => {
    vi.useFakeTimers({ shouldAdvanceTime: true });
    window.matchMedia = (query: string) =>
      ({
        matches: false,
        media: query,
        addEventListener: () => undefined,
        removeEventListener: () => undefined,
      }) as unknown as MediaQueryList;
    dispatcher = new Dispatcher();
    runs = [run()];
    posts = [];
    sent = [];
    listFails = false;
  });

  afterEach(() => {
    TestBed.inject(Follower).stop();
    element.remove();
    vi.useRealTimers();
  });

  it('shows a card per run with the questions, their options and the recommendation', async () => {
    runs = [run({ questions: [question(1, { unclear: 'which port' }), question(2)] })];

    await render();

    expect(cards()).toHaveLength(1);
    expect(clean(card())).toContain('refine run 3 of acme/shop');
    expect(card().querySelector('a.collecting')!.getAttribute('href')).toBe(
      'https://github.com/acme/shop/issues/20',
    );
    expect(clean(asked(1))).toContain('Question 1 about #12');
    expect(asked(1).querySelector('a.about')!.getAttribute('href')).toBe(
      'https://github.com/acme/shop/issues/12',
    );
    expect(clean(asked(1))).toContain('Question text 1?');
    expect(clean(asked(1))).toContain('Still unclear: which port');
    expect(clean(asked(1))).toContain('another way (recommended)');
    expect(clean(asked(1))).not.toContain('one way (recommended)');
    expect(clean(asked(1))).toContain('Recommended because: it is shorter');
    expect(asked(2).querySelector('.unclear')).toBeNull();
  });

  it('has no card without an open question', async () => {
    runs = [run({ questions: [] })];

    await render();

    expect(cards()).toHaveLength(0);
  });

  it('opens the proposed text of an issue, and of each part of a split', async () => {
    runs = [
      run({
        issues: [
          {
            issue: 12,
            title: 'A title',
            body: 'A body',
            parts: [
              { title: 'First', body: 'first body', blockers: null },
              { title: 'Second', body: 'second body', blockers: ['part 1'] },
            ],
          },
        ],
      }),
    ];

    await render();

    const details = card().querySelector('details')!;
    expect(details.open).toBe(false);
    expect(clean(details)).toContain('A title');
    expect(clean(details)).toContain('A body');
    expect(clean(details)).toContain('Part 1: First');
    expect(clean(details)).toContain('second body');
    expect(clean(details)).toContain('Blocked by part 1');
  });

  it('shows all texts as text, with invisible characters written out', async () => {
    const odd = '<b>x</b>\u202e';
    runs = [
      run({
        issues: [{ issue: 12, title: odd, body: odd }],
        questions: [question(1, { question: odd, options: [odd, 'b'], reason: odd, unclear: odd })],
      }),
    ];

    await render();

    expect(card().querySelector('b')).toBeNull();
    expect(card().textContent).not.toContain('\u202e');
    for (const selector of ['.asked', '.unclear', '.reason', 'h4', 'pre', 'label span']) {
      expect(clean(card().querySelector(selector)!)).toContain('<b>x</b>\\u{202E}');
    }
  });

  it('chooses nothing beforehand and sends the chosen and written answers together', async () => {
    await render();

    expect([...radios(1), ...radios(2)].some((r) => r.checked)).toBe(false);
    expect(send().disabled).toBe(true);
    expect(clean(send())).toBe('Send 0 answers');

    await pick(1, 1);
    expect(clean(send())).toBe('Send 1 answer');
    await write(2, 'Port 8080');
    expect(clean(send())).toBe('Send 2 answers');
    send().click();
    await settle();

    expect(sent).toEqual([
      {
        repo: 'acme/shop',
        run: 3,
        answers: [
          { question: 1, option: 1 },
          { question: 2, text: 'Port 8080' },
        ],
      },
    ]);
  });

  it('takes either an option or a text of a question, and a choice can be cleared', async () => {
    await render();

    await write(1, 'mine');
    await pick(1, 2);
    expect(own(1).value).toBe('');
    await write(1, 'mine again');
    expect(radios(1).some((r) => r.checked)).toBe(false);
    await pick(1, 2);
    asked(1).querySelector<HTMLButtonElement>('button.clear')!.click();
    await settle();

    expect(radios(1).some((r) => r.checked)).toBe(false);
    expect(send().disabled).toBe(true);
  });

  it('says when the answers are worked in and marks them until the list has the result', async () => {
    await render();
    await pick(1, 1);
    // Until a new read, the page itself knows what was sent.
    listFails = true;

    send().click();
    await settle();

    expect(said()).toBe(
      '1 answer was sent. A session works the answers in about 2 minutes after the last one.',
    );
    expect(asked(1).querySelector('.answered')).not.toBeNull();
    expect(asked(2).querySelector('.answered')).toBeNull();
    // They can be answered anew.
    expect(radios(1)).toHaveLength(2);
    expect(radios(1)[0].checked).toBe(false);

    listFails = false;
    runs = [run({ questions: [question(1, { pending: true }), question(2)] })];
    await readAgain();
    expect(asked(1).querySelector('.answered')).not.toBeNull();

    runs = [run({ questions: [question(1, { unclear: 'still' }), question(2)] })];
    await readAgain();
    expect(asked(1).querySelector('.answered')).toBeNull();
  });

  it.each([
    [
      'a refusal',
      () => json({ error: 'question_not_open' }, 409),
      'A question is answered already or not open. Nothing was recorded.',
    ],
    [
      'a lost connection',
      () => new TypeError('lost'),
      'No answer came, so it is not known whether the answers were recorded. What you typed stays.',
    ],
  ])('says %s in words and keeps what was typed', async (_, answer, words) => {
    await render();
    await write(2, 'typed');
    posts = [answer()];

    send().click();
    await settle();

    expect(said()).toBe(words);
    expect(own(2).value).toBe('typed');
    expect(send().disabled).toBe(false);
  });

  it.each([
    ['run_over', () => json({ error: 'run_over' }, 409), 'This refine run is closed or discarded.'],
    [
      'question_not_open',
      () => json({ error: 'question_not_open' }, 409),
      'A question is answered already or not open. Nothing was recorded.',
    ],
    [
      'a lost connection',
      () => new TypeError('lost'),
      'No answer came, so it is not known whether the answers were recorded. What you typed stays.',
    ],
  ])('keeps words and answers when the run leaves the list after %s', async (_, answer, words) => {
    await render();
    await pick(1, 2);
    await write(2, 'typed');
    posts = [answer()];
    runs = [];

    send().click();
    await settle();
    await readAgain();

    expect(said()).toBe(words);
    expect([...card().querySelectorAll('.left .typed')].map(clean)).toEqual([
      'another way',
      'typed',
    ]);
    expect(clean(card())).toContain('Question 2: Question text 2?');
    expect(card().querySelector('input, textarea, button.send')).toBeNull();
  });

  it('keeps the answer to a question that leaves the card after a refusal', async () => {
    await render();
    await write(2, 'typed');
    posts = [json({ error: 'question_not_open' }, 409)];
    runs = [run({ questions: [question(1)] })];

    send().click();
    await settle();

    expect(clean(card().querySelector('.left .typed')!)).toBe('typed');
    expect(asked(1).querySelector('textarea')).not.toBeNull();
  });

  it('shows what was typed when the run takes no more answers', async () => {
    await render();
    await write(2, 'typed');
    posts = [json({ error: 'no_more_answers' }, 409)];
    runs = [run({ no_more_answers: true })];

    send().click();
    await settle();

    expect(said()).toBe('This run takes no more answers.');
    expect(clean(card().querySelector('.left .typed')!)).toBe('typed');
  });

  it('keeps what was typed over a new read, also one that fails', async () => {
    await render();
    await write(2, 'typed');
    await pick(1, 2);

    runs = [run({ comment_pending: true })];
    await readAgain();
    expect(clean(card())).toContain('A comment in the collecting issue is not worked in yet.');
    expect(own(2).value).toBe('typed');
    expect(radios(1)[1].checked).toBe(true);

    listFails = true;
    await readAgain();
    expect(own(2).value).toBe('typed');
    expect(clean(element.querySelector('app-refine-questions [role=alert]')!)).toContain(
      'what is shown may be old',
    );
  });

  it('shows the questions without fields to who may not answer', async () => {
    dispatcher.me = { user: 'alice', roles: [] };

    await render();

    expect(clean(asked(1))).toContain('another way (recommended)');
    expect(card().querySelector('input, textarea, button.send')).toBeNull();
  });

  it('says that a run takes no more answers and has no fields', async () => {
    runs = [run({ no_more_answers: true })];

    await render();

    expect(clean(card())).toContain('This run takes no more answers.');
    expect(card().querySelector('input, textarea, button.send')).toBeNull();
  });

  it('narrows the cards by the repository filter', async () => {
    runs = [run(), run({ repo: 'acme/mobile', run: 1 })];

    await render('/intake?repo=acme%2Fmobile');

    expect(cards().map((c) => c.getAttribute('data-run'))).toEqual(['acme/mobile#1']);
  });
});
