import { TestBed } from '@angular/core/testing';
import { Router } from '@angular/router';
import {
  Dispatcher,
  event,
  FakeSession,
  item,
  origin,
  reachable,
  state,
} from '../../testing/dispatcher';
import { App } from '../app';
import { appConfig } from '../app.config';
import { BROWSER } from '../auth/browser';
import { Session } from '../auth/session';
import { FETCH } from '../data/api';
import type { ReadSetting, ReadState } from '../data/read';
import { Follower } from '../data/follower';
import { Docs } from '../data/docs';

const docs = 'https://docs.example/p';

let dispatcher: Dispatcher;
let element: HTMLElement;

async function settle(ms = 0): Promise<void> {
  await vi.advanceTimersByTimeAsync(ms);
  TestBed.tick();
  await vi.advanceTimersByTimeAsync(0);
}

async function render(snapshot: ReadState, path = '/'): Promise<void> {
  dispatcher.snapshot = snapshot;
  TestBed.configureTestingModule({
    providers: [
      appConfig.providers,
      { provide: Session, useValue: new FakeSession() },
      { provide: FETCH, useValue: dispatcher.fetch },
      { provide: BROWSER, useValue: { href: () => origin + path, assign: () => undefined } },
    ],
  });
  TestBed.inject(Docs).set(docs);
  const fixture = TestBed.createComponent(App);
  element = fixture.nativeElement as HTMLElement;
  document.body.append(element);
  // The code of the page is loaded before the navigation ends.
  await TestBed.inject(Router).navigateByUrl(path);
  await settle(1);
  await settle(1);
}

const clean = (e: Element | null | undefined) => e?.textContent?.replace(/\s+/g, ' ').trim();
const step = (id: string) => element.querySelector(`app-checklist li[data-step="${id}"]`)!;
const mark = (id: string) => clean(step(id).querySelector('.mark'));
const next = () =>
  [...element.querySelectorAll('app-checklist li.next')].map((li) => li.getAttribute('data-step'));
const links = (id: string) =>
  [...step(id).querySelectorAll('a')].map((a) => a.getAttribute('href'));
const who = (id: string) => clean(step(id).querySelector('.who'));
const asked = () =>
  dispatcher.requests.filter((r) => r.url.pathname === '/v1/github/repositories').length;

const seen = {
  user: 'alice',
  name: 'mac',
  tags: [],
  slots: 2,
  used: 0,
  free: 2,
  last_seen: '2026-12-22T10:00:00Z',
  accounts_at_limit: [],
};

const repository = (repo: string, on: boolean, more: object = {}): ReadSetting => ({
  name: 'repository',
  repo,
  revision: 1,
  value: { on, base: 'main', user: 'alice', accept_label: null, ...more },
});

const admin = () => (dispatcher.me = { user: 'alice', roles: ['admin'] });

const all = ['worker', 'repository', 'grant', 'app', 'label', 'ready'];

describe('the checklist of the first steps', () => {
  beforeEach(() => {
    vi.useFakeTimers({ now: Date.parse('2026-12-22T10:00:00Z') });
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
    TestBed.resetTestingModule();
    vi.useRealTimers();
  });

  it('shows the six steps in their order, the first open one highlighted', async () => {
    admin();
    dispatcher.reachable = reachable([]);
    await render(state(1));

    const found = [...element.querySelectorAll('app-checklist li')];
    expect(found.map((li) => li.getAttribute('data-step'))).toEqual(all);
    expect(all.map(mark)).toEqual([
      'Not done',
      'Not done',
      'The app cannot see this',
      'Not done',
      'The app cannot see this',
      'Not done',
    ]);
    for (const li of found) {
      expect(li.querySelector('.mark i.pi')).not.toBeNull();
    }
    expect(next()).toEqual(['worker']);
    expect(step('worker').getAttribute('aria-current')).toBe('step');
  });

  it('has a worker as seen only with a time it was seen', async () => {
    await render(state(1, { workers: [{ ...seen, last_seen: undefined }] }));
    expect(mark('worker')).toBe('Not done');
  });

  it('marks what is done and highlights the first step that is not', async () => {
    admin();
    dispatcher.settings = [repository('acme/shop', true)];
    dispatcher.reachable = reachable(['Acme/Shop']);
    await render(
      state(1, {
        workers: [seen],
        blocked_issues: [{ repo: 'acme/shop', number: 3, title: 'Next', user: 'alice', read_at: '2026-12-22T10:00:00Z', blockers: [] }],
      }),
    );

    expect(all.map(mark)).toEqual([
      'Done',
      'Done',
      'The app cannot see this',
      'Done',
      'The app cannot see this',
      'Done',
    ]);
    expect(step('worker').querySelector('.mark i')!.className).toContain('pi-check-circle');
    // Neither the grant nor the label holds the highlight.
    expect(next()).toEqual([]);
  });

  it('skips the grant with the highlight', async () => {
    admin();
    dispatcher.settings = [repository('acme/shop', true)];
    dispatcher.reachable = reachable([]);
    await render(state(1, { workers: [seen] }));

    expect(next()).toEqual(['app']);
    expect(clean(step('grant'))).toContain('partition user grant alice acme/shop');
  });

  it('does not count a repository that is off', async () => {
    dispatcher.settings = [repository('acme/shop', false)];
    await render(state(1, { workers: [seen] }));

    expect(mark('repository')).toBe('Not done');
    expect(next()).toEqual(['repository']);
  });

  it('reads the settings again with the state', async () => {
    await render(state(1, { workers: [seen] }));
    expect(mark('repository')).toBe('Not done');

    dispatcher.settings = [repository('acme/shop', true)];
    dispatcher.snapshot = state(2, { workers: [seen] });
    dispatcher.stream.send(event(2, 'setting.changed'));
    await settle(1000);

    expect(mark('repository')).toBe('Done');
  });

  it('says that it cannot see the repositories when the settings cannot be read', async () => {
    dispatcher.settingsReads.push(new Response('{}', { status: 500 }));
    await render(state(1, { workers: [seen] }));

    expect(mark('repository')).toBe('The app cannot see this');
  });

  it.each([
    ['an added one that is off', [repository('acme/shop', false)], ['acme/shop'], 'Done'],
    ['none added', [], ['acme/shop'], 'Not done'],
    [
      'only one that is off',
      [repository('acme/shop', false), repository('acme/app', true)],
      ['acme/shop'],
      'Not done',
    ],
  ])('judges what the GitHub App reaches: %s', async (_, settings, listed, want) => {
    admin();
    dispatcher.settings = settings;
    dispatcher.reachable = reachable(listed);
    await render(state(1));

    expect(mark('app')).toBe(want);
  });

  it('does not judge a repository that may be of an installation that was not read', async () => {
    admin();
    dispatcher.settings = [repository('acme/shop', true)];
    dispatcher.reachable = reachable([], {
      unread: [{ account: 'acme', url: 'https://github.example/acme', error: 'timeout' }],
    });
    await render(state(1));

    expect(mark('app')).toBe('The app cannot see this');
  });

  it('says that the instance has no GitHub App', async () => {
    admin();
    dispatcher.lists.push(new Response('{"error":"no_github"}', { status: 404 }));
    await render(state(1));

    expect(mark('app')).toBe('Not done');
    expect(clean(step('app'))).toContain('This instance has no GitHub App.');
    expect(links('app')).toEqual([`${docs}/github-app#create-your-app`]);
  });

  it('says that the list of the GitHub App could not be read', async () => {
    admin();
    dispatcher.lists.push(new Response('{"error":"github_read_failed"}', { status: 502 }));
    await render(state(1));

    expect(mark('app')).toBe('The app cannot see this');
    expect(clean(step('app'))).toContain('could not be read');
  });

  it('asks GitHub once, when it opens', async () => {
    admin();
    dispatcher.reachable = reachable([]);
    await render(state(1));

    dispatcher.stream.send(event(2, 'setting.changed'));
    await settle(60_000);

    expect(asked()).toBe(1);
  });

  it('neither asks nor shows what the GitHub App reaches without the role admin', async () => {
    await render(state(1));

    expect(mark('app')).toBe('The app cannot see this');
    expect(who('app')).toContain('Only an admin');
    expect(asked()).toBe(0);
  });

  it('links an admin to the settings and the guide of each step', async () => {
    admin();
    dispatcher.reachable = reachable([]);
    await render(state(1));

    expect(all.map(links)).toEqual([
      ['/settings/workers', `${docs}/running#6-start-the-workers`],
      ['/settings/repositories', `${docs}/running#3-the-user-the-repository-and-the-tokens`],
      [`${docs}/running#take-a-right-away`],
      [`${docs}/github-app#settings-of-the-app`],
      ['/settings/labels', `${docs}/running#check-a-repository`],
      [`${docs}/running#mark-an-issue-as-ready`],
    ]);
    expect(element.querySelector('app-checklist .who')).toBeNull();
  });

  it('says who completes a step that the person has no role for', async () => {
    await render(state(1));

    expect(who('worker')).toBe('Only an admin adds a worker.');
    expect(who('repository')).toContain('Only an admin adds a repository');
    expect(who('label')).toContain('Only an admin changes the name');
    expect(clean(step('grant'))).toContain('A person on server gives it');
    expect(clean(step('ready'))).toContain('A person with write access');
    expect(links('worker')).toEqual([`${docs}/running#6-start-the-workers`]);
    expect(links('label')).toEqual([`${docs}/running#check-a-repository`]);
  });

  it('names the accept label of the repositories', async () => {
    admin();
    dispatcher.reachable = reachable([]);
    dispatcher.settings = [
      repository('acme/shop', true, { accept_label: 'go' }),
      repository('acme/app', true),
    ];
    await render(state(1));

    expect(clean(step('label'))).toContain('needs the accept label go, ready.');
  });

  it('names only the labels the person is shown', async () => {
    dispatcher.settings = [
      repository('acme/shop', true, { accept_label: 'go' }),
      repository('acme/app', true),
    ];
    await render(state(1));

    expect(clean(step('label'))).toContain('accept label go or that of the instance.');
    expect(step('label').textContent).not.toContain('ready');
  });

  it('goes with the first item, without a reload', async () => {
    await render(state(1));
    expect(element.querySelector('app-checklist')).not.toBeNull();

    dispatcher.snapshot = state(2, { items: [item(1)] });
    dispatcher.stream.send(event(2, 'item.accepted', {}, 1));
    await settle(1000);

    expect(element.querySelector('app-checklist')).toBeNull();
    expect(element.querySelector('app-control-room section[aria-labelledby="running"]')).not.toBeNull();
  });

  it('has what needs the person above it, and nothing without a row', async () => {
    await render(state(1, { workers: [{ ...seen, last_seen: '2026-12-22T09:00:00Z' }] }));
    expect(element.querySelector('app-control-room section.needs')).toBeNull();
    TestBed.inject(Follower).stop();
    element.remove();
    TestBed.resetTestingModule();

    // A silent worker while a job of a task waits for it.
    await render(
      state(1, {
        workers: [{ ...seen, last_seen: '2026-12-22T09:00:00Z' }],
        tasks: [
          {
            repo: 'acme/shop',
            number: 2,
            kind: 'observe',
            user: 'alice',
            step: 'observe',
            sessions_used: 0,
            flow: { name: 'observe', version: 1 },
            waiting: {
              job: 'job-2',
              repo: 'acme/shop',
              number: 2,
              user: 'alice',
              role: 'observe',
              since: '2026-12-22T09:00:00Z',
              needs: [],
              reason: 'no_free_slot',
            },
          },
        ],
      }),
    );

    const needs = element.querySelector('app-control-room section.needs')!;
    expect(clean(needs)).toContain('Silent worker');
    const list = element.querySelector('app-checklist')!;
    expect(needs.compareDocumentPosition(list) & Node.DOCUMENT_POSITION_FOLLOWING).toBeTruthy();
  });
});
