import { TestBed } from '@angular/core/testing';
import { Router } from '@angular/router';
import { Dispatcher, FakeSession, origin, state } from '../../testing/dispatcher';
import { App } from '../app';
import { appConfig } from '../app.config';
import { BROWSER } from '../auth/browser';
import { Session } from '../auth/session';
import { FETCH } from '../data/api';
import { Follower } from '../data/follower';
import type { ReadTask } from '../data/read';
import './tasks-page';

let dispatcher: Dispatcher;
let element: HTMLElement;

async function settle(ms = 0): Promise<void> {
  await vi.advanceTimersByTimeAsync(ms);
  TestBed.tick();
  await vi.advanceTimersByTimeAsync(0);
}

async function render(tasks: ReadTask[], path: string): Promise<void> {
  dispatcher.snapshot = state(1, { tasks });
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
  await settle(1);
  await settle(1);
}

const task = (number: number, more: Partial<ReadTask> = {}): ReadTask => ({
  repo: 'acme/shop',
  number,
  kind: 'sync',
  user: 'alice',
  step: 'failed',
  reason: 'the session failed',
  sessions_used: 1,
  flow: { name: 'sync', version: 1 },
  ended_at: '2026-12-22T09:00:00Z',
  ...more,
});

const dismissButton = (number: number) =>
  element.querySelector<HTMLButtonElement>(
    `button[aria-label="Dismiss task ${number} of acme/shop"]`,
  );
const dialog = () => document.querySelector<HTMLElement>('[role="dialog"]');
const inDialog = (label: string) =>
  [...dialog()!.querySelectorAll('button')].find((b) => b.textContent!.trim() === label)!;
const answer = () => element.querySelector('app-dismiss-task')!.textContent!.trim();
const posted = () =>
  dispatcher.requests
    .filter((r) => r.url.pathname === '/v1/dismiss-task')
    .map((r) => JSON.parse(String(r.init.body)));

beforeEach(() => {
  vi.useFakeTimers({ now: Date.parse('2026-12-22T10:00:00Z') });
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
});

afterEach(() => {
  TestBed.inject(Follower).stop();
  element.remove();
  vi.restoreAllMocks();
  vi.useRealTimers();
});

describe.each([
  ['the row of "Needs you"', '/'],
  ['the page of the tasks', '/tasks'],
])('Dismiss on %s', (_, path) => {
  it('asks first, then dismisses; the list and the title of the tab follow', async () => {
    await render([task(3)], path);
    expect(document.title).toMatch(/^\(1\) /);

    dismissButton(3)!.click();
    await settle(1);
    expect(dialog()!.textContent).toContain('Dismiss task 3 of acme/shop?');
    inDialog('Cancel').click();
    await settle(1);
    expect(posted()).toEqual([]);

    dismissButton(3)!.click();
    await settle(1);
    dispatcher.snapshot = state(2, { tasks: [task(3, { dismissed_by: 'alice' })] });
    inDialog('Dismiss task').click();
    await settle(1);

    expect(posted()).toEqual([{ repo: 'acme/shop', number: 3 }]);
    expect(answer()).toBe('acme/shop task 3: Dismissed.');
    expect(dismissButton(3)).toBeNull();
    expect(document.title).not.toMatch(/^\(/);
  });

  it('says why the dispatcher refused', async () => {
    dispatcher.dismissals.push(
      new Response(JSON.stringify({ error: 'not_failed' }), { status: 409 }),
    );
    await render([task(3)], path);
    dismissButton(3)!.click();
    await settle(1);
    inDialog('Dismiss task').click();
    await settle(1);

    expect(answer()).toContain('This task did not fail');
    expect(dismissButton(3)).not.toBeNull();
  });

  it('is offered only for a task that still asks, to who may', async () => {
    await render(
      [
        task(1, { overtaken_by: 2 }),
        task(3, { dismissed_by: 'bob' }),
        task(4, { settled: 'pull_merged' }),
        task(5, { user: 'bob' }),
        task(6),
      ],
      path,
    );

    expect([1, 3, 4, 5, 6].filter((n) => dismissButton(n))).toEqual([6]);
  });
});

describe('The page of the tasks', () => {
  it('says why a failed task asks nothing anymore', async () => {
    await render(
      [
        task(1, { overtaken_by: 5 }),
        task(2, { dismissed_by: 'bob', overtaken_by: 5 }),
        task(3, { settled: 'pull_merged' }),
        task(4, { settled: 'pull_closed' }),
        task(6, { settled: 'pull_clean' }),
        task(7),
      ],
      '/tasks',
    );
    const row = (n: number) =>
      element
        .querySelector(`app-tasks-page li[data-task="${n}"]`)!
        .textContent!.replace(/\s+/g, ' ');

    expect(row(1)).toContain('Overtaken by task 5.');
    expect(row(2)).toContain('Dismissed by bob.');
    expect(row(2)).not.toContain('Overtaken');
    expect(row(3)).toContain('Its release pull request is merged.');
    expect(row(4)).toContain('Its release pull request is closed.');
    expect(row(6)).toContain('Its release pull request no longer conflicts.');
    expect(row(7)).not.toMatch(/Overtaken|Dismissed|release pull request is/);
  });
});
