import { chooseRegion } from '../room/region';
import { TestBed } from '@angular/core/testing';
import { Router } from '@angular/router';
import { Dispatcher, FakeSession, item, origin, state } from '../../testing/dispatcher';
import { findings, recorded } from '../../testing/item-events';
import { App } from '../app';
import { appConfig } from '../app.config';
import { BROWSER } from '../auth/browser';
import { Session } from '../auth/session';
import { FETCH } from '../data/api';
import { Me } from '../data/me';
import { Follower } from '../data/follower';
import { StateStore } from '../data/state.store';
import type { ReadEvent } from '../data/read';
import { refusals, takeOverWithin } from './hand-over';
import logSearches from '../../testing/log-search.json';
import { retryAfter } from './item-events';

let dispatcher: Dispatcher;
let element: HTMLElement;
let session: FakeSession;

async function settle(ms = 0): Promise<void> {
  await vi.advanceTimersByTimeAsync(ms);
  TestBed.tick();
  await vi.advanceTimersByTimeAsync(0);
}

async function render(path = '/items/acme/shop/42'): Promise<void> {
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
  // The code of the page is loaded before the navigation ends.
  await TestBed.inject(Router).navigateByUrl(path);
  await settle(1);
}

const meReads = () => dispatcher.requests.filter((r) => r.url.pathname === '/v1/me').length;

const part = (events: ReadEvent[], position: number, more = false) =>
  Dispatcher.answer({ version: 1, repo: 'acme/shop', number: 42, events, position, more });

const page = () => element.querySelector('app-item')!.textContent!.replace(/\s+/g, ' ');
const entries = () =>
  [...element.querySelectorAll('[data-entry]')].map((e) => e.getAttribute('data-entry'));

const entry = (id: string) => element.querySelector<HTMLElement>(`[data-entry="${id}"]`)!;
/** The title of a session with the text of its tag. */
const said = (id: string) =>
  [...entry(id).querySelectorAll('.title > *')].map((e) => e.textContent!.trim()).join(' ');

/** A refused merge as one transition of five events, a second apart. */
const refusedMerge: ReadEvent[] = (
  [
    ['item.merge_requested', { pull: 57 }],
    ['item.merge_refused', { pull: 57, reason: 'workflow_files' }],
    ['item.step_changed', { from: 'merge', to: 'handover' }],
    ['tracker.write', { kind: 'handover', reason: 'red' }],
  ] as const
).map(([type, data], i) => ({
  ...recorded[0],
  position: 20 + i,
  time: `2026-12-22T10:30:0${i}Z`,
  type,
  data,
}));

const merged = () => ({
  ...item(42, 'review'),
  title: 'Add a <basket>',
  pull: 57,
  sessions_used: 2,
  budget: 5,
});

describe('ItemPage', () => {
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
    dispatcher.snapshot = state(16, { items: [merged()] });
    dispatcher.itemParts = { 0: part(recorded.slice(0, 7), 7, true), 7: part(recorded.slice(7), 16) };
    dispatcher.findings = findings;
  });

  afterEach(() => {
    chooseRegion('auto');
    TestBed.inject(Follower).stop();
    vi.useRealTimers();
  });

  const logLinks = () =>
    [...element.querySelectorAll<HTMLAnchorElement>('app-item a')].filter(
      (a) => a.textContent!.trim() === 'Open logs',
    );

  it('links the item and each session into the log viewer of the dispatcher', async () => {
    const viewer = 'https://logs.example:8444';
    dispatcher.me = { user: 'alice', roles: [], log_viewer_url: viewer };
    await render();

    const sessions = entries().filter((id) => id!.startsWith('job-'));
    expect(sessions.length).toBeGreaterThan(1);
    const search = (filter: string) => `${viewer}/#/events?filter=${encodeURIComponent(filter)}`;
    const links = logLinks();
    expect(links.map((a) => a.getAttribute('href'))).toEqual([
      search(logSearches.item.search),
      // The fixture names the search of one session; the others differ in their job only.
      ...sessions.map((id) =>
        search(logSearches.session.search.replace(`job-${logSearches.session.job}`, id!)),
      ),
    ]);
    // Encoded: nothing of a value ends the parameter or starts a fragment of its own.
    expect(links[0].getAttribute('href')).toContain('filter=item%20%3D%20');
    expect(links[0].getAttribute('href')).toContain('acme%2Fshop%2342');
    expect(links.map((a) => a.target)).toEqual(links.map(() => '_blank'));
    expect(links.map((a) => a.rel)).toEqual(links.map(() => 'noopener noreferrer'));
    expect(links[0].getAttribute('aria-label')).toBe('Open logs of acme/shop #42');
    expect(entry(sessions[0]!).querySelector('a.logs')!.getAttribute('aria-label')).toBe(
      `Open logs of ${sessions[0]}`,
    );
  });

  it('shows no link into the logs when the dispatcher names no viewer', async () => {
    // Also an older dispatcher, which does not know the field.
    await render();

    expect(meReads()).toBeGreaterThan(0);
    expect(entries().some((id) => id!.startsWith('job-'))).toBe(true);
    expect(logLinks()).toEqual([]);
    expect(page()).not.toContain('Open logs');
  });

  it('says which merge train the item is on, and nothing without one', async () => {
    await render();
    expect(element.querySelector('app-item-train')).toBeNull();

    TestBed.inject(Follower).stop();
    TestBed.resetTestingModule();
    dispatcher.snapshot = state(16, {
      items: [{ ...merged(), step: 'merge', train: { base: 'main', number: 3, state: 'merging' } }],
    });
    await render();
    expect(element.querySelector('app-item-train')!.textContent).toContain(
      'On merge train 3 of main, which is merging.',
    );
  });

  it('shows what the item is, its steps, links and all parts of its past', async () => {
    await render();

    expect(element.querySelector('hx-page-header h1')!.textContent).toContain('Add a <basket>');
    expect([...element.querySelectorAll('.facts hx-tag')].map((t) => t.textContent!.trim())).toEqual(
      [
        'acme/shop #42',
        'step review',
        'flow default v1',
        'Normal priority',
        '2 of 5 sessions used, reviews not counted',
      ],
    );
    expect(element.querySelector('[aria-current="step"]')!.textContent!.trim()).toBe('review');
    const links = [...element.querySelectorAll('app-item a')].map((a) => a.getAttribute('href'));
    expect(links).toContain('https://github.com/acme/shop/issues/42');
    expect(links).toContain('https://github.com/acme/shop/pull/57');
    expect(entries()).toEqual([
      'job-4',
      'event-12',
      'job-3',
      'job-2',
      'job-1',
      'event-1',
    ]);
    expect(said('job-1')).toBe('Implement on mac Succeeded');
    expect(page()).toContain('8 min · $1.23 · pull request #57');
    expect(page()).toContain('2 tool calls, last Edit');
    expect(said('job-2')).toBe('Review on server Lost');
    expect(said('job-4')).toBe('Fix on mac Stopped');
    expect(page()).toContain('item.something_new');
    expect(page()).toContain('basket.go:27');
  });

  it('shows the tier of a session and that of the issue', async () => {
    const tiers = (issue?: string) =>
      recorded.map((e) =>
        e.type === 'job.leased'
          ? { ...e, data: { ...e.data, tier: 'strong' } }
          : e.type === 'item.accepted'
            ? { ...e, data: { ...e.data, tier: issue } }
            : e,
      );
    dispatcher.itemParts = { 0: part(tiers('fast'), 16) };
    await render();
    expect(entry('job-1').textContent).toContain('tier strong (issue: fast) · 2 tool calls');

    TestBed.inject(Follower).stop();
    TestBed.resetTestingModule();
    // An item accepted before its event carried a tier.
    dispatcher.itemParts = { 0: part(tiers(), 16) };
    await render();
    expect(entry('job-1').textContent).toContain('tier strong · 2 tool calls');
  });

  describe('of a review', () => {
    const commit = 'a'.repeat(40);
    const links = (id: string) =>
      [...entry(id).querySelectorAll<HTMLAnchorElement>('a[target="_blank"]')].map((a) => [
        a.textContent!.trim(),
        a.getAttribute('href'),
      ]);
    const texts = (root: Element, selector: string) =>
      [...root.querySelectorAll(selector)].map((e) => e.textContent!.replace(/\s+/g, ' ').trim());

    const review = (job: string, given: Partial<(typeof findings.reviews)[number]>) => ({
      ...findings.reviews[0],
      job,
      ...given,
    });

    it('shows the commit and each finding with its kind, its place and whether it is repeated', async () => {
      const total = { text: 'The total is wrong.', path: 'basket.go', line: 27, kind: 'design' };
      dispatcher.findings = {
        ...findings,
        reviews: [
          review('job-2', { findings: [total] }),
          review('job-3', {
            findings: [
              total,
              { text: 'No test.', path: 'basket_test.go', kind: 'test-missing' },
              { text: 'Somewhere.' },
            ],
          }),
        ],
      };
      await render();

      expect(links('job-3')).toEqual([
        ['basket.go:27', `https://github.com/acme/shop/blob/${commit}/basket.go#L27`],
        ['basket_test.go', `https://github.com/acme/shop/blob/${commit}/basket_test.go`],
        ['aaaaaaa', `https://github.com/acme/shop/commit/${commit}`],
      ]);
      const [first, second, third] = entry('job-3').querySelectorAll('.findings li');
      expect(texts(first, 'hx-tag')).toEqual(['design', 'Repeated']);
      expect(texts(second, 'hx-tag')).toEqual(['test-missing']);
      expect(texts(third, 'hx-tag')).toEqual([]);
      expect(third.querySelector('a')).toBeNull();
      expect(texts(entry('job-2'), '.findings hx-tag')).toEqual(['design']);
    });

    it('shows each criterion with met or not met and its evidence', async () => {
      dispatcher.findings = {
        ...findings,
        reviews: [
          review('job-3', {
            findings: [],
            evidence: [
              { criterion: '1 a total', met: true, test: 'TestTotal' },
              {
                criterion: '2 <i>docs</i>',
                met: false,
                path: 'docs/a.md',
                symbol: 'Totals',
                note: 'Not written.',
              },
            ],
          }),
        ],
      };
      await render();

      expect(entry('job-3').querySelector('h4')!.textContent).toBe('Criteria');
      const criteria = [...entry('job-3').querySelectorAll('.criteria li')];
      expect(criteria.map((li) => texts(li, 'hx-tag, .more'))).toEqual([
        ['Not met', 'In: docs/a.md Totals', 'Not written.'],
        ['Met', 'Test: TestTotal'],
      ]);
      expect(criteria[0].textContent).toContain('2 <i>docs</i>');
      expect(criteria[1].textContent).toContain('1 a total');
      // The met one opens its evidence on its own; the other shows it at once.
      expect(criteria[0].querySelector('details')).toBeNull();
      expect(criteria[1].querySelector('details')!.open).toBe(false);
      expect(page()).not.toContain('gave no evidence');
      // A session that is no review has no such block.
      expect(entry('job-1').querySelector('h4')).toBeNull();
    });

    it('shows the notes apart from the findings', async () => {
      dispatcher.findings = {
        ...findings,
        reviews: [
          review('job-3', {
            notes: [
              { text: 'A <b>shorter</b> name.', path: 'basket.go' },
              { text: 'Reads well.' },
              { text: 'Odd.', path: '../x' },
            ],
          }),
          review('job-2', {}),
        ],
      };
      await render();

      expect(texts(entry('job-3'), 'h4')).toEqual(['Criteria', 'Notes']);
      expect(texts(entry('job-3'), '.notes li')).toEqual([
        'A <b>shorter</b> name. basket.go',
        'Reads well.',
        'Odd. ../x',
      ]);
      expect(links('job-3')).toContainEqual([
        'basket.go',
        `https://github.com/acme/shop/blob/${commit}/basket.go`,
      ]);
      expect(entry('job-3').querySelectorAll('.notes a').length).toBe(1);
      expect(entry('job-3').querySelectorAll('.findings li').length).toBe(1);
      expect(entry('job-3').textContent).toContain('· 1 finding');
      expect(texts(entry('job-2'), 'h4')).toEqual(['Criteria']);
    });

    it('says when a review gave no evidence', async () => {
      await render();

      expect(texts(entry('job-3'), 'h4 + p')).toEqual([
        'This review gave no evidence for the criteria.',
      ]);
      expect(entry('job-2').querySelector('h4')).toBeNull();
    });
  });

  it('writes its days anew with another region, and leaves open what is open', async () => {
    dispatcher.snapshot = state(16, { items: [merged()], read_at: '2026-12-22T11:00:00Z' });
    await render();
    const details = element.querySelector<HTMLDetailsElement>('app-item ol.timeline details')!;
    details.open = true;

    chooseRegion('de-DE');
    await settle();

    expect(element.querySelector('app-item h3')!.textContent).toBe('Tuesday, 22.12.2026');
    expect(element.querySelector('app-item ol.timeline details')).toBe(details);
    expect(details.open).toBe(true);
  });

  it('puts the entries under their day, with the time of day and a relative time', async () => {
    dispatcher.itemParts = {
      0: part(
        [{ ...recorded[0], position: 0, time: '2026-12-21T10:00:00Z', type: 'x.y' }, ...recorded],
        16,
      ),
    };
    dispatcher.snapshot = state(16, { items: [merged()], read_at: '2026-12-22T11:00:00Z' });
    await render();

    const headings = [...element.querySelectorAll('app-item h3')].map((h) => h.textContent);
    expect(headings).toEqual(['Tuesday, 12/22/2026', 'Monday, 12/21/2026']);
    const lists = [...element.querySelectorAll('app-item ol.timeline')];
    expect(lists[1].querySelector('[data-entry]')!.getAttribute('data-entry')).toBe('event-0');

    const [clock, ago] = entry('job-1').querySelectorAll('.when time');
    expect(clock.textContent!.trim()).toMatch(/^\d{1,2}:01/);
    expect(clock.getAttribute('datetime')).toBe('2026-12-22T10:01:00Z');
    expect(ago.querySelector('[aria-hidden="true"]')!.textContent).toBe('59 min ago');
    expect(ago.querySelector('.read')!.textContent).toMatch(/12\/22\/2026, \d{2}:01:00/);
  });

  it.each([
    ['succeeded', undefined, 'Succeeded', 'pi-check-circle'],
    ['failed', undefined, 'Failed', 'pi-times-circle'],
    ['cancelled', undefined, 'Stopped', 'pi-stop-circle'],
    ['succeeded', 'changes', 'Changes asked for', 'pi-pencil'],
    ['succeeded', 'approve', 'Approved', 'pi-thumbs-up'],
    ['failed', 'approve', 'Failed', 'pi-times-circle'],
  ])('tags a %s session with verdict %s as %s', async (outcome, verdict, text, icon) => {
    dispatcher.findings = { ...findings, reviews: [] };
    dispatcher.itemParts = {
      0: part(
        recorded.map((e) =>
          e.position === 7 ? { ...e, data: { ...e.data, outcome, result: { verdict } } } : e,
        ),
        16,
      ),
    };
    await render();

    const tag = entry('job-1').querySelector('hx-tag')!;
    expect(tag.textContent!.trim()).toBe(text);
    expect(tag.querySelector(`.${icon}`)).not.toBeNull();
    expect(entry('job-2').querySelector('hx-tag')!.textContent!.trim()).toBe('Lost');
  });

  const details = (id: string) => entry(id).querySelector('details')!;

  it('shows one transition as one entry with details, whose events have addresses', async () => {
    dispatcher.itemParts = { 0: part(refusedMerge, 23) };
    await render();

    expect(entries()).toEqual(['event-20']);
    expect(details('event-20').open).toBe(false);
    expect(details('event-20').querySelectorAll('[data-detail]')).toHaveLength(4);
    const links = [...entry('event-20').querySelectorAll('a')].map((a) => a.getAttribute('href'));
    expect(links).toEqual(
      [20, 20, 21, 22, 23].map((n) => `/items/acme/shop/42#event-${n}`),
    );
  });

  it.each(['job-1', 'event-1'])('shows the entry %s of the address', async (id) => {
    const scrolled = vi.fn();
    HTMLElement.prototype.scrollIntoView = scrolled;
    await render(`/items/acme/shop/42#${id}`);

    expect(document.activeElement).toBe(entry(id));
    expect(scrolled.mock.contexts).toEqual([entry(id)]);
    expect(entry(id).classList).toContain('target');
    delete (HTMLElement.prototype as Partial<HTMLElement>).scrollIntoView;
  });

  const opened = (id: string) =>
    !!entry(id).querySelector<HTMLDetailsElement>('details.session')?.open;
  const openSessions = () =>
    entries().filter((id) => id!.startsWith('job-') && opened(id!));

  it('has every session closed at first', async () => {
    await render();

    expect(openSessions()).toEqual([]);
    expect(entry('job-3').querySelector('summary')!.getAttribute('aria-label')).toMatch(
      /^Details of Review on mac at \d{1,2}:13/,
    );
  });

  it.each([
    ['job-3', 'job-3'],
    ['last-review', 'job-3'],
    ['last-session', 'job-4'],
  ])('opens the details of the session the address %s names', async (fragment, id) => {
    await render(`/items/acme/shop/42#${fragment}`);

    expect(openSessions()).toEqual([id]);
  });

  it('opens the details of a session by its Link', async () => {
    await render();

    entry('job-1').querySelector<HTMLAnchorElement>('a[href$="#job-1"]')!.click();
    await settle(1);

    expect(openSessions()).toEqual(['job-1']);
  });

  it('opens the session the address names when its findings arrive after its history', async () => {
    // Without tier, tool calls or models, a review has nothing to open before its findings.
    const read = dispatcher.fetch;
    let arrive = () => undefined as void;
    const later = new Promise<void>((resolve) => (arrive = resolve));
    Object.defineProperty(dispatcher, 'fetch', {
      value: async (...request: Parameters<typeof read>) => {
        if (String(request[0]).includes('/v1/findings')) {
          await later;
        }
        return read(...request);
      },
    });
    await render('/items/acme/shop/42#job-3');
    expect(entry('job-3').querySelector('details')).toBeNull();

    arrive();
    await settle(1);

    expect(openSessions()).toEqual(['job-3']);
  });

  it('opens nothing again when the history is read anew', async () => {
    await render('/items/acme/shop/42#job-3');
    entry('job-3').querySelector<HTMLDetailsElement>('details.session')!.open = false;

    TestBed.inject(StateStore).rewind();
    await settle(1);

    expect(openSessions()).toEqual([]);
  });

  it('closes nothing and opens nothing for what arrives live', async () => {
    dispatcher.itemParts = { 0: part(recorded.slice(0, 7), 7) };
    dispatcher.snapshot = state(7, { items: [merged()] });
    await render('/items/acme/shop/42#job-1');
    const implement = entry('job-1').querySelector<HTMLDetailsElement>('details.session')!;
    implement.open = false;

    dispatcher.stream.send(...recorded.slice(7, 11));
    await settle();
    expect(openSessions()).toEqual([]);

    implement.open = true;
    dispatcher.stream.send(...recorded.slice(11));
    await settle();

    expect(openSessions()).toEqual(['job-1']);
    expect(entry('job-1').querySelector('details.session')).toBe(implement);
  });

  it('opens the details that hold the event of the address, only once', async () => {
    const scrolled = vi.fn();
    HTMLElement.prototype.scrollIntoView = scrolled;
    dispatcher.itemParts = { 0: part(refusedMerge, 23) };
    await render('/items/acme/shop/42#event-22');

    const detail = entry('event-20').querySelector('[data-detail="event-22"]')!;
    expect(details('event-20').open).toBe(true);
    expect(scrolled.mock.contexts).toEqual([detail]);
    expect(detail.classList).toContain('target');

    // What arrives live does not open what the person closed, nor scroll.
    details('event-20').open = false;
    dispatcher.stream.send({ ...recorded[0], position: 40, type: 'x.y' });
    await settle();
    expect(details('event-20').open).toBe(false);
    expect(scrolled.mock.contexts).toHaveLength(1);

    // Its link shows it again.
    entry('event-20').querySelector<HTMLAnchorElement>('a[href$="#event-22"]')!.click();
    await settle(1);
    expect(details('event-20').open).toBe(true);
    delete (HTMLElement.prototype as Partial<HTMLElement>).scrollIntoView;
  });

  it('keeps open details open when an entry arrives live, also one folded into them', async () => {
    dispatcher.itemParts = { 0: part(refusedMerge.slice(0, 3), 22) };
    dispatcher.snapshot = state(22, { items: [merged()] });
    await render();
    const before = details('event-20');
    before.open = true;

    dispatcher.stream.send(refusedMerge[3], {
      ...recorded[0],
      position: 30,
      time: '2026-12-23T10:00:00Z',
      type: 'x.y',
    });
    await settle();

    expect(entries()).toEqual(['event-30', 'event-20']);
    expect(details('event-20')).toBe(before);
    expect(before.open).toBe(true);
    expect(before.querySelectorAll('[data-detail]')).toHaveLength(4);
  });

  it('writes the cost of a session as a German browser has it', async () => {
    vi.spyOn(navigator, 'languages', 'get').mockReturnValue(['de-DE']);
    await render();

    // The space before the sign does not break; `page` makes a plain one of it.
    expect(page()).toContain('8 min · 1,23 $ · pull request #57');
    vi.restoreAllMocks();
  });

  it('shows text from GitHub and from sessions as text, never as markup', async () => {
    const hostile = recorded.map((e) =>
      e.type === 'job.result' ? { ...e, data: { ...e.data, summary: '<img src=x>' } } : e,
    );
    dispatcher.itemParts = { 0: part(hostile, 16) };
    dispatcher.snapshot = state(16, {
      items: [{ ...merged(), step: 'handover', handover_reason: '<i>red</i>' }],
    });
    await render();

    expect(page()).toContain('<img src=x>');
    expect(page()).toContain('<b>discount</b>');
    expect(page()).toContain('Needs you. <i>red</i>');
    expect(element.querySelector('app-item img, app-item b, app-item i:not([aria-hidden])')).toBeNull();
    expect(element.querySelector('app-item .steps')).toBeNull();
  });

  it('shows beside the reason since when the item is handed over', async () => {
    dispatcher.snapshot = state(16, {
      items: [
        {
          ...merged(),
          step: 'handover',
          handover_reason: 'red',
          handover_since: '2026-12-22T09:00:00Z',
        },
      ],
    });
    await render();

    const age = element.querySelector('app-item .needs app-ago time')!;
    expect(age.getAttribute('datetime')).toBe('2026-12-22T09:00:00Z');
    expect(age.querySelector('[aria-hidden="true"]')!.textContent).toMatch(/ ago$/);
    expect(age.querySelector('.read')!.textContent).toContain('12/22/2026');
  });

  it('says for a released item what it waits for, with a link, instead of that it needs you', async () => {
    dispatcher.snapshot = state(16, {
      items: [
        {
          ...merged(),
          step: 'handover',
          handover_reason: 'red',
          can_give_back: true,
          waits_for_blockers: ['acme/shop#796', 'other/lib#7'],
        },
      ],
    });
    await render();

    expect(element.querySelector('app-item .needs')).toBeNull();
    expect(page()).not.toContain('Needs you');
    expect(page()).toContain('Waits for #796, other/lib#7.');
    expect(
      [...element.querySelectorAll('app-waits-for a')].map((a) => a.getAttribute('href')),
    ).toEqual([
      'https://github.com/acme/shop/issues/796',
      'https://github.com/other/lib/issues/7',
    ]);
    expect(element.querySelector('app-item')!.textContent).not.toContain('Give back to partition');
  });

  it('adds no space above the message to the one the header leaves', async () => {
    dispatcher.snapshot = state(16, { items: [{ ...merged(), step: 'handover' }] });
    await render();
    const needs = element.querySelector<HTMLElement>('app-item .needs')!;
    // jsdom has no style guide, and drops a length it cannot resolve.
    needs.style.setProperty('--h-space-4', '16px');

    expect(getComputedStyle(needs).marginTop).toBe('0px');
    expect(getComputedStyle(needs).marginBottom).toBe('16px');
  });

  it('shows the sentence of the code of a handover, with the recorded reason behind "more"', async () => {
    dispatcher.snapshot = state(16, {
      items: [
        {
          ...merged(),
          step: 'handover',
          handover_code: 'budget_used',
          handover_reason: 'the budget of 5 worker sessions is used',
        },
      ],
    });
    await render();

    const needs = element.querySelector('app-item .needs')!;
    // The banner of the guide, which carries the colors and the icon, and is no live region.
    expect(needs.matches('hx-message.hx-message-warn')).toBe(true);
    expect(needs.querySelector('.hx-message-icon-custom')!.className).toContain('pi-user');
    expect(needs.getAttribute('aria-live')).toBe('off');
    expect(needs.querySelector('p')!.textContent).toContain(
      'Needs you. The budget of worker sessions is used up.',
    );
    expect(needs.querySelector('p')!.textContent).not.toContain('of 5');
    const more = needs.querySelector('details')!;
    expect(more.open).toBe(false);
    expect(more.textContent).toContain('the budget of 5 worker sessions is used');
    more.querySelector('summary')!.click();
    expect(more.open).toBe(true);

    // The entry of the handover in the timeline says the same.
    dispatcher.stream.send({
      ...recorded[0],
      position: 17,
      type: 'tracker.write',
      data: {
        kind: 'handover',
        code: 'budget_used',
        reason: 'the budget of 5 worker sessions is used',
      },
    });
    await settle();
    const entry = element.querySelector('app-item [data-entry="event-17"]')!;
    expect(entry.querySelector('p:not(.when)')!.textContent).toBe(
      'Handed over to a person. The budget of worker sessions is used up.',
    );
    expect(entry.querySelector('details')!.open).toBe(false);
    expect(entry.querySelector('app-more')!.textContent).toContain('of 5 worker sessions');

    // It leaves the handover: the sentence and its detail go without a reload.
    dispatcher.snapshot = state(18, { items: [working()] });
    dispatcher.stream.send({
      ...recorded[0],
      position: 18,
      type: 'item.step_changed',
      data: { from: 'handover', to: 'review' },
    });
    await settle(15_000);
    expect(element.querySelector('app-item .needs')).toBeNull();
  });

  it('grows a running session live, and shows nothing twice', async () => {
    dispatcher.itemParts = { 0: part(recorded.slice(0, 5), 5) };
    dispatcher.snapshot = state(5, { items: [merged()] });
    await render();
    expect(said('job-1')).toBe('Implement on mac Running');
    const icon = () => entry('job-1').querySelector('hx-tag .hx-tag-icon')!.className;
    expect(icon().split(' ')).toEqual(expect.arrayContaining(['pi-spinner', 'pi-spin']));
    expect(page()).toContain('1 tool call, last Bash');

    // One it has, one new one, and one of another item.
    dispatcher.stream.send(recorded[4], recorded[5], {
      ...recorded[6],
      position: 7,
      item: { repo: 'acme/shop', number: 1 },
    });
    await settle();
    expect(page()).toContain('2 tool calls, last Edit');
    expect(said('job-1')).toBe('Implement on mac Running');
    expect(entries()).toEqual(['job-1', 'event-1']);

    dispatcher.stream.send({ ...recorded[6], position: 8 });
    await settle();
    expect(said('job-1')).toBe('Implement on mac Succeeded');
    expect(icon()).not.toContain('pi-spin');
  });

  const cards = () =>
    [...element.querySelectorAll('app-item hx-stat-card')].map((c) =>
      c.textContent!.replace(/\s+/g, ' ').trim(),
    );

  it('starts with the figures of the item in total', async () => {
    dispatcher.snapshot = state(16, { items: [merged()], read_at: '2026-12-22T11:00:00Z' });
    await render();

    expect(cards()).toEqual([
      'Known cost$1.23 known for 1 of 4 sessions',
      'Wait time1 minuntil the first session',
      'Time worked14 min',
      'Later waits45 minafter the first session',
      'Sessions41 implement · 2 review · 1 fix',
      'Review rounds1',
    ]);
  });

  it('shows the models, tokens and turns of a session', async () => {
    const usage = {
      turns: 12,
      models: [
        { model: 'claude-large', input_tokens: 1500, output_tokens: 300 },
        { model: 'claude-small', output_tokens: 0 },
      ],
    };
    dispatcher.itemParts = {
      0: part(
        recorded.map((e) => (e.position === 7 ? { ...e, data: { ...e.data, usage } } : e)),
        16,
      ),
    };
    await render();

    const implement = element.querySelector('[data-entry="job-1"]')!;
    expect(implement.textContent).toContain('12 turns');
    expect([...implement.querySelectorAll('.models li')].map((li) => li.textContent)).toEqual([
      'claude-large: tokens in 1,500, out 300',
      'claude-small: tokens in unknown, out 0',
    ]);
  });

  it('writes the tokens of a session as a German browser has it', async () => {
    vi.spyOn(navigator, 'languages', 'get').mockReturnValue(['de-DE']);
    const usage = { models: [{ model: 'claude-large', input_tokens: 1500, output_tokens: 300 }] };
    dispatcher.itemParts = {
      0: part(
        recorded.map((e) => (e.position === 7 ? { ...e, data: { ...e.data, usage } } : e)),
        16,
      ),
    };
    await render();

    expect(page()).toContain('claude-large: tokens in 1.500, out 300');
    vi.restoreAllMocks();
  });

  it('renews the time of a running session without a reload', async () => {
    dispatcher.itemParts = { 0: part(recorded.slice(0, 5), 5) };
    dispatcher.snapshot = state(5, {
      items: [merged()],
      read_at: '2026-12-22T11:00:00Z',
    });
    await render();
    // Leased at 10:01.
    expect(page()).toContain('running for 59 min');
    expect(cards()[2]).toBe('Time worked59 min');

    await settle(2 * 60_000);
    expect(page()).toContain('running for 1 h');
    expect(cards()[2]).toBe('Time worked1 h');
  });

  it('says that a cost is unknown, and never shows it as 0', async () => {
    const free = recorded.map((e) =>
      e.type === 'job.result' ? { ...e, data: { ...e.data, usage: undefined } } : e,
    );
    dispatcher.itemParts = { 0: part(free, 16) };
    await render();

    expect(cards()[0]).toBe('Known costunknown known for 0 of 4 sessions');
    expect(element.querySelector('[data-entry="job-1"]')!.textContent).toContain('cost unknown');
    expect(page()).not.toContain('$0');
  });

  it('says the same for an item that does not exist and one of another', async () => {
    dispatcher.itemParts = {};
    dispatcher.snapshot = state(16);
    await render('/items/acme/shop/99');

    expect(page()).toContain('There is no item at this address, or you may not see it.');
    expect(element.querySelector('app-item [data-entry]')).toBeNull();
  });

  it.each(['abc', '0'])('has no item for the number %s and stops asking', async (number) => {
    dispatcher.snapshot = state(16);
    await render(`/items/acme/shop/${number}`);
    expect(page()).toContain('There is no item at this address, or you may not see it.');

    const asked = () =>
      dispatcher.requests.filter((r) => /item-events|findings/.test(r.url.pathname)).length;
    const before = asked();
    await settle(3 * retryAfter);
    expect(asked()).toBe(before);
  });

  it('shows the empty state for an item without history', async () => {
    dispatcher.itemParts = { 0: part([], 16) };
    await render();

    const empty = element.querySelector('app-item hx-empty-state')!;
    expect(empty.textContent!.trim()).toBe('Nothing happened yet.');
    expect(element.querySelector('app-item hx-skeleton')).toBeNull();
  });

  it('asks again for a part it could not read', async () => {
    dispatcher.itemParts = { 0: new TypeError('offline') };
    await render();
    expect(page()).toContain('Reading what happened');
    expect(element.querySelector('app-item [role="status"] hx-skeleton')).not.toBeNull();

    dispatcher.itemParts = { 0: part(recorded, 16) };
    await settle(retryAfter);

    expect(entries()).toContain('job-1');
  });

  it('opens from a row of the control room', async () => {
    await render('/');

    dispatcher.snapshot = state(16, {
      items: [{ ...merged(), step: 'handover' }],
    });
    await settle(15_000);
    element.querySelector<HTMLAnchorElement>('a[data-key="acme/shop#42"]')!.click();
    await settle(1);

    expect(TestBed.inject(Router).url).toBe('/items/acme/shop/42');
    expect(entries()).toContain('job-1');
  });

  /** The actions by the reason, then those of the header; * marks the main one. */
  const actions = () =>
    ['.solve', 'hx-page-header .actions']
      .flatMap((of) => [...element.querySelectorAll(`app-item ${of} :is(a, button)`)])
      .map((a) => {
      const main = !a.classList.contains('hx-button-secondary');
      return `${main ? '*' : ''}${a.textContent!.trim()}`;
    });
  const working = () => ({ ...merged(), can_take_over: true, can_give_back: true });
  const handed = () => ({ ...working(), step: 'handover' });

  it.each<[string, object, string[]]>([
    [
      'the person may take over',
      working(),
      ['*Hand over to poimen', 'Open pull request #57', 'Open issue'],
    ],
    [
      'is handed over',
      handed(),
      ['*Open in poimen', 'Give back to partition', 'Open pull request #57', 'Open issue'],
    ],
    [
      'is handed over for good',
      { ...handed(), can_give_back: false },
      ['*Open in poimen', 'Open pull request #57', 'Open issue'],
    ],
    ['has a pull request only', merged(), ['*Open pull request #57', 'Open issue']],
    ['has no pull request', { ...merged(), pull: undefined }, ['*Open issue']],
    [
      'is in work without a pull request',
      { ...working(), pull: undefined },
      ['*Hand over to poimen', 'Open issue'],
    ],
    [
      'is handed over without a link to poimen',
      { ...handed(), inactive: 'withdrawn' },
      ['*Open pull request #57', 'Open issue'],
    ],
  ])('has one main action where the item %s', async (_, shown, expected) => {
    dispatcher.snapshot = state(16, { items: [shown as ReturnType<typeof merged>] });
    await render();

    expect(actions()).toEqual(expected);
    // Each link is on the page once.
    const hrefs = [...element.querySelectorAll('app-item a[href^="https://github.com"]')].map((a) =>
      a.getAttribute('href'),
    );
    expect(new Set(hrefs).size).toBe(hrefs.length);
    expect(element.querySelectorAll('app-item a[href^="poimen:"]').length).toBeLessThan(2);
  });

  const solving = (handover_code: string) => ({ ...handed(), handover_code });
  const github = 'https://github.com/acme/shop';

  it.each<[string, string, string]>([
    ['person_merges', 'Review and merge #57', `${github}/pull/57`],
    ['protected_path', 'Review and merge #57', `${github}/pull/57`],
    ['merge_failed', 'Open pull request #57', `${github}/pull/57`],
    ['conflict_budget_used', 'Solve the conflict in #57', `${github}/pull/57`],
    ['base_red', 'Open the checks of #57', `${github}/pull/57/checks`],
    ['budget_used', 'Read the last findings', '/items/acme/shop/42#last-review'],
    ['session_failed', 'Open the last session', '/items/acme/shop/42#last-session'],
    ['withdrawn', 'Open issue #42', `${github}/issues/42`],
    ['blocked', 'Open issue #42', `${github}/issues/42`],
    ['report_withheld', 'Open a security advisory', `${github}/security/advisories/new`],
  ])('has the step of %s as its main action, beside the others', async (code, label, href) => {
    dispatcher.snapshot = state(16, { items: [solving(code)] });
    await render();

    const found = actions();
    expect(found.filter((a) => a.startsWith('*'))).toEqual([`*${label}`]);
    for (const other of ['Open in poimen', 'Give back to partition', 'Open issue']) {
      // "Open issue #n" is the main action in place of "Open issue".
      expect(found).toContain(label.startsWith('Open issue') && other === 'Open issue' ? `*${label}` : other);
    }
    // The pull request stays at hand where the main action leads elsewhere.
    expect(found.includes('Open pull request #57')).toBe(href !== `${github}/pull/57`);
    const main = [...element.querySelectorAll('app-item .solve a')].find(
      (a) => a.textContent!.trim() === label,
    )!;
    expect(main.getAttribute('href')).toBe(href);
    const name = main.getAttribute('aria-label')!;
    expect(name.startsWith(label)).toBe(true);
    expect(name).toContain('acme/shop');
    expect(name).toMatch(/57|42/);
    const leaves = href.startsWith('https://');
    expect(name.includes('on GitHub (opens in a new tab)')).toBe(leaves);
    expect(main.getAttribute('target')).toBe(leaves ? '_blank' : null);
    // Each link is on the page once.
    const hrefs = [...element.querySelectorAll('app-item :is(hx-page-header, .solve) a')].map((a) => a.getAttribute('href'));
    expect(new Set(hrefs).size).toBe(hrefs.length);
  });

  it('gives back a closed pull request as its main action', async () => {
    dispatcher.me = { user: 'alice', roles: ['operator'] };
    dispatcher.snapshot = state(16, { items: [solving('pull_closed')] });
    await render();

    expect(actions()).toEqual([
      '*Give back to partition',
      'Open in poimen',
      'Open pull request #57',
      'Open issue',
    ]);
  });

  it.each(['taken_over', 'no_prompt', 'a_new_code'])('keeps the actions for %s', async (code) => {
    dispatcher.snapshot = state(16, { items: [solving(code)] });
    await render();

    expect(actions()).toEqual([
      '*Open in poimen',
      'Give back to partition',
      'Open pull request #57',
      'Open issue',
    ]);
  });

  it.each(['person_merges', 'merge_refused', 'conflict_budget_used', 'checks_timeout'])(
    'offers the issue for %s where there is no pull request',
    async (code) => {
      dispatcher.snapshot = state(16, { items: [{ ...solving(code), pull: undefined }] });
      await render();

      expect(actions()).toEqual(['*Open issue #42', 'Open in poimen', 'Give back to partition']);
    },
  );

  it.each([
    // The newest review, though a fix ran after it, and else the newest session.
    ['budget_used', 'job-3'],
    ['session_failed', 'job-4'],
  ])('brings the entry that %s names into view', async (code, id) => {
    dispatcher.snapshot = state(16, { items: [solving(code)] });
    await render();

    element.querySelector<HTMLAnchorElement>('app-item .solve a[href*="#last-"]')!.click();
    await settle(1);

    expect(document.activeElement === entry(id) || entry(id).classList.contains('target')).toBe(true);
    expect([...element.querySelectorAll('.target')]).toEqual([entry(id)]);
  });

  it.each([
    ['last-review', 'job-3'],
    ['last-session', 'job-4'],
  ])('shows the entry that the address %s of a row names', async (fragment, id) => {
    await render(`/items/acme/shop/42#${fragment}`);

    expect([...element.querySelectorAll('.target')]).toEqual([entry(id)]);
    expect(document.activeElement === entry(id) || entry(id).classList.contains('target')).toBe(true);
  });

  it('shows the last session for the last findings of an item without a review', async () => {
    // The events up to the end of the first session, an implementation.
    dispatcher.itemParts = { 0: part(recorded.slice(0, 4), 16) };
    dispatcher.snapshot = state(16, { items: [solving('budget_used')] });
    await render('/items/acme/shop/42#last-review');

    expect(actions()).toContain('*Read the last findings');
    expect([...element.querySelectorAll('.target')]).toEqual([entry('job-1')]);
  });

  it.each(['budget_used', 'session_failed'])(
    'keeps the actions for %s of an item without a session',
    async (code) => {
      dispatcher.itemParts = { 0: part([], 16) };
      dispatcher.snapshot = state(16, { items: [solving(code)] });
      await render();

      expect(actions()).toEqual([
        '*Open in poimen',
        'Give back to partition',
        'Open pull request #57',
        'Open issue',
      ]);
    },
  );

  // The first link of the breadcrumb is home, the second the way back.
  const wayBack = () => element.querySelectorAll<HTMLAnchorElement>('hx-breadcrumb a')[1];

  it.each([
    ['/', 'Control room', '/'],
    ['/?repo=acme%2Fshop', 'Control room', '/?repo=acme%2Fshop'],
    ['/board?repo=acme%2Fshop', 'Board', '/board?repo=acme%2Fshop'],
    ['/items?q=basket', 'Items', '/items?q=basket'],
    ['/workers', 'Workers', '/workers'],
    ['/releases?repo=acme%2Fshop', 'Releases', '/releases?repo=acme%2Fshop'],
    ['/items/acme/shop/41', '#41', '/items/acme/shop/41'],
    [
      '/settings/repositories/acme/shop/settings',
      'Settings',
      '/settings/repositories/acme/shop/settings',
    ],
    ['/settings/workers/alice/mac/schedule', 'Settings', '/settings/workers/alice/mac/schedule'],
  ])('leads back from %s to %s', async (from, label, href) => {
    await render(from);
    await TestBed.inject(Router).navigateByUrl('/items/acme/shop/42');
    await settle(1);

    expect(wayBack().textContent!.trim()).toBe(label);
    expect(wayBack().getAttribute('href')).toBe(href);

    // A link to an entry of the item does not change the way back.
    await TestBed.inject(Router).navigateByUrl('/items/acme/shop/42#job-1');
    await settle(1);
    expect(wayBack().getAttribute('href')).toBe(href);

    wayBack().click();
    await settle(1);
    expect(TestBed.inject(Router).url).toBe(href);
  });

  it.each([
    ['/items/acme/shop/42', '/'],
    ['/items/acme/shop/42?repo=acme%2Fshop', '/?repo=acme%2Fshop'],
    ['/items/acme/shop/42#job-1', '/'],
  ])('leads to the control room on a direct visit of %s', async (path, href) => {
    await render(path);

    expect(wayBack().textContent!.trim()).toBe('Control room');
    expect(wayBack().getAttribute('href')).toBe(href);
    expect(element.querySelector('hx-breadcrumb [aria-current="page"]')!.textContent!.trim()).toBe(
      '#42',
    );
  });

  it('names the item in the title of the tab, after the number of what needs the person', async () => {
    await render();
    expect(document.title).toBe('#42 Add a <basket> · acme/shop');

    dispatcher.snapshot = state(17, { items: [handed()] });
    await settle(15_000);
    expect(document.title).toBe('(1) #42 Add a <basket> · acme/shop');

    // A link to an entry is a navigation of the same page.
    await TestBed.inject(Router).navigateByUrl('/items/acme/shop/42#job-1');
    await settle(1);
    expect(document.title).toBe('(1) #42 Add a <basket> · acme/shop');

    await TestBed.inject(Router).navigateByUrl('/workers');
    await settle(1);
    expect(document.title).toBe('(1) Workers');
  });

  it('names an item without a title by its number and repository', async () => {
    dispatcher.snapshot = state(16, { items: [{ ...merged(), title: undefined }] });
    await render();

    expect(document.title).toBe('#42 · acme/shop');
  });

  it('says in the title that there is no such item', async () => {
    dispatcher.itemParts = {};
    dispatcher.snapshot = state(16);
    await render('/items/acme/shop/99');

    expect(document.title).toBe('No such item');
  });

  const step = (position: number, from: string, to: string): ReadEvent => ({
    ...recorded[1],
    position,
    data: { from, to },
  });

  it('says that a person merged it, and that no fix was needed', async () => {
    const past = [
      step(1, 'new', 'implement'),
      step(2, 'implement', 'review'),
      step(3, 'review', 'merge'),
      step(4, 'merge', 'handover'),
      { ...recorded[0], position: 5, type: 'pull_request.merged', data: { pull: 57 } },
      step(6, 'handover', 'merged'),
    ];
    dispatcher.itemParts = { 0: part(past, 6) };
    dispatcher.snapshot = state(6, { items: [{ ...merged(), step: 'merged' }] });
    await render();

    expect(page()).toContain('A person merged it after the handover.');
    expect(page()).toContain('A person merged pull request #57.');
    const items = [...element.querySelectorAll('.steps li')];
    expect(items.map((li) => li.textContent!.replace(/\s+/g, ' ').trim())).toEqual([
      'implement',
      'review',
      'fix : not needed',
      'merge',
    ]);
    expect(items.map((li) => li.classList.contains('done'))).toEqual([true, true, false, true]);
    expect(element.querySelector('.steps [aria-hidden]')).toBeNull();
  });

  it('claims no steps while the history is being read', async () => {
    dispatcher.itemParts = { 0: new TypeError('offline') };
    dispatcher.snapshot = state(16, { items: [{ ...merged(), step: 'merged' }] });
    await render();

    expect(page()).toContain('Reading what happened');
    expect(element.querySelector('app-item .steps')).toBeNull();
    expect(page()).not.toContain('not needed');
  });

  it('shows a reason and a summary with code between backticks, and HTML as text', async () => {
    const past = recorded.map((e) =>
      e.type === 'job.result' ? { ...e, data: { ...e.data, summary: 'Set `<b>x</b>`.' } } : e,
    );
    dispatcher.itemParts = { 0: part(past, 16) };
    dispatcher.snapshot = state(16, {
      items: [
        {
          ...merged(),
          step: 'handover',
          handover_reason:
            'the merge was refused: workflow_files: it changes `release.yml` <i>now</i>',
        },
      ],
    });
    await render();

    expect(page()).toContain(
      'Needs you. the merge was refused: only a person may merge a change to workflow files: ' +
        'it changes release.yml <i>now</i>',
    );
    const code = [...element.querySelectorAll('app-item code')].map((c) => c.textContent);
    expect(code).toContain('release.yml');
    expect(code).toContain('<b>x</b>');
    expect(element.querySelector('app-item b, app-item i:not([aria-hidden])')).toBeNull();
  });

  const poimen = () => element.querySelector<HTMLAnchorElement>('app-item a[href^="poimen:"]');
  const handedOver = () => ({ ...merged(), step: 'handover' });

  it.each([
    [handedOver(), 'poimen://task?repo=acme/shop&issue=42&pr=57'],
    [{ ...handedOver(), pull: undefined }, 'poimen://task?repo=acme/shop&issue=42'],
  ])('opens a handed-over item in poimen, without writing anything', async (shown, link) => {
    dispatcher.snapshot = state(16, { items: [shown] });
    await render();

    const a = poimen()!;
    expect(a.getAttribute('href')).toBe(link);
    expect(a.getAttribute('aria-label')).toBe('Open in poimen: acme/shop #42');
    expect(a.textContent!.trim()).toBe('Open in poimen');
    const before = dispatcher.requests.length;
    // jsdom cannot follow the link; the browser would hand it to the system.
    a.addEventListener('click', (e) => e.preventDefault());
    a.click();
    await settle();
    expect(dispatcher.requests.length).toBe(before);
    expect(page()).toContain('poimen has to be installed on this computer');
  });

  it.each([
    ['as the solving button', 'taken_over', '.solve'],
    ['beside another solving button', 'merge_failed', 'hx-page-header'],
  ])('says that poimen has to be installed only in the tooltip and after a click, %s', async (_, code, place) => {
    dispatcher.snapshot = state(16, { items: [{ ...handedOver(), handover_code: code }] });
    await render();

    const a = element.querySelector<HTMLAnchorElement>(`app-item ${place} a[href^="poimen:"]`)!;
    expect(page()).not.toContain('has to be installed');
    a.dispatchEvent(new MouseEvent('mouseenter'));
    a.dispatchEvent(new FocusEvent('focus'));
    await settle(1000);
    expect(document.body.querySelector('[role="tooltip"]')!.textContent).toContain('has to be installed');
    a.addEventListener('click', (e) => e.preventDefault());
    a.click();
    await settle();
    expect(page()).toContain('poimen has to be installed on this computer');
  });

  it('says first below the header that the item needs a person, with the button that solves it', async () => {
    dispatcher.snapshot = state(16, { items: [{ ...handedOver(), handover_code: 'merge_failed' }] });
    await render();

    const header = element.querySelector('app-item > hx-page-header')!;
    const needs = header.nextElementSibling!;
    expect(needs.tagName).toBe('APP-ITEM-HANDOVER');
    expect(needs.querySelector('hx-message .solve a')!.textContent!.trim()).toBe('Open pull request #57');
    // Before tags, cards and priority.
    expect(needs.nextElementSibling!.tagName).toBe('APP-ITEM-FACTS');
    expect(header.querySelector('.actions')!.textContent).not.toContain('Open pull request');
  });

  it.each([
    merged(),
    { ...merged(), step: 'merged' },
    { ...handedOver(), inactive: 'withdrawn' },
  ])('has no link to poimen for any other item', async (shown) => {
    dispatcher.snapshot = state(16, { items: [shown] });
    await render();

    expect(page()).toContain('step ' + shown.step);
    expect(poimen()).toBeNull();
    expect(page()).not.toContain('poimen');
  });

  describe('hand over to poimen', () => {
    const working = () => ({ ...merged(), can_take_over: true, can_give_back: true });
    const takeOvers = () => dispatcher.requests.filter((r) => r.url.pathname === '/v1/take-over');
    const button = (text: string, within: ParentNode = element) =>
      [...within.querySelectorAll('button')].find((b) => b.textContent!.trim() === text);
    const offer = () => button('Hand over to poimen');
    const dialog = () => document.querySelector<HTMLElement>('[role="dialog"]');
    const answer = () => element.querySelector('app-hand-over [role="status"]')!;

    async function ask(): Promise<void> {
      offer()!.focus();
      offer()!.click();
      await settle(1);
    }

    async function confirm(): Promise<void> {
      await ask();
      button('Hand over', dialog()!)!.click();
      await settle(1);
    }

    beforeEach(() => {
      dispatcher.snapshot = state(16, { items: [working()] });
      // jsdom has no layout, so the focus trap of the dialog would find nothing to focus.
      vi.spyOn(HTMLElement.prototype, 'getClientRects').mockReturnValue([{}] as never);
    });

    afterEach(() => vi.restoreAllMocks());

    it('takes who the person is from the one store, as the priority does', async () => {
      await render();

      const priority = () => element.querySelector('app-priority hx-select-button');
      expect([!!offer(), !!priority()]).toEqual([true, true]);
      expect(meReads()).toBe(1);

      dispatcher.me = { user: 'alice', roles: [] };
      TestBed.inject(Me).forget();
      TestBed.tick();
      expect([!!offer(), !!priority()]).toEqual([false, false]);
    });

    it('asks who the person is again when the page of an item is opened again', async () => {
      await render();
      dispatcher.me = { user: 'alice', roles: [] };

      await TestBed.inject(Router).navigateByUrl('/workers');
      await TestBed.inject(Router).navigateByUrl('/items/acme/shop/42');
      await settle(1);

      expect(meReads()).toBe(2);
      expect(offer()).toBeUndefined();
    });

    it.each([
      ['an operator, own item', ['operator'], 'alice', true],
      ['an operator and admin, the item of another', ['admin', 'operator'], 'bob', true],
      ['an operator, the item of another', ['operator'], 'bob', false],
      ['an admin alone', ['admin'], 'alice', false],
      ['no role', [], 'alice', false],
    ])('offers the button to %s: %s', async (_, roles, user, offered) => {
      dispatcher.me = { user: 'alice', roles };
      dispatcher.snapshot = state(16, { items: [{ ...working(), user }] });
      await render();

      expect(!!offer()).toBe(offered);
    });

    it.each([
      { ...working(), step: 'new' },
      { ...working(), step: 'handover' },
      { ...working(), step: 'merged' },
      { ...working(), step: 'closed' },
      { ...working(), step: 'done' },
      { ...working(), inactive: 'withdrawn' },
      { ...working(), can_take_over: false },
      merged(),
    ])('has no button for an item that cannot be taken over', async (shown) => {
      dispatcher.snapshot = state(16, { items: [shown] });
      await render();

      expect(offer()).toBeUndefined();
    });

    it('asks first, with the focus on Cancel', async () => {
      await render();
      await ask();

      const text = dialog()!.textContent!.replace(/\s+/g, ' ');
      expect(dialog()!.getAttribute('aria-modal')).toBe('true');
      const title = document.getElementById(dialog()!.getAttribute('aria-labelledby')!)!;
      expect(title.textContent).toContain('Hand over acme/shop #42 to poimen?');
      expect(text).toContain('Add a <basket>');
      expect(text).toContain('The running session is stopped.');
      expect(text).toContain('Changes it had not committed are lost.');
      expect(text).toContain('only when the item is given back');
      expect(text).not.toContain('final');
      expect(document.activeElement!.textContent!.trim()).toBe('Cancel');
      expect(takeOvers()).toHaveLength(0);
    });

    it('says that the handover of a flow without give-back is final', async () => {
      dispatcher.snapshot = state(16, { items: [{ ...working(), can_give_back: false }] });
      await render();
      await ask();

      expect(dialog()!.textContent!.replace(/\s+/g, ' ')).toContain('is final');
      expect(dialog()!.textContent).not.toContain('only when');
    });

    it.each(['Cancel', 'Escape'])('sends nothing on %s', async (way) => {
      await render();
      await ask();
      if (way === 'Cancel') {
        button('Cancel', dialog()!)!.click();
      } else {
        document.activeElement!.dispatchEvent(
          new KeyboardEvent('keydown', { key: 'Escape', keyCode: 27, bubbles: true }),
        );
      }
      await settle(1);

      expect(dialog()).toBeNull();
      expect(takeOvers()).toHaveLength(0);
      expect(document.activeElement).toBe(offer());
    });

    it('locks the button until the answer, then shows the handover with its link', async () => {
      let done!: (response: Response) => void;
      dispatcher.takeOvers.push(new Promise<Response>((resolve) => (done = resolve)));
      // The code of an earlier handover is not that of this one.
      dispatcher.snapshot.items[0] = {
        ...dispatcher.snapshot.items[0],
        handover_code: 'budget_used',
        handover_reason: 'the budget of 5 worker sessions is used',
      };
      await render();
      await confirm();

      expect(offer()!.getAttribute('aria-busy')).toBe('true');
      offer()!.click();
      await settle(1);
      expect(dialog()).toBeNull();
      expect(takeOvers()).toHaveLength(1);
      const { init, authorization } = takeOvers()[0];
      expect(init.method).toBe('POST');
      expect(authorization).toBe('Bearer access-1');
      expect(new Headers(init.headers).get('Content-Type')).toBe('application/json');
      expect(JSON.parse(String(init.body))).toEqual({ repo: 'acme/shop', number: 42 });
      expect(poimen()).toBeNull();

      const before = dispatcher.stateReads;
      // The state has not followed yet.
      done(Dispatcher.answer({ version: 1, repo: 'acme/shop', number: 42, step: 'handover' }));
      await settle(1);

      expect(offer()).toBeUndefined();
      expect(page()).toContain('Needs you. You took it over.');
      expect(poimen()!.getAttribute('href')).toBe('poimen://task?repo=acme/shop&issue=42&pr=57');
      expect(answer().textContent).toContain('Wait 30 seconds');
      expect(document.activeElement).toBe(answer());
      expect(dispatcher.stateReads).toBeGreaterThan(before);

      // The state follows, and a given-back item is in work again.
      dispatcher.snapshot = state(17, {
        items: [{ ...working(), step: 'handover', handover_reason: 'taken over by alice' }],
      });
      await settle(15_000);
      expect(page()).toContain('taken over by alice');
      dispatcher.snapshot = state(18, { items: [working()] });
      await settle(15_000);
      expect(page()).toContain('step review');
      expect(offer()).toBeDefined();
    });

    it('keeps one main action while the answer is out and the state has the handover', async () => {
      dispatcher.takeOvers.push(new Promise<Response>(() => undefined));
      await render();
      await confirm();
      dispatcher.snapshot = state(17, { items: [handed()] });
      await settle(15_000);

      expect(actions().filter((a) => a.startsWith('*'))).toEqual(['*Hand over to poimen']);
      expect(actions()).toContain('Open in poimen');
    });

    const refused: [number, string, string][] = [
      [403, 'no_right', 'You may not take this item over.'],
      [403, 'account_not_linked', 'not linked'],
      [409, 'merge_asked', 'A merge of this item has begun'],
      [409, 'taken_over_already', 'taken over already'],
      [409, 'handed_over_or_ended', 'handed over, merged or closed'],
      [409, 'not_in_work', 'No session of this item was started'],
      [409, 'not_decided_yet', 'Try again in a moment.'],
      [409, 'flow_without_take_over', 'does not know a take-over'],
      [404, 'no such item', 'There is no such item'],
      [400, 'constructor', 'refused the take-over (status 400)'],
      [500, 'internal', 'it is not known whether'],
    ];

    it.each(refused)('says why for %i %s and shows the state', async (status, error, text) => {
      dispatcher.takeOvers.push(Dispatcher.answer({ error }, status));
      await render();
      const before = dispatcher.stateReads;
      dispatcher.snapshot = state(17, { items: [{ ...working(), step: 'merge' }] });
      await confirm();

      expect(answer().textContent).toContain(text);
      expect(dispatcher.stateReads).toBeGreaterThan(before);
      expect(page()).toContain('step merge');
      expect(poimen()).toBeNull();
      expect(takeOvers()).toHaveLength(1);
    });

    it('renews an ended token and sends once more', async () => {
      dispatcher.takeOvers.push(Dispatcher.answer({}, 401));
      await render();
      await confirm();

      expect(takeOvers().map((r) => r.authorization)).toEqual([
        'Bearer access-1',
        'Bearer access-2',
      ]);
      expect(poimen()).not.toBeNull();
    });

    it('says that nothing was done when the token cannot be renewed', async () => {
      dispatcher.takeOvers.push(Dispatcher.answer({}, 401));
      await render();
      session.renewal = 'unavailable';
      await confirm();

      expect(takeOvers()).toHaveLength(1);
      expect(answer().textContent).toContain('Nothing was taken over');
    });

    it.each([
      ['a broken connection', new TypeError('reset')],
      ['no answer at all', new Promise<Response>(() => undefined)],
    ])('sends nothing again after %s, and reads the state', async (name, lost) => {
      // The fake does not watch the signal of a take-over; as fetch does, this one fails with it.
      const fetch = dispatcher.fetch;
      Object.assign(dispatcher, {
        fetch: (input: string, init: RequestInit) => {
          const sent = fetch(input, init);
          return Promise.race([
            sent,
            new Promise<never>((_, reject) =>
              init.signal?.addEventListener('abort', () => reject(new Error('aborted'))),
            ),
          ]);
        },
      });
      dispatcher.takeOvers.push(lost);
      await render();
      const before = dispatcher.stateReads;
      await confirm();
      await settle(takeOverWithin);

      expect(takeOvers()).toHaveLength(1);
      expect(answer().textContent).toContain('No answer came');
      expect(dispatcher.stateReads).toBeGreaterThan(before);
      expect(offer()!.getAttribute('aria-busy')).not.toBe('true');
    });
  });
});

describe('the refusals of a take-over', () => {
  it('have a sentence for every code of the read side', () => {
    expect(Object.keys(refusals)).toEqual([
      'no_right',
      'account_not_linked',
      'merge_asked',
      'taken_over_already',
      'handed_over_or_ended',
      'not_in_work',
      'not_decided_yet',
      'flow_without_take_over',
    ]);
  });
});
