import { TestBed } from '@angular/core/testing';
import { Router } from '@angular/router';
import { Dispatcher, FakeSession, origin, state } from '../../testing/dispatcher';
import { App } from '../app';
import { appConfig } from '../app.config';
import { BROWSER } from '../auth/browser';
import { Session } from '../auth/session';
import { FETCH } from '../data/api';
import { Follower } from '../data/follower';
import type { ReadListedIssue } from '../data/read';
import { markLabel, outcomeWords } from './handover';
import { openIssuesEvery } from './open-issues';

let dispatcher: Dispatcher;
let element: HTMLElement;

async function settle(): Promise<void> {
  for (let i = 0; i < 12; i++) {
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
  await vi.waitFor(() => expect(element.querySelector('app-intake-page')).not.toBeNull());
  await settle();
}

const listed = (number: number, labels: string[] = []): ReadListedIssue => ({
  number,
  title: `Issue ${number}`,
  labels,
  created_at: '2026-12-20T10:00:00Z',
  refine: false,
});

const clean = (e: Element) => e.textContent!.replace(/\s+/g, ' ').trim();
const q = <T extends Element = HTMLElement>(selector: string) =>
  document.querySelector<T>(selector);
const box = (number: number) => q<HTMLInputElement>(`[data-open="${number}"] input`)!;
const allShown = () => q<HTMLInputElement>('input[name="all-shown"]')!;
const dialog = () => q('[role="dialog"]');
const confirm = () => q<HTMLButtonElement>('[role="dialog"] button.ready')!;
const result = (number: number) => clean(q(`[data-result="${number}"]`)!);
const posts = () => dispatcher.requests.filter((r) => r.init.method === 'POST');
const sent = () => posts().map((r) => JSON.parse(String(r.init.body)) as Record<string, unknown>);

async function click(target: HTMLElement): Promise<void> {
  target.click();
  await settle();
}

async function type(value: string): Promise<void> {
  const input = q<HTMLInputElement>('app-open-issues input[name="text"]')!;
  input.value = value;
  input.dispatchEvent(new Event('input'));
  await settle();
}

/** The answers of the reads of the texts, one per issue, each with its own title and hash. */
const texts = (...numbers: number[]) =>
  dispatcher.openIssueReads.push(
    ...numbers.map((number) =>
      Dispatcher.answer({
        ...dispatcher.openIssue,
        number,
        title: `Title ${number}`,
        body: `Text ${number}\u200b`,
        body_sha256: String(number).repeat(32),
      }),
    ),
  );

/** Selects the issues and opens the dialog. */
async function review(...numbers: number[]): Promise<void> {
  for (const number of numbers) {
    await click(box(number));
  }
  await click(q('button.hand-selected')!);
}

describe('the handover of several issues on the page of the intake', () => {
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
    dispatcher.openIssues.issues = [listed(61), listed(62, ['bug']), listed(63)];
  });

  afterEach(() => {
    TestBed.inject(Follower).stop();
    element.remove();
    document.querySelectorAll('[role="dialog"]').forEach((e) => e.remove());
    vi.useRealTimers();
  });

  it('selects all that the filter shows and keeps what a filter hides', async () => {
    await render();
    await click(box(61));
    await type('#62');

    await click(allShown());

    expect(clean(q('.selection .count')!)).toBe('2 selected, 1 of them hidden by the filter');
    await type('');
    expect([61, 62, 63].map((n) => box(n).checked)).toEqual([true, true, false]);
    expect(allShown().indeterminate).toBe(true);
    await click(allShown());
    expect(clean(q('.selection .count')!)).toBe('3 selected');
    await click(allShown());
    expect(q('button.hand-selected')).toBeNull();
    await click(box(63));
    await click(q('button.clear-selection')!);
    expect(box(63).checked).toBe(false);
  });

  it('forgets the selection of an issue that left the list', async () => {
    await render();
    await click(box(61));
    await click(box(62));

    for (const issues of [[listed(62)], [listed(61), listed(62)]]) {
      dispatcher.openIssues = { ...dispatcher.openIssues, issues };
      await vi.advanceTimersByTimeAsync(openIssuesEvery);
      await settle();
    }

    expect([box(61).checked, box(62).checked]).toEqual([false, true]);
  });

  it('clears the selection with another repository', async () => {
    await render();
    await click(box(61));

    await TestBed.inject(Router).navigateByUrl('/intake?repo=acme%2Fmobile');
    await settle();
    await TestBed.inject(Router).navigateByUrl('/intake?repo=acme%2Fshop');
    await settle();

    expect(box(61).checked).toBe(false);
  });

  it('has no selection without the right to hand over', async () => {
    dispatcher.me = { user: 'alice', roles: [] };

    await render();

    expect(q('[data-open="61"]')).not.toBeNull();
    expect(q('app-open-issues li input, input[name="all-shown"]')).toBeNull();
  });

  it('shows number, title and text of each selected issue and sends nothing by itself', async () => {
    texts(61, 62);
    await render();

    await review(61, 62);

    const sections = [...dialog()!.querySelectorAll('[data-selected]')];
    expect(sections.map((s) => clean(s.querySelector('h3')!))).toEqual([
      '#61 Title 61',
      '#62 Title 62',
    ]);
    expect(sections[0].querySelector('pre')!.textContent).toBe('Text 61\\u{200B}');
    expect(clean(dialog()!)).toContain('Hand over 2 issues of acme/shop to partition?');
    expect(clean(confirm())).toBe('Mark 2 issues as ready');
    await click(q('[role="dialog"] button.cancel')!);
    expect(posts()).toHaveLength(0);
  });

  it('sends one request per issue and names each result, also after a refusal', async () => {
    texts(61, 62, 63);
    dispatcher.readies.push(
      Dispatcher.answer({ error: 'already_item' }, 409),
      new TypeError('offline') as unknown as Response,
      Dispatcher.answer({
        mark: 'pending',
        skip_labels: ['interactive'],
        blockers: ['acme/shop#3'],
        requires: ['acme/shop@M001'],
      }),
    );
    await render();
    await review(61, 62, 63);

    await click(confirm());

    expect(posts().map((r) => r.url.pathname)).toEqual(['/v1/ready', '/v1/ready', '/v1/ready']);
    expect(sent()[1]).toEqual({
      repo: 'acme/shop',
      number: 62,
      title: 'Title 62',
      body_sha256: '62'.repeat(32),
    });
    expect(result(61)).toContain('acme/shop#61: partition has this issue as an item already.');
    expect(result(62)).toContain('No answer came');
    for (const words of ['not written yet', 'interactive', 'acme/shop#3', 'acme/shop@M001']) {
      expect(result(63)).toContain(words);
    }
  });

  it('shows a changed text anew, hands it not over, and sends it when confirmed again', async () => {
    texts(61, 62);
    dispatcher.readies.push(
      Dispatcher.answer({ error: 'issue_changed' }, 409),
      Dispatcher.answer({
        mark: 'written',
        skip_labels: [],
        blockers: [],
        requires: [],
      }),
    );
    await render();
    await review(61, 62);
    dispatcher.openIssue = { ...dispatcher.openIssue, body: 'Another text.' };

    await click(confirm());

    expect(posts()).toHaveLength(2);
    expect(clean(dialog()!.querySelector('.notice')!)).toContain('#61 changed on GitHub');
    expect(dialog()!.querySelectorAll('[data-selected]')).toHaveLength(1);
    expect(dialog()!.querySelector('pre')!.textContent).toBe('Another text.');
    expect(clean(confirm())).toBe('Mark 1 issue as ready');
    expect(result(61)).toContain('Nothing was handed over');
    expect(result(62)).toContain('The ready mark is written.');

    await click(confirm());

    expect(posts()).toHaveLength(3);
    expect(result(61)).toContain('The ready mark is written.');
    expect(result(62)).toContain('The ready mark is written.');
  });

  it('names an issue whose text cannot be read and does not send it', async () => {
    dispatcher.openIssueReads.push(Dispatcher.answer({ error: 'issue_closed' }, 409));
    await render();
    await review(61, 62);

    expect(clean(dialog()!.querySelector('[data-selected="61"]')!)).toContain('issue is closed');
    expect(clean(confirm())).toBe('Mark 1 issue as ready');
    await click(confirm());

    expect(sent().map((s) => s['number'])).toEqual([62]);
    expect(result(61)).toContain('Not handed over: This issue is closed.');
  });

  describe('of refined issues', () => {
    const refinedOnly = () => q<HTMLInputElement>('input[name="refined-only"]')!;
    const shown = () =>
      [...document.querySelectorAll('[data-open]')].map((e) => Number(e.getAttribute('data-open')));
    const refined = (number: number): ReadListedIssue => ({
      ...listed(number),
      refined: true,
    });
    const read = (number: number, body: string, changes?: string) =>
      Dispatcher.answer({
        ...dispatcher.openIssue,
        number,
        title: `Title ${number}`,
        body,
        body_sha256: body.length.toString().repeat(32),
        refined: changes ? { at: '2026-12-21T10:00:00Z', body_changes: changes } : undefined,
      });

    beforeEach(() => {
      dispatcher.openIssues = {
        ...dispatcher.openIssues,
        issues: [refined(1), listed(2), refined(3)],
      };
    });

    it('are marked, filtered and selected, and another repository clears the filter', async () => {
      await render();

      expect(clean(q('[data-open="1"]')!)).toContain('Refined');
      expect(clean(q('[data-open="2"]')!)).not.toContain('Refined');
      await click(refinedOnly());
      expect(shown()).toEqual([1, 3]);
      await click(allShown());
      expect(clean(q('app-open-issues .count')!)).toBe('2 selected');

      await TestBed.inject(Router).navigateByUrl('/intake?repo=acme%2Fother');
      await settle();
      expect(refinedOnly().checked).toBe(false);
    });

    it('show their changes above the text, and those of the new text after an edit', async () => {
      await render();
      dispatcher.openIssueReads.push(read(1, 'first', '+first'), read(3, 'third', '+third'));
      dispatcher.readies.push(Dispatcher.answer({ error: 'issue_changed' }, 409));
      await review(1, 3);

      const section = q('[data-selected="1"]')!;
      expect([...section.querySelectorAll('pre')].map(clean)).toEqual(['+first', 'first']);

      dispatcher.openIssueReads.push(read(1, 'edited'));
      await click(confirm());

      expect([...q('[data-selected="1"]')!.querySelectorAll('pre')].map(clean)).toEqual(['edited']);
      expect(q('app-refinement-changes')).toBeNull();
      expect(posts()).toHaveLength(2);
    });
  });
});

describe('the words of a handover of several issues', () => {
  it('names the number on the button', () => {
    expect(markLabel(1)).toBe('Mark 1 issue as ready');
    expect(markLabel(3)).toBe('Mark 3 issues as ready');
  });

  it('says for a failed request whether something may have been handed over', () => {
    expect(outcomeWords({ kind: 'signed_out' })).toContain('Nothing was handed over');
    expect(outcomeWords({ kind: 'unanswered' })).toContain('not known whether');
    expect(outcomeWords({ kind: 'refused', status: 500, error: '' })).toContain('not known');
    expect(outcomeWords({ kind: 'refused', status: 400, error: 'x' })).toContain('status 400');
  });
});
