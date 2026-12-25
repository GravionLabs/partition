import { TestBed } from '@angular/core/testing';
import { Router } from '@angular/router';
import { Dispatcher, FakeSession, origin, state } from '../../testing/dispatcher';
import { App } from '../app';
import { appConfig } from '../app.config';
import { BROWSER } from '../auth/browser';
import { Session } from '../auth/session';
import { FETCH } from '../data/api';
import { Follower } from '../data/follower';
import type { ReadState, ReadUnreadableRepo } from '../data/read';
import { needsYou } from './needs';
import { repositories } from './view';

const since = '2026-12-22T09:55:00Z';
const entry = (more: Partial<ReadUnreadableRepo> = {}): ReadUnreadableRepo => ({
  repo: 'acme/shop',
  code: 'not_reachable',
  reason: 'the repository is gone or the GitHub App is not installed for it',
  since,
  ...more,
});

let dispatcher: Dispatcher;
/** Whether a test rendered the app, whose follower has to stop. */
let started = false;

async function render(snapshot: ReadState, path = '/'): Promise<HTMLElement> {
  dispatcher.snapshot = snapshot;
  TestBed.configureTestingModule({
    providers: [
      appConfig.providers,
      { provide: Session, useValue: new FakeSession() },
      { provide: FETCH, useValue: dispatcher.fetch },
      { provide: BROWSER, useValue: { href: () => origin + path, assign: () => undefined } },
    ],
  });
  const fixture = TestBed.createComponent(App);
  started = true;
  await TestBed.inject(Router).navigateByUrl(path);
  await new Promise((resolve) => setTimeout(resolve));
  await fixture.whenStable();
  return fixture.nativeElement as HTMLElement;
}

const banner = (element: HTMLElement) => element.querySelector<HTMLElement>('app-unreadable-banner')!;
const warnings = (element: HTMLElement) =>
  [...banner(element).querySelectorAll('hx-message')].map((m) =>
    [...m.querySelectorAll('p')].map((p) => p.textContent!.replace(/\s+/g, ' ').trim()),
  );

describe('a repository the reader cannot read', () => {
  beforeEach(() => {
    vi.spyOn(Date, 'now').mockReturnValue(Date.parse('2026-12-22T10:00:00Z'));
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
    if (started) {
      TestBed.inject(Follower).stop();
    }
    started = false;
    vi.restoreAllMocks();
  });

  it.each(['/', '/board', '/items', '/releases', '/tasks', '/workers'])(
    'is warned about on %s with the reason, what to do and its age',
    async (path) => {
      const element = await render(
        state(1, {
          unreadable_repos: [entry({ code: 'base_branch_missing', branch: 'release/next' })],
        }),
        path,
      );

      const [[name, why, todo, age]] = warnings(element);
      expect([name, why, todo]).toEqual([
        'acme/shop cannot be read',
        'The base branch release/next does not exist.',
        'Create the branch again, or set another base in the settings of the repository.',
      ]);
      expect(age).toContain('Failing since 5 min ago');
      expect(banner(element).querySelector('[role="status"]')!.textContent).toBe(
        'acme/shop cannot be read.',
      );
    },
  );

  it('warns about each, and shows a code it does not know as it is', async () => {
    const element = await render(
      state(1, {
        unreadable_repos: [
          entry({ code: 'no_permission' }),
          entry({ repo: 'acme/web', code: 'moved_away' as ReadUnreadableRepo['code'] }),
          entry({ repo: 'acme/api', code: 'read_failed' }),
        ],
      }),
    );

    expect(warnings(element).map((w) => w.slice(0, 2))).toEqual([
      ['acme/shop cannot be read', 'The GitHub App may not read the repository.'],
      ['acme/web cannot be read', 'moved_away'],
      ['acme/api cannot be read', 'The last read failed.'],
    ]);
  });

  it('shows nothing without an entry', async () => {
    const element = await render(state(1));

    expect(banner(element).querySelector('hx-message')).toBeNull();
    expect(banner(element).textContent!.trim()).toBe('');
  });

  it('lists under Needs you what waits for a person, with its age', () => {
    const s = state(1, {
      unreadable_repos: [
        entry({ code: 'base_branch_missing', branch: 'main' }),
        entry({ repo: 'acme/web' }),
        entry({ repo: 'acme/api', code: 'read_failed' }),
        entry({ repo: 'acme/new', code: 'moved_away' as ReadUnreadableRepo['code'] }),
      ],
    });

    const rows = needsYou(s, '', Date.parse(s.read_at));

    expect(rows.map((r) => [r.tag, r.key, r.since, r.href])).toEqual([
      [
        'Unreadable repository',
        `unreadable acme/shop ${since}`,
        since,
        'https://github.com/acme/shop/branches',
      ],
      [
        'Unreadable repository',
        `unreadable acme/web ${since}`,
        since,
        'https://github.com/acme/web',
      ],
    ]);
    expect(needsYou(s, 'acme/web', 0).map((r) => r.repo)).toEqual(['acme/web']);
    // Each can be chosen in the filter, also one without a row.
    expect(repositories(s, '')).toEqual(['acme/api', 'acme/new', 'acme/shop', 'acme/web']);
  });
});
