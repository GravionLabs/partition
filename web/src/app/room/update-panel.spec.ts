import { signal } from '@angular/core';
import { TestBed } from '@angular/core/testing';
import { Api, TokenNotRenewed } from '../data/api';
import { Follower } from '../data/follower';
import { Me } from '../data/me';
import type { ReadMe } from '../data/read';
import type { ReadVersions } from '../data/read-instance';
import { UpdatePanel } from './update-panel';

const lacking = [
  { user: 'alice', name: 'mac', reason: 'no update to the version was started', asked: true },
  { user: 'bob', name: 'box', reason: 'follow_version does not allow it', asked: false },
];
const offered: ReadVersions = {
  dispatcher_version: '1.1.0',
  workers_update: { offered: true, lacking },
};
const update = {
  version: '1.1.0',
  by: 'alice',
  since: '2026-12-22T09:50:00Z',
  state: 'goes_on' as const,
  stopped: false,
  lacking: [],
};

const post = vi.fn();
const reread = vi.fn(async () => undefined);
const forget = vi.fn();
const me = signal<ReadMe | null>(null);

async function render(versions: ReadVersions, roles = ['admin']) {
  me.set({ user: 'alice', roles });
  TestBed.configureTestingModule({
    providers: [
      { provide: Api, useValue: { post } },
      { provide: Follower, useValue: { reread } },
      { provide: Me, useValue: { me, forget } },
    ],
  });
  const fixture = TestBed.createComponent(UpdatePanel);
  fixture.componentRef.setInput('versions', versions);
  fixture.componentRef.setInput('now', Date.parse('2026-12-22T10:00:00Z'));
  document.body.append(fixture.nativeElement);
  await fixture.whenStable();
  const element = fixture.nativeElement as HTMLElement;
  return { fixture, element };
}

const clean = (e: Element) => e.textContent!.replace(/\s+/g, ' ').trim();
const start = (element: HTMLElement) => element.querySelector<HTMLButtonElement>('button.start');
const dialog = () => document.querySelector<HTMLElement>('[role="dialog"]');
const inDialog = (label: string) =>
  [...dialog()!.querySelectorAll('button')].find((b) => clean(b) === label)!;

/** Opens the dialog and starts the update, answered by `response`. */
async function started(response: () => Promise<Response>): Promise<string> {
  post.mockImplementationOnce(response);
  const { fixture, element } = await render(offered);
  start(element)!.click();
  await fixture.whenStable();
  inDialog('Start the update').click();
  await vi.waitFor(() => expect(reread).toHaveBeenCalled());
  await fixture.whenStable();
  const answer = element.querySelector('.answer')!;
  expect(document.activeElement).toBe(answer);
  return clean(answer);
}

const json = (body: unknown, status = 200) => async () =>
  new Response(JSON.stringify(body), { status });

beforeEach(() => {
  // jsdom has no layout, so the focus trap of the dialog would find nothing to focus.
  vi.spyOn(HTMLElement.prototype, 'getClientRects').mockReturnValue([{}] as never);
});

afterEach(() => {
  document.querySelectorAll('app-update-panel').forEach((e) => e.remove());
  vi.restoreAllMocks();
  [post, reread, forget].forEach((f) => f.mockClear());
});

describe('The versions on the page of the workers', () => {
  it('names a newer release, and says when it could not be read', async () => {
    const newest = { version: '1.2.0', newer: true, unread: false, read_at: update.since };
    const { fixture, element } = await render({ dispatcher_version: '1.1.0', newest_release: newest });
    const said = () => [...element.querySelectorAll('.newest')].map(clean);

    expect(clean(element)).toContain('The dispatcher has version 1.1.0.');
    expect(said()).toEqual(['Release 1.2.0 of partition is newer.']);

    fixture.componentRef.setInput('versions', {
      newest_release: { newer: false, unread: true, read_at: update.since },
    });
    await fixture.whenStable();
    expect(said()).toEqual([
      expect.stringContaining('Whether there is a newer release could not be read'),
    ]);
    fixture.componentRef.setInput('versions', {
      newest_release: { ...newest, version: '1.1.0', newer: false },
    });
    await fixture.whenStable();
    expect(said()).toEqual([]);
  });

  it('shows the update that goes on, whose turn it is and why the one before stopped', async () => {
    const turn = { user: 'alice', name: 'mac' };
    const before = { version: '1.1.0', by: 'bob', since: update.since, turn, reason: 'no network' };
    const { element } = await render({ update: { ...update, turn, before } });

    expect(clean(element.querySelector('.update hx-tag')!)).toBe('Running');
    expect(element.querySelector('.update hx-tag .hx-tag-icon')!.className.split(' ')).toEqual(expect.arrayContaining(['pi-spinner', 'pi-spin']));
    expect(clean(element.querySelector('.update')!)).toContain(
      'Update of the workers to 1.1.0, started by alice',
    );
    expect(clean(element.querySelector('.line')!)).toBe('It is the turn of alice/mac.');
    expect(clean(element.querySelector('.before')!)).toMatch(
      /started by bob .* It stopped at alice\/mac: no network$/,
    );
  });

  it('offers the update of partition to the newest release', async () => {
    const { element } = await render({
      dispatcher_version: '1.1.0',
      newest_release: { version: '1.2.0', newer: true, unread: false, read_at: update.since },
      partition_update: { offered: true },
    });
    expect(clean(start(element)!)).toBe('Update partition to 1.2.0');
  });

  it('says why no update can be started', async () => {
    const { element } = await render({
      dispatcher_version: 'dev',
      workers_update: { offered: false, refused: 'the dispatcher is a build of its own', lacking },
    });
    expect(clean(element)).toContain('can be started: the dispatcher is a build of its own.');
    expect(start(element)).toBeNull();
  });
});

describe('Update the workers', () => {
  it('is offered to an admin only, and only when the dispatcher offers it', async () => {
    const { fixture, element } = await render(offered, ['operator']);
    expect(start(element)).toBeNull();
    me.set({ user: 'alice', roles: ['admin'] });
    await fixture.whenStable();
    expect(start(element)).not.toBeNull();
    fixture.componentRef.setInput('versions', {
      ...offered,
      workers_update: { offered: false, lacking },
    });
    await fixture.whenStable();
    expect(start(element)).toBeNull();
  });

  it('names the version and the workers first, and sends neither', async () => {
    post.mockImplementationOnce(json({ version: 1, wanted_version: '1.1.0', changed: true }));
    const { fixture, element } = await render(offered);
    start(element)!.click();
    await fixture.whenStable();

    expect(clean(dialog()!)).toContain('Update the workers to 1.1.0?');
    const list = (of: string) => [...dialog()!.querySelectorAll(`.${of} li`)].map(clean);
    expect(list('asked')).toEqual(['alice/mac']);
    expect(list('passed')).toEqual(['bob/box: follow_version does not allow it']);

    inDialog('Cancel').click();
    await fixture.whenStable();
    expect(post).not.toHaveBeenCalled();

    start(element)!.click();
    await fixture.whenStable();
    inDialog('Start the update').click();
    await vi.waitFor(() => expect(reread).toHaveBeenCalled());
    expect(post.mock.calls.map(([path, body]) => [path, body])).toEqual([
      ['/v1/update-workers', {}],
    ]);
  });

  it.each<[string, () => Promise<Response>, string]>([
    ['started', json({ wanted_version: '1.1.0', changed: true }), 'The update to 1.1.0 is started.'],
    [
      'started by someone else',
      json({ wanted_version: '1.1.0', changed: false }),
      'The update to 1.1.0 goes on already.',
    ],
    [
      'withdrawn',
      json({ error: 'release_withdrawn', message: 'it loses leases' }, 409),
      'The release of the dispatcher is withdrawn. The reason: it loses leases',
    ],
    ['refused in another way', json({ error: 'invalid' }, 400), 'refused the change (status 400).'],
    ['failed', json({}, 500), 'The dispatcher failed, so it is not known'],
    ['lost', () => Promise.reject(new Error('gone')), 'No answer came, so it is not known'],
    [
      'not signed in',
      () => Promise.reject(new TokenNotRenewed()),
      'Your sign-in could not be renewed. Nothing was started',
    ],
  ])('says what became of a start: %s', async (_, response, said) => {
    expect(await started(response)).toContain(said);
  });

  it('asks again who the person is after a missing right', async () => {
    expect(await started(json({ error: 'no_right' }, 403))).toContain('needs the admin role');
    expect(forget).toHaveBeenCalled();
  });
});
