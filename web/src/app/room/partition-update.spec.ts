import { signal } from '@angular/core';
import { TestBed } from '@angular/core/testing';
import { Api, TokenNotRenewed } from '../data/api';
import { Follower } from '../data/follower';
import { Me } from '../data/me';
import type { ReadMe } from '../data/read';
import type { ReadPartitionUpdate, ReadPartitionUpdateRun } from '../data/read-instance';
import { StateStore } from '../data/state.store';
import { PartitionUpdate } from './partition-update';

const offered: ReadPartitionUpdate = { offered: true };
const run: ReadPartitionUpdateRun = {
  version: '1.1.0',
  from: '1.0.0',
  by: 'alice',
  since: '2026-12-22T09:50:00Z',
  state: 'goes_on',
};

const post = vi.fn();
const reread = vi.fn(async () => undefined);
const forget = vi.fn();
const me = signal<ReadMe | null>(null);
const connection = signal<'connecting' | 'live' | 'lost'>('live');

async function render(update: ReadPartitionUpdate, roles = ['admin'], own = '1.0.0') {
  me.set({ user: 'alice', roles });
  connection.set('live');
  TestBed.configureTestingModule({
    providers: [
      { provide: Api, useValue: { post } },
      { provide: Follower, useValue: { reread } },
      { provide: Me, useValue: { me, forget } },
      { provide: StateStore, useValue: { connection } },
    ],
  });
  const fixture = TestBed.createComponent(PartitionUpdate);
  const set = async (inputs: Record<string, unknown>) => {
    Object.entries(inputs).forEach(([name, value]) => fixture.componentRef.setInput(name, value));
    await fixture.whenStable();
  };
  document.body.append(fixture.nativeElement);
  await set({ update, own, newest: '1.1.0', now: Date.parse('2026-12-22T10:00:00Z') });
  return { fixture, element: fixture.nativeElement as HTMLElement, set };
}

const clean = (e: Element) => e.textContent!.replace(/\s+/g, ' ').trim();
const start = (element: HTMLElement) => element.querySelector<HTMLButtonElement>('button.start');
const dialog = () => document.querySelector<HTMLElement>('[role="dialog"]')!;
const inDialog = (label: string) =>
  [...dialog().querySelectorAll('button')].find((b) => clean(b) === label)!;

/** Opens the dialog and starts the update, answered by `response`. */
async function started(response: () => Promise<Response>): Promise<HTMLElement> {
  post.mockImplementationOnce(response);
  const { fixture, element } = await render(offered);
  start(element)!.click();
  await fixture.whenStable();
  inDialog('Start the update').click();
  await vi.waitFor(() => expect(reread).toHaveBeenCalled());
  await fixture.whenStable();
  expect(document.activeElement).toBe(element.querySelector('.answer'));
  return element;
}

const json = (body: unknown, status = 200) => async () =>
  new Response(JSON.stringify(body), { status });

beforeEach(() => {
  // jsdom has no layout, so the focus trap of the dialog would find nothing to focus.
  vi.spyOn(HTMLElement.prototype, 'getClientRects').mockReturnValue([{}] as never);
});

afterEach(() => {
  document.querySelectorAll('app-partition-update').forEach((e) => e.remove());
  vi.restoreAllMocks();
  [post, reread, forget].forEach((f) => f.mockClear());
});

describe('Update partition', () => {
  it('says why partition does not update itself, once', async () => {
    const why = 'the dispatcher was started without --pid-file';
    const { element, set } = await render({ offered: false, auto_refused: why, refused: why });
    expect(clean(element.querySelector('.auto-refused')!)).toBe(`partition does not update itself: ${why}.`);
    expect(element.querySelector('.refused')).toBeNull();
    await set({ update: { offered: false, auto_refused: why, refused: 'it is off' } });
    expect(element.querySelector('.refused')).not.toBeNull();
  });

  it('is offered to an admin only, and only when the dispatcher offers it', async () => {
    const { fixture, element, set } = await render(offered, ['operator']);
    expect(start(element)).toBeNull();
    me.set({ user: 'alice', roles: ['admin'] });
    await fixture.whenStable();
    expect(clean(start(element)!)).toBe('Update partition to 1.1.0');
    await set({ update: { offered: false } });
    expect(start(element)).toBeNull();
  });

  it('names both versions and the release notes first, and sends the version it showed', async () => {
    post.mockImplementationOnce(json({ version: 1, wanted_version: '1.1.0' }));
    const { fixture, element, set } = await render(offered);
    start(element)!.click();
    await fixture.whenStable();
    // Another release came out while the dialog was open.
    await set({ newest: '1.2.0' });

    const said = clean(dialog());
    expect(said).toContain('Update partition to 1.1.0?');
    expect(said).toContain('from version 1.0.0 to 1.1.0');
    expect(said).toContain('The web app is away for a moment');
    expect(said).toContain('Running sessions go on.');
    expect(dialog().querySelector('a')!.href).toBe(
      'https://github.com/GravionLabs/partition/releases/tag/v1.1.0',
    );
    inDialog('Cancel').click();
    await fixture.whenStable();
    expect(post).not.toHaveBeenCalled();

    await set({ newest: '1.1.0' });
    start(element)!.click();
    await fixture.whenStable();
    inDialog('Start the update').click();
    await vi.waitFor(() => expect(reread).toHaveBeenCalled());
    expect(post.mock.calls.map(([path, body]) => [path, body])).toEqual([
      ['/v1/update-partition', { version: '1.1.0' }],
    ]);
  });

  it('shows the command to copy where the web app may not', async () => {
    const written = vi.fn(async () => undefined);
    vi.stubGlobal('navigator', { clipboard: { writeText: written } });
    const command = 'partition update --version 1.1.0';
    const { fixture, element } = await render({ offered: false, refused: 'it is off', command });
    expect(start(element)).toBeNull();
    expect(clean(element.querySelector('.refused')!)).toBe(
      'The web app cannot update partition: it is off.',
    );
    expect(clean(element.querySelector('code:not(p code)')!)).toBe(command);
    element.querySelector<HTMLButtonElement>('.command button')!.click();
    await vi.waitFor(async () => {
      await fixture.whenStable();
      expect(clean(element.querySelector('.command button')!)).toBe('Copied');
    });
    expect(written).toHaveBeenCalledWith(command);
    vi.unstubAllGlobals();
  });

  it.each<[string, () => Promise<Response>, string]>([
    ['started', json({ wanted_version: '1.1.0' }), 'You started the update to 1.1.0.'],
    [
      'withdrawn',
      json({ error: 'release_withdrawn', message: 'it loses leases.' }, 409),
      'The release is withdrawn. Nothing was started. The reason: it loses leases.',
    ],
    ['a backup', json({ error: 'backup_runs' }, 409), 'A backup of the database runs.'],
    ['refused in another way', json({ error: 'invalid' }, 400), 'refused the change (status 400).'],
    ['failed', json({}, 500), 'The dispatcher failed, so it is not known'],
    ['lost', () => Promise.reject(new Error('gone')), 'No answer came, so it is not known'],
    ['not signed in', () => Promise.reject(new TokenNotRenewed()), 'Nothing was started'],
  ])('says what became of a start: %s', async (_, response, said) => {
    expect(clean((await started(response)).querySelector('.answer')!)).toContain(said);
  });

  it('shows the command of a refusal', async () => {
    const element = await started(
      json({ error: 'update_unsafe', message: 'no pid file', command: 'run this' }, 409),
    );
    expect(clean(element.querySelector('.command code')!)).toBe('run this');
    expect(forget).not.toHaveBeenCalled();
  });

  it('asks again who the person is after a missing right', async () => {
    const element = await started(json({ error: 'no_right' }, 403));
    expect(clean(element.querySelector('.answer')!)).toContain('needs the admin role');
    expect(forget).toHaveBeenCalled();
  });
});

describe('An update of partition', () => {
  it('says that it goes on while the dispatcher is away, and then what became of it', async () => {
    const { fixture, element, set } = await render({ offered: false, last: run });
    const goesOn = () => clean(element.querySelector('.goes-on')!);
    expect(clean(element.querySelector('.last')!)).toContain(
      'Running Update of partition from 1.0.0 to 1.1.0, started by alice',
    );
    expect(goesOn()).toContain('The release is checked and installed.');

    connection.set('lost');
    await fixture.whenStable();
    expect(goesOn()).toContain('The dispatcher is away, and the update goes on without it.');
    expect(goesOn()).toContain('This page asks again by itself');

    connection.set('live');
    await set({ own: '1.1.0' });
    expect(goesOn()).toContain('The dispatcher has the version.');

    await set({ update: { offered: false, last: { ...run, state: 'done', ended: run.since } } });
    expect(clean(element.querySelector('.last hx-tag')!)).toBe('Done');
    expect(goesOn()).toBe('');
    expect(element.querySelector('.reason')).toBeNull();
  });

  it('that failed shows the old version and why', async () => {
    const last = { ...run, state: 'failed' as const, ended: run.since, reason: 'it did not come up' };
    const { element, set } = await render({ offered: true, last });
    expect(clean(element.querySelector('.last hx-tag')!)).toBe('Failed');
    expect(clean(element.querySelector('.reason')!)).toBe(
      'The dispatcher has version 1.0.0. Why the update failed: it did not come up',
    );
    expect(start(element)).not.toBeNull();
    // A reader who does not see all gets no reason.
    await set({ update: { offered: false, last: { ...last, reason: undefined } } });
    expect(clean(element.querySelector('.reason')!)).toContain('The update failed.');
  });
});
