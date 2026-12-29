import { Location } from '@angular/common';
import { TestBed } from '@angular/core/testing';
import { Router } from '@angular/router';
import { EditorView } from '@codemirror/view';
import { Dispatcher, FakeSession, origin, state } from '../../testing/dispatcher';
import { App } from '../app';
import { appConfig } from '../app.config';
import { BROWSER } from '../auth/browser';
import { Session } from '../auth/session';
import { FETCH } from '../data/api';
import { Follower } from '../data/follower';
import type { ReadPrompt } from '../data/read-prompts';
import { narrowBelow } from './settings-page';

let dispatcher: Dispatcher;
let element: HTMLElement;
let narrow = false;

// The page loads its code when it is opened, which no fake time waits for.
beforeAll(async () => {
  await Promise.all([import('./prompts'), import('./settings-page'), import('../room/board')]);
});

async function settle(): Promise<void> {
  for (let i = 0; i < 3; i++) {
    await vi.advanceTimersByTimeAsync(20);
    TestBed.tick();
  }
}

async function go(path: string): Promise<void> {
  void TestBed.inject(Router).navigateByUrl(path);
  await settle();
}

const text = (e: Element | null | undefined) => (e?.textContent ?? '').replace(/\s+/g, ' ').trim();
const page = () => element.querySelector<HTMLElement>('app-prompts')!;
const address = () => TestBed.inject(Location).path();
const button = (label: string, of: ParentNode = page()) =>
  [...of.querySelectorAll<HTMLElement>('button, a')].find((b) => text(b) === label);
const press = async (label: string, of?: ParentNode) => {
  button(label, of)!.click();
  await settle();
};
const row = (role: string) => page().querySelector<HTMLElement>(`[data-prompt="${role}"]`);
const pick = async (role: string) => {
  row(role)!.click();
  await settle();
};
const tab = async (label: string) => {
  [...page().querySelectorAll<HTMLElement>('[role="tab"]')].find((t) => text(t) === label)!.click();
  await settle();
};
const dialog = () => [...document.querySelectorAll<HTMLElement>('[role="dialog"]')].at(-1) ?? null;
const heading = () => text(page().querySelector('.prompt > h3'));
/** The editors of the shown texts; the first is the one that is changed. */
const editors = () => [...page().querySelectorAll<HTMLElement>('app-prompt-text .cm-editor')];
const editor = () => EditorView.findFromDOM(editors()[0])!;
const written = () => editor().state.doc.toString();
const type = async (value: string) => {
  editor().dispatch({ changes: { from: 0, to: editor().state.doc.length, insert: value } });
  await settle();
};
/** The two texts of a difference: in one column the former is shown within the later. */
const difference = (of: ParentNode) => ({
  removed: [...of.querySelectorAll('.cm-deletedLine, .cm-deletedChunk')].map(text).join(' '),
  now: text(of.querySelector('app-prompt-diff .cm-content')),
});
const posts = () =>
  dispatcher.requests
    .filter((r) => r.init.method === 'POST')
    .map((r) => JSON.parse(String(r.init.body)));

const stored = 'Stored {item}\nsecond';
const implement = (): ReadPrompt => ({
  role: 'implement',
  placeholders: ['{item}'],
  source: 'stored',
  texts: [{ source: 'stored', text: stored }],
  otherwise: [{ source: 'default', text: 'Default {item}' }],
  default: 'Built in {item}\nsecond',
  default_changed: true,
  revision: 7,
  by: 'bob',
  at: '2026-12-22T09:00:00Z',
  versions: [
    { version: 7, text: stored, by: 'bob', at: '2026-12-22T09:00:00Z' },
    { version: 3, text: 'Former {item}', by: 'alice', at: '2026-12-21T09:00:00Z' },
  ],
});
const review = (): ReadPrompt => ({
  role: 'review',
  placeholders: [],
  source: 'default',
  texts: [{ source: 'default', text: 'Review it' }],
  revision: 0,
  versions: [],
});
const evidence = (): ReadPrompt => ({
  ...review(),
  role: 'evidence',
  part: { roles: ['review'], when: 'every session' },
  fields: ['evidence', 'met'],
});
const conflict = (): ReadPrompt => ({
  ...review(),
  role: 'conflict',
  part: { roles: ['fix'], when: 'only a conflict', replaces: 'fix', yields: true },
});

async function render(path = '/settings/prompts', mayChange = true): Promise<void> {
  dispatcher.prompts = { ...dispatcher.prompts, may_change: mayChange };
  TestBed.configureTestingModule({
    providers: [
      appConfig.providers,
      { provide: Session, useValue: new FakeSession() },
      { provide: FETCH, useValue: dispatcher.fetch },
      { provide: BROWSER, useValue: { href: () => origin + '/settings', assign: () => undefined } },
    ],
  });
  element = TestBed.createComponent(App).nativeElement as HTMLElement;
  document.body.append(element);
  // For the back button.
  TestBed.inject(Router).setUpLocationChangeListener();
  await go(path);
}

beforeEach(() => {
  vi.useFakeTimers({ now: Date.parse('2026-12-22T10:00:00Z') });
  narrow = false;
  window.matchMedia = (query: string) =>
    ({
      matches: narrow && query === narrowBelow,
      media: query,
      addEventListener: () => undefined,
      removeEventListener: () => undefined,
    }) as unknown as MediaQueryList;
  dispatcher = new Dispatcher();
  dispatcher.me = { user: 'alice', roles: ['admin'] };
  dispatcher.snapshot = state(10);
  dispatcher.settings = [];
  dispatcher.prompts = {
    ...dispatcher.prompts,
    prompts: [implement(), review(), evidence(), conflict()],
  };
});

afterEach(() => {
  TestBed.inject(Follower).stop();
  element.remove();
  document.querySelectorAll('.cdk-overlay-container').forEach((e) => e.remove());
  vi.useRealTimers();
});

describe('the list of the prompts', () => {
  it('has the roles and the added texts, with who gets them and what is not the default', async () => {
    await render();

    const lists = [...page().querySelectorAll('hx-list')];
    expect(lists.map((l) => l.getAttribute('aria-label'))).toEqual(['Roles', 'Texts the flow adds']);
    expect([...lists[0].querySelectorAll('a')].map(text)).toEqual([
      'implement Stored text the built-in text changed since',
      'review',
    ]);
    expect([...lists[1].querySelectorAll('a')].map(text)).toEqual([
      'evidence review: every session',
      'conflict fix: only a conflict In force: the text of fix',
    ]);
  });

  it('is filtered by name', async () => {
    await render();
    const filter = page().querySelector<HTMLInputElement>('input[name="prompt-filter"]')!;
    const names = async (value: string) => {
      filter.value = value;
      filter.dispatchEvent(new Event('input', { bubbles: true }));
      await settle();
      return [...page().querySelectorAll<HTMLElement>('[data-prompt]')].map((e) => e.dataset['prompt']);
    };

    expect(await names(' VID')).toEqual(['evidence']);
    expect(await names('nothing')).toEqual([]);
    expect(text(page())).toContain('No prompt has such a name.');
  });
});

describe('the picked prompt', () => {
  it('is the first one, and the address names it', async () => {
    await render();
    expect(heading()).toBe('implement');
    expect(address()).toBe('/settings/prompts/implement');

    await pick('evidence');
    expect(heading()).toBe('evidence');
    expect(address()).toBe('/settings/prompts/evidence');
    expect(row('evidence')!.getAttribute('aria-current')).toBe('page');
    expect(text(page())).toContain('Added to the prompt of review: every session.');

    TestBed.inject(Location).back();
    await settle();
    expect(heading()).toBe('implement');
    expect(written()).toBe(stored);
  });

  it('is the one of the address, which may name none there is', async () => {
    await render('/settings/prompts/conflict');
    expect(heading()).toBe('conflict');
    expect(text(page())).toContain('Used in place of the prompt of fix: only a conflict.');
    expect(text(page())).toContain('Not used now: fix has a text of its own');

    await go('/settings/prompts/gone');
    expect(text(page())).toContain('There is no prompt gone.');
    expect(row('review')).not.toBeNull();
  });

  it('takes the place of the list in a narrow window, with a way back', async () => {
    narrow = true;
    await render();
    expect(row('review')).not.toBeNull();
    expect(page().querySelector('.prompt')).toBeNull();
    expect(address()).toBe('/settings/prompts');

    await pick('review');
    expect(heading()).toBe('review');
    expect(row('review')).toBeNull();
    expect(document.activeElement).toBe(page().querySelector('.prompt > h3'));

    await press('All prompts');
    expect(page().querySelector('.prompt')).toBeNull();
    expect(document.activeElement).toBe(row('review'));
  });

  it('links a role to the texts its sessions get with it', async () => {
    await render('/settings/prompts/review');
    const texts = page().querySelector('ul[aria-label="Texts the flow adds to this role"]')!;
    expect(text(texts)).not.toContain('conflict');
    await press('evidence', texts);
    expect(address()).toBe('/settings/prompts/evidence');
  });
});

describe('the text of a prompt', () => {
  it('is read-only without the role of its own, which is named', async () => {
    await render('/settings/prompts', false);

    expect(text(page())).toContain('lacks the role partition-prompt-editor');
    expect(written()).toBe(stored);
    expect(editor().state.readOnly).toBe(true);
    expect(button('Save prompt')).toBeUndefined();
    expect(button('Remove stored prompt')).toBeUndefined();
    await tab('Versions');
    expect(text(page())).toContain('Version 7 by bob');
    expect(button('Bring back version 3')).toBeUndefined();
  });

  it('has its placeholders marked, and no other name in braces', async () => {
    await render();
    await type('{item} of {other}\n`{item}`');
    expect([...editors()[0].querySelectorAll('.prompt-placeholder')].map(text)).toEqual([
      '{item}',
      '{item}',
    ]);
  });

  it('shows each text the configuration has in force, with where it holds', async () => {
    dispatcher.prompts.prompts = [
      {
        ...review(),
        source: 'file',
        texts: [
          { source: 'file', where: ['prompts.review', 'policies.fast'], text: 'Of a file' },
          { source: 'default', text: 'Review it' },
        ],
      },
    ];
    await render();

    expect(editors().map((e) => EditorView.findFromDOM(e)!.state.doc.toString())).toEqual([
      'Of a file',
      'Review it',
    ]);
    expect(editors().map((e) => EditorView.findFromDOM(e)!.state.readOnly)).toEqual([false, true]);
    expect([...page().querySelectorAll('app-prompt-text h4')].map(text)).toEqual([
      'File of the configuration: prompts.review, policies.fast',
      'Default',
    ]);
  });

  it('names what it lacks while typing, and is refused by the dispatcher alone', async () => {
    await render('/settings/prompts/evidence');
    await type('Give "met".');
    expect(text(page())).toContain('The text does not name the fields evidence.');

    await pick('implement');
    await press('Discard', dialog()!);
    await type('nothing');
    expect(text(page())).toContain('The text lacks {item}.');

    const message = 'the prompt of implement lacks {item}';
    dispatcher.promptChanges.push(Dispatcher.answer({ error: 'invalid_value', message }, 400));
    await press('Save prompt');
    await press('Change', dialog()!);
    expect(posts()).toEqual([{ role: 'implement', revision: 7, text: 'nothing' }]);
    expect(text(page().querySelector('[role="alert"]'))).toBe(message);
    expect(written()).toBe('nothing');
  });

  it('is saved after the person saw what changes', async () => {
    await render();
    await type('New {item}');
    await press('Save prompt');

    expect(posts()).toEqual([]);
    expect(difference(dialog()!).now).toContain('New {item}');
    expect(difference(dialog()!).removed).toContain('second');
    await press('Change', dialog()!);
    expect(posts()).toEqual([{ role: 'implement', revision: 7, text: 'New {item}' }]);
    expect(text(page())).toContain('Saved.');
  });

  it('keeps what was typed when somebody else changed the prompt, and saves over that', async () => {
    await render();
    await type('Mine {item}');
    const theirs = { ...implement(), revision: 8, by: 'carol', texts: [{ source: 'stored' as const, text: 'Theirs {item}' }] };
    dispatcher.prompts.prompts = [theirs];
    dispatcher.promptChanges.push(Dispatcher.answer({ error: 'changed_since', prompt: theirs }, 409));
    await press('Save prompt');
    await press('Change', dialog()!);
    expect(text(page())).toContain('carol changed this prompt meanwhile');
    expect(written()).toBe('Mine {item}');

    await press('Save prompt');
    await press('Change', dialog()!);
    expect(posts().at(-1)).toEqual({ role: 'implement', revision: 8, text: 'Mine {item}' });
  });

  it('stays when a former version is brought back beside it', async () => {
    await render();
    await type('Typed {item}');
    await tab('Versions');
    await press('Bring back version 3');
    await press('Change', dialog()!);
    expect(posts()).toEqual([{ role: 'implement', revision: 7, text: 'Former {item}' }]);
    expect(written()).toBe('Typed {item}');
  });
});

describe('typed text', () => {
  it('is asked about before another prompt is picked', async () => {
    await render();
    await type('Typed');
    await pick('review');
    expect(text(dialog())).toContain('What you typed is not saved.');
    expect(heading()).toBe('implement');

    await press('Keep editing', dialog()!);
    expect(address()).toBe('/settings/prompts/implement');
    expect(written()).toBe('Typed');

    await pick('review');
    await press('Discard', dialog()!);
    expect(heading()).toBe('review');
    expect(address()).toBe('/settings/prompts/review');
    await pick('implement');
    expect(written()).toBe(stored);
  });

  it.each(['/settings/labels', '/board'])('is asked about before leaving for %s', async (path) => {
    await render();
    await type('Typed');
    await go(path);
    expect(written()).toBe('Typed');
    await press('Discard', dialog()!);
    expect(address()).toBe(path);
    expect(element.querySelector('app-prompts')).toBeNull();
  });

  it('is asked about before a new version drops it', async () => {
    dispatcher.snapshot = { ...dispatcher.snapshot, dispatcher_version: '1.0.0' };
    await render();
    const assign = vi.spyOn(TestBed.inject(BROWSER), 'assign');
    const version = async (dispatcher_version: string) => {
      dispatcher.snapshot = { ...dispatcher.snapshot, dispatcher_version };
      await TestBed.inject(Follower).reread();
      await settle();
    };
    await type('New {item}');
    await version('1.1.0');
    expect(assign).not.toHaveBeenCalled();
    expect(text(element.querySelector('app-new-version'))).toContain('version 1.1.0 now');
    expect(written()).toBe('New {item}');

    await press('Save prompt');
    await press('Change', dialog()!);
    await version('1.2.0');
    expect(assign).toHaveBeenCalledTimes(1);
  });

  it('that is the text in force again is nothing to ask about', async () => {
    await render();
    await type('Typed');
    await type(stored);
    await pick('review');
    expect(heading()).toBe('review');
    expect(dialog()).toBeNull();
  });
});

describe('the versions of a prompt', () => {
  it('show what each changed once it is opened', async () => {
    await render();
    await tab('Versions');
    const versions = page().querySelector('app-prompt-versions ol')!;
    expect(versions.querySelector('app-prompt-diff')).toBeNull();

    const details = versions.querySelector('details')!;
    details.open = true;
    details.dispatchEvent(new Event('toggle'));
    await settle();
    expect(difference(versions).now).toContain('Stored {item}');
    expect(difference(versions).removed).toContain('Former');
  });

  it('fold what did not change until the whole text is asked for', async () => {
    const lines = Array.from({ length: 20 }, (_, i) => `line ${i}`).join('\n');
    dispatcher.prompts.prompts = [
      { ...implement(), texts: [{ source: 'stored', text: lines }], default: `${lines}\nmore` },
    ];
    await render();
    await tab('Versions');
    const compared = page().querySelector('app-prompt-built-in')!;
    expect(difference(compared).now).not.toContain('line 5');
    await press('Show the whole text', compared);
    expect(difference(compared).now).toContain('line 5');
  });

  it('are removed and brought back after a question', async () => {
    await render();
    await press('Remove stored prompt');
    expect(difference(dialog()!).now).toContain('Default {item}');
    await press('Remove stored prompt', dialog()!);
    await tab('Versions');
    expect(button('Bring back version 7')).toBeUndefined();
    await press('Bring back version 3');
    await press('Change', dialog()!);

    expect(posts()).toEqual([
      { role: 'implement', revision: 7, text: null },
      { role: 'implement', revision: 7, text: 'Former {item}' },
    ]);
  });

  it('come with the stored text against the built-in one and whether that changed since', async () => {
    const show = async (more: Partial<ReadPrompt>) => {
      dispatcher.prompts.prompts = [{ ...implement(), ...more }, review()];
      await pick('review');
      await pick('implement');
      await tab('Versions');
      return page().querySelector('app-prompt-built-in')!;
    };
    await render();

    const changed = await show({});
    expect(text(changed)).toContain('The built-in text changed after this text was stored');
    expect(difference(changed).removed).toContain('Built in {item}');
    expect(text(await show({ default_changed: false }))).not.toContain('text changed after');
    expect(text(await show({ default_changed: undefined }))).toContain('not known whether that changed');
    expect(text(await show({ default: stored }))).toContain('The stored text is the built-in one.');
    expect(text(await show({ source: 'default' }))).toBe('');
  });
});
