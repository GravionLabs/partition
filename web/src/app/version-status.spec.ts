import { signal } from '@angular/core';
import { TestBed } from '@angular/core/testing';
import { Api } from './data/api';
import { Follower } from './data/follower';
import { Me } from './data/me';
import type { ReadMe } from './data/read';
import type { ReadPartitionUpdate, ReadVersions } from './data/read-instance';
import { StateStore } from './data/state.store';
import { VersionStatus } from './version-status';

const versions = (partition_update: ReadPartitionUpdate, newer = true): ReadVersions => ({
  dispatcher_version: '1.0.0',
  newest_release: { version: '1.1.0', newer, read_at: '2026-12-22T09:00:00Z', unread: false },
  partition_update,
});

const post = vi.fn();
const reread = vi.fn(async () => undefined);
const read = vi.fn(async () => undefined);
const me = signal<ReadMe | null>(null);

async function render(state: ReadVersions | null, roles = ['admin']) {
  me.set({ user: 'alice', roles });
  TestBed.configureTestingModule({
    providers: [
      { provide: Api, useValue: { post } },
      { provide: Follower, useValue: { reread } },
      { provide: Me, useValue: { me, read, forget: vi.fn() } },
      { provide: StateStore, useValue: { connection: signal('live'), skew: signal(0) } },
    ],
  });
  const fixture = TestBed.createComponent(VersionStatus);
  fixture.componentRef.setInput('state', state);
  document.body.append(fixture.nativeElement);
  await fixture.whenStable();
  return { fixture, element: fixture.nativeElement as HTMLElement };
}

const clean = (e: Element) => e.textContent!.replace(/\s+/g, ' ').trim();
const trigger = (element: HTMLElement) => element.querySelector<HTMLButtonElement>('button.newer');
const panel = () => document.querySelector<HTMLElement>('.panel');
const start = () => panel()!.querySelector<HTMLButtonElement>('button.start');
const dialog = () => document.querySelector<HTMLElement>('hx-dialog-frame');
const inDialog = (label: string) =>
  [...dialog()!.querySelectorAll('button')].find((b) => clean(b) === label)!;

async function open(state: ReadVersions, roles?: string[]) {
  const rendered = await render(state, roles);
  trigger(rendered.element)!.click();
  await rendered.fixture.whenStable();
  return rendered;
}

beforeEach(() => {
  // jsdom has no layout, so the focus trap of the dialog would find nothing to focus.
  vi.spyOn(HTMLElement.prototype, 'getClientRects').mockReturnValue([{}] as never);
});

afterEach(() => {
  document.querySelectorAll('app-version-status').forEach((e) => e.remove());
  vi.restoreAllMocks();
  [post, reread, read].forEach((f) => f.mockClear());
});

describe('The newer release in the status bar', () => {
  it.each<[string, ReadVersions | null]>([
    ['without a state', null],
    ['without a release read', { dispatcher_version: '1.0.0' }],
    ['without a newer one', versions({ offered: false }, false)],
  ])('shows nothing %s', async (_, state) => {
    const { element } = await render(state);
    expect(element.textContent!.trim()).toBe('');
    expect(element.querySelector('hx-status-item')).toBeNull();
  });

  it('names the release, and on a click reads who the person is and names both versions', async () => {
    const { fixture, element } = await render(versions({ offered: true }), ['operator']);
    expect(clean(trigger(element)!)).toBe('1.1.0 available');
    expect(trigger(element)!.getAttribute('aria-label')).toBe('1.1.0 available');
    expect(panel()).toBeNull();
    expect(read).not.toHaveBeenCalled();

    trigger(element)!.click();
    await fixture.whenStable();

    expect(read).toHaveBeenCalled();
    expect(clean(panel()!)).toContain('The dispatcher has version 1.0.0.');
    expect(clean(panel()!)).toContain('Release 1.1.0 of partition is newer.');
    expect(start()).toBeNull();
  });

  it('shows an admin the reason and the command where the web app may not update', async () => {
    await open(versions({ offered: false, refused: 'it is off', command: 'partition update' }));
    expect(clean(panel()!.querySelector('.refused')!)).toContain('it is off');
    expect(clean(panel()!.querySelector('.command code')!)).toBe('partition update');
    expect(start()).toBeNull();
  });

  it('keeps the dialog when the popover closes, and sends the start', async () => {
    let answer!: (response: Response) => void;
    post.mockImplementationOnce(() => new Promise<Response>((resolve) => (answer = resolve)));
    const { fixture, element } = await open(versions({ offered: true }));
    start()!.click();
    await fixture.whenStable();

    // A click beside the popover, as one in the dialog is.
    document.body.click();
    await fixture.whenStable();

    expect(panel()).toBeNull();
    expect(clean(dialog()!)).toContain('from version 1.0.0 to 1.1.0');
    expect(dialog()!.querySelector('a')!.href).toBe(
      'https://github.com/GravionLabs/partition/releases/tag/v1.1.0',
    );

    inDialog('Start the update').click();
    await vi.waitFor(() => expect(post).toHaveBeenCalled());
    expect(post.mock.calls[0].slice(0, 2)).toEqual(['/v1/update-partition', { version: '1.1.0' }]);

    // The start is on its way while the popover is closed, and its answer is there when it opens.
    answer(new Response('{}'));
    await vi.waitFor(() => expect(reread).toHaveBeenCalled());
    trigger(element)!.click();
    await fixture.whenStable();
    expect(clean(panel()!.querySelector('.answer')!)).toBe('You started the update to 1.1.0.');
  });
});
