import { TestBed } from '@angular/core/testing';
import { Router } from '@angular/router';
import { Dispatcher, FakeSession, origin, state } from '../../testing/dispatcher';
import { App } from '../app';
import { appConfig } from '../app.config';
import { BROWSER } from '../auth/browser';
import { Session } from '../auth/session';
import { FETCH } from '../data/api';
import { Follower } from '../data/follower';
import type { ReadRelease, ReadSetting, ReadTask } from '../data/read';
import { commands, linked, repoReleases } from './releases';

let dispatcher: Dispatcher;
let element: HTMLElement;

async function settle(): Promise<void> {
  for (let i = 0; i < 3; i++) {
    await vi.advanceTimersByTimeAsync(1);
    TestBed.tick();
  }
}

async function render(
  releases: ReadRelease[],
  path = '/releases',
  tasks: ReadTask[] = [],
): Promise<void> {
  dispatcher.snapshot = state(10, { releases, tasks });
  TestBed.configureTestingModule({
    providers: [
      appConfig.providers,
      { provide: Session, useValue: new FakeSession() },
      { provide: FETCH, useValue: dispatcher.fetch },
      { provide: BROWSER, useValue: { href: () => origin + path, assign: () => undefined } },
    ],
  });
  const fixture = TestBed.createComponent(App);
  element = fixture.nativeElement as HTMLElement;
  document.body.append(element);
  void TestBed.inject(Router).navigateByUrl(path);
  await settle();
  await settle();
}

// Loaded once, so that no test waits for the code of the page.
beforeAll(async () => {
  await import('./releases-page');
});

const section = (repo: string, more: object | null = {}): ReadSetting => ({
  name: 'repository',
  repo,
  revision: 1,
  value: { on: true, release: more },
});

const open = (more: Partial<ReadRelease> = {}): ReadRelease => ({
  repo: 'acme/shop',
  number: 3,
  user: 'alice',
  step: 'approval',
  open: true,
  items: [40, 41],
  candidate: { commit: 'a'.repeat(40), version: '1.4.0', url: 'https://github.example/c' },
  run_url: 'https://github.example/runs/77',
  waiting: 'a person: approve it, or merge https://github.example/pull/44.',
  needs_person: true,
  commands: ['approve', 'stop'],
  ...more,
});

const ended = (more: Partial<ReadRelease> = {}): ReadRelease => ({
  repo: 'acme/shop',
  number: 2,
  user: 'alice',
  step: 'released',
  open: false,
  items: [39],
  candidate: { commit: 'b'.repeat(40), version: '1.3.0' },
  reason: 'merged into the default branch',
  ended_at: '2026-12-22T09:00:00Z',
  ...more,
});

const clean = (e: Element) => e.textContent!.replace(/\s+/g, ' ').trim();
const card = (repo: string) => element.querySelector(`[data-repo="${repo}"]`)!;
const lines = () => [...element.querySelectorAll('.command code')].map(clean);
const links = (e: Element) => [...e.querySelectorAll('a')].map((a) => a.getAttribute('href'));

describe('the page of the releases', () => {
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
    dispatcher.settings = [
      section('acme/shop'),
      section('acme/mobile'),
      section('acme/site', null),
    ];
  });

  afterEach(() => {
    TestBed.inject(Follower).stop();
    element.remove();
    vi.useRealTimers();
  });

  it('lists each repository with a release section, with its open release or none', async () => {
    await render([open()]);

    const repos = [...element.querySelectorAll('[data-repo]')].map((e) =>
      e.getAttribute('data-repo'),
    );
    expect(repos).toEqual(['acme/shop', 'acme/mobile']);
    expect(clean(card('acme/shop'))).toContain('Open release 3');
    expect(clean(card('acme/mobile'))).toContain('Open release: none');
  });

  const tested = (task: Partial<ReadTask>) => {
    const release = open({
      step: 'testing',
      waiting: 'the test of the candidate by acme/shop#task-7',
      needs_person: false,
      commands: ['stop'],
    });
    const tasks: ReadTask[] = [
      {
        repo: 'acme/shop',
        number: 7,
        kind: 'candidate',
        user: 'alice',
        step: 'running',
        sessions_used: 0,
        flow: { name: 'candidate', version: 1 },
        ...task,
      },
    ];
    return { release, tasks };
  };
  const waiting = () => clean(card('acme/shop').querySelector('.waiting')!);

  it('says that the test waits for a worker, and why, while its session has none', async () => {
    const { release, tasks } = tested({
      waiting: {
        repo: 'acme/shop',
        number: 7,
        user: 'alice',
        job: '1',
        role: 'candidate',
        reason: 'no_free_slot',
        since: '2026-12-23T09:00:00Z',
      },
    });
    await render([release], '/releases', tasks);

    expect(waiting()).toBe(
      'Waits for a worker for the test of the candidate by acme/shop#task-7. No suitable worker has a free slot.',
    );
  });

  it('names the task that tries the candidate once its session runs', async () => {
    const { release, tasks } = tested({});
    await render([release], '/releases', tasks);

    expect(waiting()).toBe('Waits for the test of the candidate by acme/shop#task-7');
  });

  it('shows the step, what it waits for, the candidate, the run and the items', async () => {
    await render([open()]);

    const shop = card('acme/shop');
    expect(clean(shop)).toContain('Waiting for approval');
    expect(clean(shop.querySelector('.waiting')!)).toBe(
      'Waits for a person: approve it, or merge https://github.example/pull/44.',
    );
    expect(links(shop.querySelector('.waiting')!)).toEqual(['https://github.example/pull/44']);
    expect(links(shop.querySelector('.candidate')!)).toEqual(['https://github.example/c']);
    expect(shop.querySelector('a.run')!.getAttribute('href')).toBe(
      'https://github.example/runs/77',
    );
    expect(links(shop.querySelector('.items')!)).toEqual([
      '/items/acme/shop/40',
      '/items/acme/shop/41',
    ]);
  });

  it('names the commands that apply, filled in, and copies one', async () => {
    const written: string[] = [];
    Object.defineProperty(navigator, 'clipboard', {
      configurable: true,
      value: { writeText: async (text: string) => void written.push(text) },
    });
    await render([open()]);

    expect(clean(card('acme/shop'))).toContain('What you can do');
    expect(lines()).toEqual([
      'partition release approve alice acme/shop 1.4.0',
      'partition release stop acme/shop',
    ]);
    element.querySelectorAll<HTMLButtonElement>('.command button')[0].click();
    await settle();

    expect(written).toEqual(['partition release approve alice acme/shop 1.4.0']);
    expect(clean(element.querySelector('.copied')!)).toContain('Copied');
  });

  it('shows the sentence alone when the dispatcher names no command', async () => {
    await render([open({ commands: undefined })]);

    expect(clean(card('acme/shop').querySelector('.waiting')!)).toContain('approve it');
    expect(element.querySelector('.command')).toBeNull();
    expect(clean(card('acme/shop'))).not.toContain('partition release');
  });

  it('shows the last ended release with version, time and outcome', async () => {
    await render([ended({ released_version: 'v1.3.0' })]);

    const shop = card('acme/shop');
    expect(clean(shop)).toContain('Released');
    expect(clean(shop.querySelector('.version')!)).toContain('Version v1.3.0');
    expect(shop.querySelector('.version time')!.getAttribute('datetime')).toBe(
      '2026-12-22T09:00:00Z',
    );
    expect(clean(shop.querySelector('.reason')!)).toBe('merged into the default branch');
  });

  it('shows the released version, not that of the candidate', async () => {
    await render([
      ended({
        candidate: { commit: 'b'.repeat(40), version: '0.3.0-rc017' },
        released_version: 'v0.3.0',
        reason: 'the release run succeeded with v0.3.0: https://github.example/releases/v0.3.0',
      }),
    ]);

    const shop = card('acme/shop');
    expect(clean(shop.querySelector('.version')!)).toContain('Version v0.3.0');
    expect(clean(shop.querySelector('.version')!)).not.toContain('rc017');
    expect(links(shop.querySelector('.reason')!)).toEqual([
      'https://github.example/releases/v0.3.0',
    ]);
  });

  it('calls the version of a candidate that, without a released one', async () => {
    await render([ended()]);

    const version = clean(card('acme/shop').querySelector('.version')!);
    expect(version).toContain('Candidate 1.3.0');
    expect(version).not.toContain('Version');
  });

  it.each([
    ['stopped', 'Stopped'],
    ['failed', 'Failed'],
  ])('shows why a %s release ended', async (step, word) => {
    await render([ended({ step, reason: 'the run failed: https://github.example/runs/1' })]);

    const shop = card('acme/shop');
    expect(clean(shop)).toContain(word);
    expect(clean(shop.querySelector('.reason')!)).toContain('the run failed');
    expect(links(shop.querySelector('.reason')!)).toEqual(['https://github.example/runs/1']);
  });

  it('follows the stream without a reload', async () => {
    await render([open({ step: 'building', needs_person: false, commands: ['stop'] })]);
    expect(clean(card('acme/shop'))).toContain('Building the candidate');
    expect(element.querySelector('.command')).toBeNull();

    dispatcher.snapshot = state(11, { releases: [open()] });
    dispatcher.stream.send({
      version: 1,
      position: 11,
      time: '2026-12-22T10:00:01Z',
      type: 'item.step_changed',
      item: null,
      release: { repo: 'acme/shop', number: 3 },
      data: { to: 'approval' },
    });
    await vi.advanceTimersByTimeAsync(2000);
    await settle();

    expect(clean(card('acme/shop'))).toContain('Waiting for approval');
    expect(lines().length).toBe(2);
  });

  it('says so when the settings cannot be read, and shows the releases', async () => {
    dispatcher.settingsReads.push(new TypeError('offline'));
    await render([open()]);

    expect(clean(element.querySelector('app-releases-page [role="alert"]')!)).toContain(
      'cannot be read',
    );
    expect(card('acme/shop')).not.toBeNull();
  });

  it('has its entry in the navigation and narrows to one repository', async () => {
    await render([open()], '/releases?repo=acme%2Fmobile');

    expect(element.querySelector('hx-nav-rail [aria-current]')!.textContent!.trim()).toBe(
      'Releases',
    );
    expect([...element.querySelectorAll('[data-repo]')].length).toBe(1);
    expect(card('acme/mobile')).not.toBeNull();
  });
});

describe('what the page shows', () => {
  it('puts what needs a person first and keeps a release of a repository without a section', () => {
    const list = repoReleases(
      [section('a/quiet')],
      [open({ repo: 'z/waits' }), ended({ repo: 'm/gone' })],
      '',
    );
    expect(list.map((r) => r.repo)).toEqual(['z/waits', 'a/quiet', 'm/gone']);
  });

  it('quotes what a shell would take otherwise', () => {
    const [approve] = commands(open({ candidate: { commit: 'c', version: "1;rm $'x" } }));
    expect(approve.line).toBe(`partition release approve alice acme/shop '1;rm $'\\''x'`);
  });

  it('names a candidate without a version by its commit', () => {
    const [approve] = commands(open({ candidate: { commit: 'abc' } }));
    expect(approve.line).toBe('partition release approve alice acme/shop abc');
  });

  it('keeps what ends a sentence out of an address', () => {
    expect(linked('see https://x.example/a; then (https://x.example/b).')).toEqual([
      { text: 'see ' },
      { text: 'https://x.example/a', href: 'https://x.example/a' },
      { text: '; then (' },
      { text: 'https://x.example/b', href: 'https://x.example/b' },
      { text: ').' },
    ]);
  });
});
