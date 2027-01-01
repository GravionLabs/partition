import { TestBed } from '@angular/core/testing';
import { Router } from '@angular/router';
import { Dispatcher, FakeSession, origin, state } from '../../testing/dispatcher';
import { App } from '../app';
import { appConfig } from '../app.config';
import { BROWSER } from '../auth/browser';
import { Session } from '../auth/session';
import { FETCH } from '../data/api';
import { Follower } from '../data/follower';
import type { ReadListedIssue, ReadSetting } from '../data/read';
import { pick } from '../../testing/select';
import { readyWords, refineWhen, visible } from './handover';
import { filterIssues } from './open-issues';

let dispatcher: Dispatcher;
let element: HTMLElement;

async function settle(): Promise<void> {
  for (let i = 0; i < 6; i++) {
    await vi.advanceTimersByTimeAsync(1);
    TestBed.tick();
  }
}

async function render(path = '/intake?repo=acme%2Fshop'): Promise<void> {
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
  // The chunk of the page is loaded first.
  await vi.waitFor(() => expect(element.querySelector('app-intake-page')).not.toBeNull());
  await settle();
  await settle();
}

const listed = (number: number, more: Partial<ReadListedIssue> = {}): ReadListedIssue => ({
  number,
  title: `Issue ${number}`,
  labels: [],
  created_at: '2026-12-20T10:00:00Z',
  refine: false,
  ...more,
});

const settings = (value: object): ReadSetting => ({
  name: 'repository',
  repo: 'acme/shop',
  revision: 1,
  value: { on: true, user: 'alice', ...value },
});

const clean = (e: Element) => e.textContent!.replace(/\s+/g, ' ').trim();
const q = <T extends Element = HTMLElement>(selector: string) =>
  document.querySelector<T>(selector);
const open = (number: number) => q(`[data-open="${number}"]`);
const openNumbers = () =>
  [...element.querySelectorAll('[data-open]')].map((e) => Number(e.getAttribute('data-open')));
const dialog = () => q('[role="dialog"]');
const answer = () => clean(q('app-hand-to-partition .answer')!);
const button = (name: 'ready' | 'refine') => q<HTMLButtonElement>(`[role="dialog"] button.${name}`);
const posts = () => dispatcher.requests.filter((r) => r.init.method === 'POST');
const asked = (path: string) => dispatcher.requests.filter((r) => r.url.pathname === path);

async function handOver(number: number): Promise<void> {
  open(number)!.querySelector<HTMLButtonElement>('button.hand-over')!.click();
  await settle();
}

async function press(name: 'ready' | 'refine'): Promise<void> {
  button(name)!.click();
  await settle();
}

async function type(value: string): Promise<void> {
  const input = q<HTMLInputElement>('app-open-issues input[name="text"]')!;
  input.value = value;
  input.dispatchEvent(new Event('input'));
  await settle();
}

describe('the handover of an issue on the page of the intake', () => {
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
    dispatcher.openIssues.issues = [
      listed(61, { title: 'Remember the basket', labels: ['enhancement'] }),
      listed(62, { title: 'Crash at checkout', labels: ['bug'], refine: true }),
    ];
  });

  afterEach(() => {
    TestBed.inject(Follower).stop();
    element.remove();
    document.querySelectorAll('[role="dialog"]').forEach((e) => e.remove());
    vi.useRealTimers();
  });

  it('lists the open issues of the chosen repository and filters them by text and label', async () => {
    await render();

    expect(asked('/v1/open-issues')[0].url.searchParams.get('repo')).toBe('acme/shop');
    expect(openNumbers()).toEqual([61, 62]);
    expect(clean(open(62)!)).toContain('waits for the refinement');

    await type('BASKET');
    expect(openNumbers()).toEqual([61]);
    await type('#62');
    expect(openNumbers()).toEqual([62]);
    await type('nothing');
    expect(openNumbers()).toEqual([]);
    expect(clean(q('app-open-issues')!)).toContain('No issue passes the filter.');
  });

  it('offers a repository that is granted to an operator, not its user', async () => {
    dispatcher.me = {
      user: 'carol',
      roles: ['operator'],
      repos: ['acme/shop'],
    };
    dispatcher.settings = [];
    await render('/intake');

    expect(asked('/v1/open-issues')[0].url.searchParams.get('repo')).toBe('acme/shop');
    expect(open(61)!.querySelector('button.hand-over')).not.toBeNull();
  });

  it('shows the issues with the chosen label only', async () => {
    await render();

    await pick('label', 'bug', settle);

    expect(openNumbers()).toEqual([62]);
  });

  it('asks for a repository when several are known and none is chosen', async () => {
    dispatcher.settings = [settings({}), { ...settings({}), repo: 'acme/mobile' }];

    await render('/intake');

    expect(clean(element)).toContain('Choose a repository above');
    expect(asked('/v1/open-issues')).toHaveLength(0);
  });

  it('offers a repository that has nothing in partition yet', async () => {
    dispatcher.settings = [settings({})];

    await render('/intake');

    expect(openNumbers()).toEqual([61, 62]);
  });

  it.each([
    ['no_repo', 'takes no new items'],
    ['no_github', 'no GitHub App'],
    ['', 'older version'],
  ])('says why there is no list for %s', async (error, words) => {
    dispatcher.openIssueLists.push(Dispatcher.answer({ error }, 404));

    await render();

    expect(clean(q('app-open-issues [role="alert"]')!)).toContain(words);
  });

  it('says that the list cannot be read', async () => {
    dispatcher.openIssueLists.push(Dispatcher.answer({ error: 'github_read_failed' }, 502));

    await render();

    expect(clean(q('app-open-issues [role="alert"]')!)).toBe('The open issues cannot be read.');
  });

  it('shows title and text first, with hidden characters written out, and asks', async () => {
    dispatcher.openIssue = {
      ...dispatcher.openIssue,
      title: 'Pay\u202etxt',
      body: 'a\u200bb\r\nc\u0007',
    };
    await render();

    await handOver(61);

    expect(clean(dialog()!.querySelector('h3')!)).toBe('Pay\\u{202E}txt');
    expect(dialog()!.querySelector('pre')!.textContent).toBe('a\\u{200B}b\nc\\u{0007}');
    expect(posts()).toHaveLength(0);
  });

  it('releases the text that was shown, not the written-out one, and says the mark is written', async () => {
    dispatcher.openIssue = { ...dispatcher.openIssue, title: 'Pay\u200b' };
    await render();
    await handOver(61);
    const lists = asked('/v1/open-issues').length;

    await press('ready');

    expect(posts()).toHaveLength(1);
    expect(JSON.parse(String(posts()[0].init.body))).toEqual({
      repo: 'acme/shop',
      number: 61,
      title: 'Pay\u200b',
      body_sha256: 'a'.repeat(64),
    });
    expect(answer()).toContain('acme/shop#61: The ready mark is written.');
    expect(answer()).toContain('No skip label, open blocker or unmet Requires: line');
    const after = asked('/v1/open-issues');
    expect(after.length).toBeGreaterThan(lists);
    expect(after.at(-1)!.url.searchParams.get('refresh')).toBe('true');
  });

  it('says that the mark is still to be written, and what holds the issue back', async () => {
    dispatcher.readies.push(
      Dispatcher.answer({
        mark: 'pending',
        skip_labels: ['interactive'],
        blockers: ['acme/shop#3'],
        requires: ['acme/shop@M001'],
      }),
    );
    await render();
    await handOver(61);

    await press('ready');

    expect(answer()).toContain('not written yet');
    expect(answer()).toContain('skip label (interactive)');
    expect(answer()).toContain('open blocker (acme/shop#3)');
    expect(answer()).toContain('not met (acme/shop@M001)');
    expect(answer()).not.toContain('holds it back');
  });

  it('shows a changed text anew and hands nothing over', async () => {
    dispatcher.readies.push(Dispatcher.answer({ error: 'issue_changed' }, 409));
    await render();
    await handOver(61);
    dispatcher.openIssue = { ...dispatcher.openIssue, body: 'Another text.' };

    await press('ready');

    expect(clean(dialog()!.querySelector('.notice')!)).toContain('changed on GitHub meanwhile');
    expect(clean(dialog()!.querySelector('.notice')!)).toContain('Nothing was handed over');
    expect(dialog()!.querySelector('pre')!.textContent).toBe('Another text.');
    expect(answer()).toBe('');
    expect(posts()).toHaveLength(1);
  });

  it('offers nothing to release when the changed text cannot be read', async () => {
    dispatcher.readies.push(Dispatcher.answer({ error: 'issue_changed' }, 409));
    await render();
    await handOver(61);
    dispatcher.openIssueReads.push(Dispatcher.answer({ error: 'github_read_failed' }, 502));

    await press('ready');

    expect(dialog()!.querySelector('pre')).toBeNull();
    expect(button('ready')!.disabled).toBe(true);
    expect(clean(dialog()!.querySelector('.notice')!)).toContain('GitHub could not be read');
  });

  it.each([
    [Dispatcher.answer({ error: 'already_item' }, 409), 'as an item already'],
    [Dispatcher.answer({}, 500), 'it is not known whether'],
    [Dispatcher.answer({ error: 'x' }, 400), 'refused the change (status 400)'],
    [new TypeError('offline'), 'No answer came'],
  ])('says in words what became of a refused handover', async (response, words) => {
    dispatcher.readies.push(response as Response);
    await render();
    await handOver(61);

    await press('ready');

    expect(answer()).toContain(words);
  });

  it('offers Refine only where the refinement is switched on', async () => {
    await render();
    await handOver(61);

    expect(button('refine')).toBeNull();
    expect(button('ready')).not.toBeNull();
  });

  it('says when a refine run takes it, before and after the label is added', async () => {
    dispatcher.openIssue = { ...dispatcher.openIssue, refinement: true };
    dispatcher.settings = [settings({ refine_at: '07:00 Europe/Berlin' })];
    await render();
    await handOver(61);

    expect(clean(dialog()!.querySelector('.refine-when')!)).toContain('at 07:00 Europe/Berlin');

    await press('refine');

    expect(JSON.parse(String(posts()[0].init.body))).toEqual({
      repo: 'acme/shop',
      number: 61,
    });
    expect(answer()).toContain('The label partition:refine was added.');
    expect(answer()).toContain('at 07:00 Europe/Berlin');
  });

  it.each(['proposal', 'no_mark', 'mark_outdated'] as const)(
    'has the button beside the command for %s',
    async (code) => {
      dispatcher.intake = {
        ...dispatcher.intake,
        issues: [
          {
            repo: 'acme/shop',
            number: 3,
            user: 'alice',
            read_at: '2026-12-22T09:00:00Z',
            code,
          },
        ],
      };
      await render();

      q<HTMLButtonElement>('[data-issue="3"] .command button.hand-over')!.click();
      await settle();

      expect(asked('/v1/open-issue')[0].url.searchParams.get('number')).toBe('3');
      expect(dialog()!.querySelector('pre')).not.toBeNull();
    },
  );

  it.each([
    ['a person without a role', { user: 'alice', roles: [] }],
    ['a person with another role', { user: 'alice', roles: ['prompt_editor' as const] }],
  ])('shows no buttons to %s', async (_, me) => {
    dispatcher.me = me;
    dispatcher.intake = {
      ...dispatcher.intake,
      issues: [
        {
          repo: 'acme/shop',
          number: 3,
          user: 'alice',
          read_at: '2026-12-22T09:00:00Z',
          code: 'no_mark',
        },
      ],
    };

    await render();

    expect(openNumbers()).toEqual([61, 62]);
    expect(element.querySelector('button.hand-over')).toBeNull();
    expect(element.querySelector('[data-issue="3"] .command')).not.toBeNull();
  });
});

describe('the words of a handover', () => {
  it('narrows the open issues to a label', () => {
    const issues = dispatcher.openIssues.issues;
    expect(filterIssues(issues, '', 'bug').map((i) => i.number)).toEqual([62]);
    expect(filterIssues(issues, 'basket', 'bug')).toEqual([]);
    expect(filterIssues(issues, ' ', '').map((i) => i.number)).toEqual([61, 62]);
  });

  it('says when a refine run may take the issue for each way it starts', () => {
    const when = (value: object) => refineWhen([settings(value)], 'Acme/Shop');

    expect(when({})).toBe(
      'No refine run starts by itself: the next one takes it when started by the command partition refine start.',
    );
    expect(when({ refine_on_label: true })).toContain('10 minutes after the last refine label');
    expect(when({ refine_at: '07:00 UTC' })).toContain('at 07:00 UTC, once a day');
    expect(when({ refine_on_label: true, refine_at: '07:00 UTC' })).toContain(', or at 07:00 UTC');
    expect(refineWhen(null, 'acme/shop')).toContain('not known');
  });

  it('writes out what is not printable and keeps the rest', () => {
    expect(visible('ä 😀 e\u0301\t\n')).toBe('ä 😀 e\u0301\t\n');
    expect(visible('\u00a0\u{e0001}\r')).toBe('\\u{00A0}\\u{E0001}\\u{000D}');
  });

  it('says that nothing holds an issue back only when nothing is named', () => {
    const answer = {
      mark: 'written' as const,
      skip_labels: [],
      blockers: [],
      requires: [],
    };
    expect(readyWords(answer)).toContain('holds it back');
    expect(readyWords({ ...answer, blockers: ['a/b#1'] })).not.toContain('holds it back');
  });
});
