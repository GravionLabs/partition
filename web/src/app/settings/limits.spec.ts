import { TestBed } from '@angular/core/testing';
import { Router } from '@angular/router';
import { Dispatcher, FakeSession, origin } from '../../testing/dispatcher';
import { App } from '../app';
import { appConfig } from '../app.config';
import { BROWSER } from '../auth/browser';
import { Session } from '../auth/session';
import { FETCH } from '../data/api';
import { Follower } from '../data/follower';
import type { ReadLimitKey, ReadLimits, ReadLimitSubject } from '../data/read-limits';
import { changed, describeLimits, groupsOf, isDirty, without } from './limits';

const key = (name: string, kind: ReadLimitKey['kind'], def = '', more = {}): ReadLimitKey => ({
  key: name,
  kind,
  default: def,
  ...more,
});

const flowKeys = () => [
  key('budget', 'number', '5', {
    max: 1000,
    by: 'bob',
    at: '2026-12-21T10:00:00Z',
  }),
  key('conflict_budget', 'number', '5', { max: 1000 }),
  key('checks_timeout_minutes', 'number', '60', { max: 10080 }),
  key('base_timeout_minutes', 'number', '120', { max: 10080 }),
  key('repeat_review', 'choice', '', { choice: 'changes' }),
  key('roles.review.tier', 'tier', 'strong'),
];

const subject = (
  name: ReadLimitSubject['name'],
  title: string,
  keys: ReadLimitKey[],
  value: ReadLimitSubject['value'] = null,
  revision = value ? 3 : 0,
): ReadLimitSubject => ({ name, title, keys, value, revision });

const limits = (more: Partial<ReadLimits> = {}): ReadLimits => ({
  version: 1,
  may_change: true,
  policies: [
    {
      ...subject('flow:standard', 'standard', flowKeys(), { budget: 8 }),
      flow: 'default',
    },
    {
      ...subject('flow:other', 'other', [key('budget', 'number', '5', { max: 1000 })]),
    },
  ],
  tasks: [
    subject('task:observe', 'observe', [
      key('tier', 'tier', 'strong'),
      key('budget', 'number', '3', { max: 1000 }),
      key('run_cost_usd', 'amount', '5'),
    ]),
  ],
  backup: subject('backup', 'backup', [
    key('at', 'time'),
    key('time_zone', 'zone'),
    key('warn_after', 'text'),
  ]),
  ...more,
});

describe('the rules of the limits', () => {
  const keys = flowKeys();

  it('sends only what was changed, and takes an emptied key out', () => {
    expect(
      changed({ budget: 8 }, keys, {
        budget: '',
        conflict_budget: '',
        checks_timeout_minutes: '30',
        'roles.review.tier': 'cheap',
        repeat_review: 'changes',
      }),
    ).toEqual({
      value: {
        checks_timeout_minutes: 30,
        roles: { review: { tier: 'cheap' } },
        repeat_review: 'changes',
      },
    });
    expect(changed({ budget: 8 }, keys, { budget: '' })).toEqual({
      value: null,
    });
  });

  it('says what is wrong with a number', () => {
    for (const budget of ['0', '1001', '2.5']) {
      expect(changed(null, keys, { budget })).toEqual({
        errors: { budget: 'Give a whole number from 1 to 1000.' },
      });
    }
  });

  it('knows a change from the value in force', () => {
    expect(isDirty({ budget: 8 }, keys, { budget: '8', conflict_budget: '' })).toBe(false);
    expect(isDirty({ budget: 8 }, keys, { budget: '' })).toBe(true);
  });

  it('takes one key out, of a role too', () => {
    const value = {
      budget: 8,
      roles: { review: { tier: 'a' }, fix: { tier: 'b' } },
    };
    expect(without(value, 'roles.review.tier')).toEqual({
      budget: 8,
      roles: { fix: { tier: 'b' } },
    });
    expect(without({ roles: { review: { tier: 'a' } } }, 'roles.review.tier')).toBeNull();
  });

  it('groups the limits of a policy and describes a value', () => {
    expect(groupsOf('flow:x', keys).map((g) => [g.title, g.keys.map((k) => k.key)])).toEqual([
      ['Tries', ['budget', 'conflict_budget']],
      ['Waiting', ['checks_timeout_minutes', 'base_timeout_minutes']],
      ['Sessions', ['repeat_review', 'roles.review.tier']],
    ]);
    expect(describeLimits({ budget: 2, roles: { review: { tier: 'cheap' } } })).toEqual([
      'Sessions per item: 2',
      'Tier of review: cheap',
    ]);
    expect(describeLimits(null)).toEqual(['Every value has its default']);
  });
});

describe('the pages of the limits', () => {
  let dispatcher: Dispatcher;
  let element: HTMLElement;
  let answer: ReadLimits | { error: string };

  async function settle(ms = 0): Promise<void> {
    await vi.advanceTimersByTimeAsync(ms);
    TestBed.tick();
    await vi.advanceTimersByTimeAsync(0);
    TestBed.tick();
  }

  async function open(path: string): Promise<void> {
    await TestBed.inject(Router).navigateByUrl(path);
    await settle(1);
  }

  async function render(path: string): Promise<void> {
    const fetch: typeof globalThis.fetch = async (input, init) => {
      if (new URL(String(input), origin).pathname !== '/v1/limits') {
        return dispatcher.fetch(input, init);
      }
      return new Response(JSON.stringify(answer), {
        status: 'error' in answer ? 403 : 200,
      });
    };
    TestBed.configureTestingModule({
      providers: [
        appConfig.providers,
        { provide: Session, useValue: new FakeSession() },
        { provide: FETCH, useValue: fetch },
        {
          provide: BROWSER,
          useValue: {
            href: () => origin + '/settings',
            assign: () => undefined,
          },
        },
      ],
    });
    element = TestBed.createComponent(App).nativeElement as HTMLElement;
    document.body.append(element);
    await open('/settings/' + path);
  }

  beforeEach(() => {
    Element.prototype.scrollIntoView = () => undefined;
    vi.useFakeTimers({ now: Date.parse('2026-12-22T10:00:00Z') });
    window.matchMedia = (query: string) =>
      ({
        matches: false,
        media: query,
        addEventListener: () => undefined,
        removeEventListener: () => undefined,
      }) as unknown as MediaQueryList;
    dispatcher = new Dispatcher();
    answer = limits();
  });

  afterEach(() => {
    TestBed.inject(Follower).stop();
    element.remove();
    document.querySelectorAll('.cdk-overlay-container').forEach((e) => e.remove());
    vi.useRealTimers();
  });

  const page = () => element.querySelector('app-limits-page')!;
  const text = (e: Element = page()) => e.textContent!.replace(/\s+/g, ' ').trim();
  const form = () => page().querySelector<HTMLFormElement>('form')!;
  const row = (name: string) => page().querySelector<HTMLElement>(`[data-key="${name}"]`)!;
  const input = (name: string) => row(name).querySelector<HTMLInputElement>('input, textarea')!;
  const type = async (name: string, value: string) => {
    const field = input(name);
    field.value = value;
    field.dispatchEvent(new Event('input', { bubbles: true }));
    if (field.closest('hx-input-number')) {
      field.dispatchEvent(new FocusEvent('blur'));
    }
    if (field.closest('hx-time-picker')) {
      field.dispatchEvent(new KeyboardEvent('keydown', { key: 'Enter' }));
    }
    await settle();
  };
  const press = async (label: string, of: ParentNode = page()) => {
    [...of.querySelectorAll('button')].find((b) => text(b) === label)!.click();
    await settle(1);
  };
  const subjectButton = async (name: string) => {
    page().querySelector<HTMLButtonElement>(`[data-subject="${name}"]`)!.click();
    await settle(1);
  };
  const address = () => TestBed.inject(Router).url;
  const selected = () => text(page().querySelector('[role="tab"][aria-selected="true"]')!);
  const dialog = () =>
    [...document.querySelectorAll<HTMLElement>('[role="dialog"]')].at(-1) ?? null;
  const posts = () =>
    dispatcher.requests
      .filter((r) => r.init.method === 'POST')
      .map((r) => JSON.parse(String(r.init.body)));
  const primary = () =>
    [...page().querySelectorAll('button.hx-button')].filter(
      (b) => !/hx-button-(text|outlined|secondary|link)\b/.test(b.className),
    );

  it('has a tab for each policy, with its limits in three groups', async () => {
    await render('flows');

    expect([...page().querySelectorAll('[data-subject]')].map((b) => text(b))).toEqual([
      'standard (flow default)',
      'other',
    ]);
    expect(page().querySelectorAll('form')).toHaveLength(1);
    expect([...page().querySelectorAll('h3')].map((h) => text(h))).toEqual([
      'Tries',
      'Waiting',
      'Sessions',
    ]);
    await subjectButton('flow:other');
    expect(page().querySelectorAll('form')).toHaveLength(1);
    expect(form().getAttribute('aria-label')).toBe('Limits of other');
    expect(address()).toBe('/settings/flows/other');
    expect(selected()).toBe('other');
  });

  it('shows the tab the address names, and the first for a name that is not there', async () => {
    await render('flows/other');
    expect(selected()).toBe('other');
    expect(form().getAttribute('aria-label')).toBe('Limits of other');

    await open('/settings/flows/gone');
    expect(selected()).toBe('standard (flow default)');
    await open('/settings/flows/other');
    expect(selected()).toBe('other');
  });

  it('shows the title of one subject alone, without tabs', async () => {
    answer = limits({ tasks: [] });
    await render('tasks');

    expect(page().querySelector('[role="tablist"], [role="tab"], [role="tabpanel"]')).toBeNull();
    expect(text(page().querySelector('h2')!)).toBe('Backup');
    expect(form().getAttribute('aria-label')).toBe('Limits of backup');
  });

  it('asks when the back button names another tab than the one with input', async () => {
    await render('flows/standard');
    await type('budget', '2');

    await open('/settings/flows/other');
    expect(selected()).toBe('standard (flow default)');
    expect(input('budget').value).toBe('2');
    await press('Keep editing', dialog()!);
    expect(address()).toBe('/settings/flows/standard');
    expect(input('budget').value).toBe('2');

    await open('/settings/flows/other');
    await press('Discard', dialog()!);
    expect(selected()).toBe('other');
    expect(input('budget').value).toBe('');
  });

  it('shows the value in force, names a default and sets a set value back', async () => {
    await render('flows');

    expect(input('budget').value).toBe('8');
    expect(text(row('budget'))).toContain('Overridden, instead of 5 (default)');
    expect(text(row('budget'))).toContain('Set by bob');
    expect(input('conflict_budget').value).toBe('');
    expect(text(row('conflict_budget'))).toContain('In force: 5 (default)');
    expect(text(row('conflict_budget'))).not.toContain('Reset');
    await press('Reset', row('budget'));
    expect(text(row('budget'))).toContain('In force: 5 (default)');
    await press('Save changes');
    await press('Change', dialog()!);
    expect(posts()).toEqual([{ name: 'flow:standard', revision: 3, value: null }]);
  });

  it('removes a key that the flow does not know', async () => {
    answer = limits({
      policies: [
        subject('flow:standard', 'standard', [key('repeat_review', 'text', '', { unused: true })], {
          repeat_review: 'changes',
        }),
      ],
    });
    await render('flows');

    expect(text(row('repeat_review'))).toContain('has no effect');
    await press('Remove', row('repeat_review'));
    await press('Change', dialog()!);
    expect(posts()).toEqual([{ name: 'flow:standard', revision: 3, value: null }]);
  });

  const oldKeys = (...names: string[]) =>
    limits({
      policies: [
        subject(
          'flow:standard',
          'standard',
          [
            key('budget', 'number', '5', { max: 1000 }),
            ...names.map((name) => key(name, 'text', '', { unused: true })),
          ],
          Object.fromEntries(names.map((name) => [name, 'x'])),
        ),
      ],
    });

  const refusal = (message: string) => Dispatcher.answer({ error: 'invalid_value', message }, 400);

  it('says a refusal about an unused key at that key', async () => {
    answer = oldKeys('repeat_review');
    await render('flows');
    await type('budget', '7');
    dispatcher.changes.push(refusal('flows.standard.repeat_review: flow default v1 does not know it'));
    await press('Save changes');
    await press('Change', dialog()!);

    expect(text(row('repeat_review').querySelector('[role="alert"]')!)).toContain(
      'flow default v1 does not know it',
    );
    expect(input('budget').value).toBe('7');
  });

  it('removes all unused keys at once', async () => {
    answer = oldKeys('repeat_review', 'old_key');
    await render('flows');
    await press('Remove all unused', row('old_key'));
    await press('Change', dialog()!);

    expect(posts()).toEqual([{ name: 'flow:standard', revision: 3, value: null }]);
  });

  it('keeps what was typed when an unused key is removed', async () => {
    answer = oldKeys('repeat_review');
    await render('flows');
    await type('budget', '7');
    dispatcher.changes.push(
      Dispatcher.answer({ setting: { name: 'flow:standard', revision: 9, value: null } }, 200),
    );
    await press('Remove', row('repeat_review'));
    await press('Change', dialog()!);

    expect(input('budget').value).toBe('7');
    expect(text()).not.toContain('changed while you were typing');
    await press('Save changes');
    await press('Change', dialog()!);
    expect(posts().at(-1)).toEqual({
      name: 'flow:standard',
      revision: 9,
      value: { budget: 7 },
    });
  });

  it('says that the setting changed when someone else was faster than a removal', async () => {
    answer = oldKeys('repeat_review');
    await render('flows');
    await type('budget', '7');
    dispatcher.changes.push(
      Dispatcher.answer(
        {
          error: 'changed_since',
          setting: {
            name: 'flow:standard',
            revision: 8,
            value: { budget: 2, repeat_review: 'x' },
            by: 'carol',
          },
        },
        409,
      ),
      Dispatcher.answer(
        {
          setting: { name: 'flow:standard', revision: 9, value: { budget: 2 } },
        },
        200,
      ),
    );
    await press('Remove', row('repeat_review'));
    await press('Change', dialog()!);
    await press('Change', dialog()!);

    expect(posts().at(-1)).toEqual({
      name: 'flow:standard',
      revision: 8,
      value: { budget: 2 },
    });
    expect(input('budget').value).toBe('7');
    expect(text()).toContain('changed while you were typing');
  });

  it('does the same for each kind of task and for the backup', async () => {
    answer = limits({ backup_command: false });
    await render('tasks');

    expect([...page().querySelectorAll('[data-subject]')].map((b) => text(b))).toEqual([
      'observe',
      'Backup',
    ]);
    expect(input('tier').value).toBe('');
    expect(text(row('tier'))).toContain('In force: strong (default)');
    expect(text(row('budget'))).toContain('Sessions per task');
    expect(text(row('run_cost_usd'))).toContain('In force: 5 (default)');
    expect(text()).toContain('No backup runs');
    await subjectButton('backup');
    expect(row('at').querySelector('hx-time-picker')).not.toBeNull();
    expect(text(row('warn_after'))).toContain('In force: not set (default)');
  });

  it('has one primary button, and validates a number, an amount and a time', async () => {
    await render('tasks');
    expect(primary().map((b) => text(b))).toEqual(['Save changes']);
    expect(row('budget').querySelector('hx-input-number')).not.toBeNull();
    expect(form().hasAttribute('hxForm')).toBe(true);

    await type('budget', '0');
    await type('run_cost_usd', '12,5');
    await press('Save changes');
    expect(text(row('budget'))).toContain('Give a whole number from 1 to 1000.');
    expect(text(row('run_cost_usd'))).toContain('Give a positive amount with a point');
    expect(posts()).toEqual([]);

    await type('budget', '4');
    await type('run_cost_usd', '12.5');
    await press('Save changes');
    await press('Change', dialog()!);
    expect(posts()).toEqual([
      {
        name: 'task:observe',
        revision: 0,
        value: { budget: 4, run_cost_usd: 12.5 },
      },
    ]);
  });

  it('asks for a time zone with a time of the backup, and says a refusal at its field', async () => {
    answer = limits({ tasks: [] });
    await render('tasks');
    await type('at', '03:00');
    await press('Save changes');
    expect(text(row('time_zone'))).toContain('needs a time zone');
    expect(posts()).toEqual([]);

    await type('at', '');
    await type('warn_after', 'soon');
    dispatcher.changes.push(
      Dispatcher.answer(
        {
          error: 'invalid_value',
          message: 'backup.warn_after: is no duration',
        },
        400,
      ),
    );
    await press('Save changes');
    await press('Change', dialog()!);
    expect(text(row('warn_after'))).toContain('backup.warn_after: is no duration');
  });

  it('keeps the change someone else made meanwhile', async () => {
    await render('flows');
    await type('conflict_budget', '2');
    dispatcher.changes.push(
      Dispatcher.answer(
        {
          error: 'changed_since',
          setting: {
            name: 'flow:standard',
            revision: 4,
            value: { budget: 8, repeat_review: 'changes' },
            by: 'carol',
          },
        },
        409,
      ),
    );
    await press('Save changes');
    await press('Change', dialog()!);
    expect(text(dialog()!)).toContain('carol changed this setting meanwhile.');
    await press('Change', dialog()!);
    expect(posts().at(-1)).toEqual({
      name: 'flow:standard',
      revision: 4,
      value: { budget: 8, repeat_review: 'changes', conflict_budget: 2 },
    });
  });

  it('sends nothing when nothing was changed', async () => {
    await render('flows');
    await type('conflict_budget', '2');
    await type('conflict_budget', '');
    await press('Save changes');
    expect(text()).toContain('Nothing is changed.');
    expect(dialog()).toBeNull();
  });

  it('is read-only without the admin role and says why', async () => {
    answer = limits({ may_change: false });
    await render('flows');

    expect(text()).toContain('Read-only: the admin role is missing');
    expect(page().querySelector('input, textarea')).toBeNull();
    expect(text(row('budget'))).toContain('8');
    expect(text(row('budget'))).toContain('Set by bob');
    expect(text(page())).not.toContain('Save changes');
    expect(text(page())).not.toContain('Reset');
  });

  it('says why it shows nothing to a person without a role', async () => {
    answer = { error: 'no_right' };
    await render('tasks');

    expect(text()).toContain('Read-only: only an admin changes these limits');
    expect(page().querySelector('form')).toBeNull();
  });

  it('asks before another policy or page takes what was typed', async () => {
    await render('flows');
    await type('budget', '2');

    await subjectButton('flow:other');
    await press('Keep editing', dialog()!);
    expect(input('budget').value).toBe('2');
    expect(selected()).toBe('standard (flow default)');
    expect(address()).toBe('/settings/flows/standard');

    await open('/settings/labels');
    expect(text(dialog()!)).toContain('What you typed is not saved.');
    await press('Keep editing', dialog()!);
    expect(address()).toBe('/settings/flows/standard');
    expect(input('budget').value).toBe('2');

    // The navigation waits for the answer.
    void TestBed.inject(Router).navigateByUrl('/room');
    await settle(1);
    await press('Keep editing', dialog()!);
    expect(address()).toBe('/settings/flows/standard');

    await open('/settings/labels');
    await press('Discard', dialog()!);
    await settle(1);
    expect(element.querySelector('app-limits-page')).toBeNull();
    expect(TestBed.inject(Router).url).toBe('/settings/labels');
  });
});
