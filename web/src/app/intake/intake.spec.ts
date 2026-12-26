import { TestBed } from '@angular/core/testing';
import { Router } from '@angular/router';
import { Dispatcher, FakeSession, origin, state } from '../../testing/dispatcher';
import { App } from '../app';
import { appConfig } from '../app.config';
import { BROWSER } from '../auth/browser';
import { Session } from '../auth/session';
import { FETCH } from '../data/api';
import { Follower } from '../data/follower';
import type { ReadIntake, ReadIntakeIssue } from '../data/read';
import { intakeEvery } from './intake-page';

let dispatcher: Dispatcher;
let element: HTMLElement;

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
      { provide: FETCH, useValue: dispatcher.fetch },
      {
        provide: BROWSER,
        useValue: { href: () => origin + path, assign: () => undefined },
      },
    ],
  });
  const fixture = TestBed.createComponent(App);
  element = fixture.nativeElement as HTMLElement;
  document.body.append(element);
  void TestBed.inject(Router).navigateByUrl(path);
  await settle();
  await settle();
}

const entry = (number: number, more: Partial<ReadIntakeIssue> = {}): ReadIntakeIssue => ({
  repo: 'acme/shop',
  number,
  user: 'alice',
  title: `Issue ${number}`,
  created_at: '2026-12-20T10:00:00Z',
  read_at: '2026-12-22T09:59:00Z',
  code: 'no_mark',
  ...more,
});

const intake = (issues: ReadIntakeIssue[], unread: string[] = []): ReadIntake => ({
  version: 1,
  read_at: '2026-12-22T10:00:00Z',
  issues,
  unread_repos: unread,
});

const clean = (e: Element) => e.textContent!.replace(/\s+/g, ' ').trim();
const page = () => element.querySelector('app-intake-page')!;
const card = (repo: string) => element.querySelector(`[data-repo="${repo}"]`)!;
const row = (number: number) => element.querySelector(`[data-issue="${number}"]`)!;
const reads = () => dispatcher.requests.filter((r) => r.url.pathname === '/v1/intake').length;

describe('the page of the intake', () => {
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
  });

  afterEach(() => {
    TestBed.inject(Follower).stop();
    element.remove();
    vi.useRealTimers();
  });

  it('lists by repository with title, reason, age and a link to the issue', async () => {
    dispatcher.intake = intake([
      entry(7, { repo: 'acme/mobile', code: 'blocked' }),
      entry(3),
      entry(5, { code: 'skip_label' }),
    ]);

    await render();

    const repos = [...element.querySelectorAll('[data-repo]')].map((e) =>
      e.getAttribute('data-repo'),
    );
    expect(repos).toEqual(['acme/mobile', 'acme/shop']);
    expect(card('acme/shop').querySelectorAll('[data-issue]')).toHaveLength(2);
    expect(clean(row(3))).toContain('#3 Issue 3');
    expect(clean(row(3))).toContain('It has no ready mark');
    expect(clean(row(3))).toContain('Opened 2 d ago');
    expect(row(3).querySelector('a.title')!.getAttribute('href')).toBe(
      'https://github.com/acme/shop/issues/3',
    );
  });

  it('shows an issue without a title by its number, and no age without one', async () => {
    dispatcher.intake = intake([
      entry(9, { title: undefined, created_at: undefined, code: 'proposal' }),
    ]);

    await render();

    expect(clean(row(9).querySelector('a.title')!)).toBe('#9');
    expect(clean(row(9))).toContain('Age unknown');
  });

  it.each(['proposal', 'no_mark', 'mark_outdated'] as const)(
    'names the command to copy for %s, and says that it asks first',
    async (code) => {
      const written: string[] = [];
      Object.defineProperty(navigator, 'clipboard', {
        configurable: true,
        value: { writeText: async (text: string) => void written.push(text) },
      });
      dispatcher.intake = intake([entry(3, { code })]);
      await render();

      expect(clean(row(3).querySelector('.command code')!)).toBe(
        'partition issue ready acme/shop#3',
      );
      expect(clean(row(3))).toContain('It shows the text and asks first.');
      row(3).querySelector<HTMLButtonElement>('.command [aria-label^="Copy"]')!.click();
      await settle();
      expect(written).toEqual(['partition issue ready acme/shop#3']);
      expect(clean(page().querySelector('.copied')!)).toBe(
        'Copied: partition issue ready acme/shop#3',
      );
    },
  );

  it('says so when copying fails', async () => {
    Object.defineProperty(navigator, 'clipboard', {
      configurable: true,
      value: { writeText: async () => Promise.reject(new Error('denied')) },
    });
    dispatcher.intake = intake([entry(3)]);
    await render();

    row(3).querySelector<HTMLButtonElement>('.command [aria-label^="Copy"]')!.click();
    await settle();

    expect(clean(page().querySelector('.copied')!)).toContain('Copying failed');
  });

  it.each([
    ['skip_label', 'until the label is removed'],
    ['blocked', 'until every blocker is closed'],
    ['requires', 'until what the line names is there'],
    ['kind_refused', 'until a person corrects what the comment on the issue names'],
  ] as const)('says what ends the wait of %s, without a command', async (code, ends) => {
    dispatcher.intake = intake([entry(3, { code })]);

    await render();

    expect(clean(row(3))).toContain(ends);
    expect(row(3).querySelector('.command')).toBeNull();
    expect(clean(row(3))).not.toContain('partition issue ready');
    expect(clean(row(3))).not.toContain('asks first');
  });

  it('shows a code it does not know as it is, without a command', async () => {
    dispatcher.intake = intake([entry(3, { code: 'new_code' as ReadIntakeIssue['code'] })]);

    await render();

    expect(clean(row(3).querySelector('.reason')!)).toBe('new_code');
    expect(row(3).querySelector('.command')).toBeNull();
  });

  it('names a repository that was not read completely yet', async () => {
    dispatcher.intake = intake([entry(3)], ['acme/shop', 'acme/mobile']);

    await render();

    for (const repo of ['acme/shop', 'acme/mobile']) {
      expect(clean(card(repo))).toContain('Not read completely yet');
    }
    expect(clean(page())).not.toContain('Nothing waits');
  });

  it('says that nothing waits', async () => {
    await render();

    expect(clean(page())).toContain('Nothing waits.');
  });

  it('narrows to the repository of the address', async () => {
    dispatcher.intake = intake([entry(3), entry(7, { repo: 'acme/mobile' })]);

    await render('/intake?repo=acme%2Fmobile');

    expect(element.querySelectorAll('[data-repo]')).toHaveLength(1);
    expect(card('acme/mobile')).not.toBeNull();
  });

  it('reads the list again on its interval', async () => {
    await render();
    dispatcher.intake = intake([entry(3)]);
    const before = reads();

    await vi.advanceTimersByTimeAsync(intakeEvery);
    await settle();

    expect(reads()).toBe(before + 1);
    expect(row(3)).not.toBeNull();
  });

  it('says that a dispatcher without the endpoint has no list', async () => {
    dispatcher.intakeReads.push(Dispatcher.answer({ error: 'not found' }, 404));

    await render();

    expect(clean(page())).toContain('This dispatcher has no intake list');
    expect(clean(page())).not.toContain('Nothing waits');
    expect(clean(page())).not.toContain('Reading');
  });

  it.each([
    ['an error status', () => Dispatcher.answer({}, 500)],
    ['no answer', () => new TypeError('offline')],
    ['no JSON', () => new Response('<html>', { status: 200 })],
  ])('says in words that the read failed with %s', async (_, answer) => {
    dispatcher.intakeReads.push(answer());

    await render();

    expect(clean(page().querySelector('[role="alert"]')!)).toBe('The intake cannot be read.');
    expect(clean(page())).not.toContain('Nothing waits');
  });

  it('keeps what it showed when a later read fails, and says that it may be old', async () => {
    dispatcher.intake = intake([entry(3)]);
    await render();
    dispatcher.intakeReads.push(Dispatcher.answer({}, 500));

    await vi.advanceTimersByTimeAsync(intakeEvery);
    await settle();

    expect(row(3)).not.toBeNull();
    expect(clean(page().querySelector('[role="alert"]')!)).toContain('may be old');
  });
});
