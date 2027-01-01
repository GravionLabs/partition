import { TestBed, type ComponentFixture } from '@angular/core/testing';
import { Router } from '@angular/router';
import { Dispatcher, FakeSession, item, origin, state } from '../../testing/dispatcher';
import { flows } from '../../testing/flows';
import { recorded } from '../../testing/item-events';
import { App } from '../app';
import { appConfig } from '../app.config';
import { BROWSER } from '../auth/browser';
import { Session } from '../auth/session';
import { FETCH } from '../data/api';
import { Follower } from '../data/follower';
import type { ReadEvent } from '../data/read';
import { fitting, PANEL_STORAGE, panelKey, widest } from './panel';
import { roomyFrom } from './wide';

let dispatcher: Dispatcher;
let fixture: ComponentFixture<App>;
let element: HTMLElement;
/** The width of the window in rem, as far as the queries of the page ask. */
let window_: number;
let listeners: (() => void)[];
let observers: { callback: () => void; watched: Set<Element> }[];
let shown: string[];
let kept: Map<string, string>;
let storage: Pick<Storage, 'getItem' | 'setItem'> | undefined;

async function settle(ms = 0): Promise<void> {
  await vi.advanceTimersByTimeAsync(ms);
  TestBed.tick();
  await vi.advanceTimersByTimeAsync(0);
}

async function render(path = '/items/acme/shop/42'): Promise<void> {
  TestBed.configureTestingModule({
    providers: [
      appConfig.providers,
      { provide: Session, useValue: new FakeSession() },
      { provide: FETCH, useValue: dispatcher.fetch },
      { provide: BROWSER, useValue: { href: () => origin + path, assign: () => undefined } },
      { provide: PANEL_STORAGE, useValue: storage },
    ],
  });
  fixture = TestBed.createComponent(App);
  element = fixture.nativeElement as HTMLElement;
  await TestBed.inject(Router).navigateByUrl(path);
  await settle(1);
}

async function reload(): Promise<void> {
  TestBed.inject(Follower).stop();
  fixture.destroy();
  TestBed.resetTestingModule();
  await render();
}

async function resizeWindow(rem: number): Promise<void> {
  window_ = rem;
  listeners.forEach((listener) => listener());
  await settle();
}

const part = (events: ReadEvent[], position: number) =>
  Dispatcher.answer({ version: 1, repo: 'acme/shop', number: 42, events, position, more: false });
const step = (position: number, from: string, to: string): ReadEvent => ({
  ...recorded[1],
  position,
  data: { from, to },
});
const lease = (position: number, job: number, role: string): ReadEvent => ({
  ...recorded[2],
  position,
  data: { job, lease: job, worker: 'mac', role, tier: 'standard' },
});
/** The sessions of the timeline whose details are open. */
const opened = () =>
  [...element.querySelectorAll('app-item details.session[open]')].map((d) =>
    d.closest('[data-entry]')!.getAttribute('data-entry'),
  );
const past = [
  step(1, 'new', 'implement'),
  lease(2, 1, 'implement'),
  step(3, 'implement', 'review'),
  lease(4, 2, 'review'),
];

const tab = (name: string) =>
  [...element.querySelectorAll<HTMLElement>('app-item [role="tab"]')].find(
    (t) => t.textContent!.trim() === name,
  )!;
async function open(name: 'Timeline' | 'Flow'): Promise<void> {
  tab(name).click();
  await settle();
}
const selected = () =>
  element.querySelector('app-item [role="tab"][aria-selected="true"]')!.textContent!.trim();
const button = () =>
  element.querySelector<HTMLButtonElement>('app-item button[aria-label$=" timeline"]') ?? undefined;
const named = () => button()!.getAttribute('aria-label');
/** What holds button and panel: its width is the one the person chooses. */
const side = () => element.querySelector<HTMLElement>('app-item .side')!;
async function press(): Promise<void> {
  button()!.click();
  await settle();
}
const panel = () => element.querySelector<HTMLElement>('app-item section.panel');
const splitter = () => element.querySelector<HTMLElement>('app-item hx-splitter');
const node = (id: string) => element.querySelector<HTMLElement>(`[data-node-id="${id}"]`)!;
const marked = () =>
  [...element.querySelectorAll('[data-entry].target')].map((e) => e.getAttribute('data-entry'));

/** jsdom lays nothing out: the width diagram and panel share is said by hand. */
async function room(width: number): Promise<void> {
  const views = element.querySelector('app-item .views')!;
  Object.defineProperty(views, 'clientWidth', { configurable: true, get: () => width });
  observers
    .filter((o) => o.watched.has(views))
    .forEach((o) => o.callback());
  await settle();
}

describe('the panel of the timeline of an item', () => {
  beforeEach(() => {
    vi.useFakeTimers({ now: Date.parse('2026-12-22T11:00:00Z') });
    window_ = 80;
    listeners = [];
    observers = [];
    shown = [];
    kept = new Map();
    storage = {
      getItem: (key) => kept.get(key) ?? null,
      setItem: (key, value) => void kept.set(key, value),
    };
    vi.stubGlobal(
      'ResizeObserver',
      class {
        private readonly watched = new Set<Element>();
        constructor(callback: () => void) {
          observers.push({ callback, watched: this.watched });
        }
        observe(target: Element): void {
          this.watched.add(target);
        }
        unobserve(target: Element): void {
          this.watched.delete(target);
        }
        disconnect(): void {
          this.watched.clear();
        }
      },
    );
    window.matchMedia = (query: string) => {
      const from = /min-width: (\d+)rem/.exec(query);
      return {
        get matches() {
          return !!from && window_ >= Number(from[1]);
        },
        media: query,
        addEventListener: (_: string, listener: () => void) => {
          if (from) {
            listeners.push(listener);
          }
        },
        removeEventListener: () => undefined,
      } as unknown as MediaQueryList;
    };
    HTMLElement.prototype.scrollIntoView = function () {
      // The browser scrolls to nothing that is hidden.
      expect(this.closest('[hidden]')).toBeNull();
      shown.push(this.getAttribute('data-entry')!);
    };
    dispatcher = new Dispatcher();
    dispatcher.flows = flows;
    dispatcher.snapshot = state(4, { items: [item(42, 'review'), item(41, 'review')] });
    dispatcher.itemParts = { 0: part(past, 4) };
  });

  afterEach(() => {
    TestBed.inject(Follower).stop();
    vi.useRealTimers();
    vi.unstubAllGlobals();
    delete (HTMLElement.prototype as Partial<HTMLElement>).scrollIntoView;
  });

  it('is closed at first, and its button opens and closes it', async () => {
    expect(roomyFrom).toBe('(min-width: 64rem)');
    await render();
    expect(named()).toBe('Show timeline');
    expect(button()!.querySelector('i')!.className).toBe('pi pi-angle-double-left');
    expect(button()!.getAttribute('aria-expanded')).toBe('false');
    expect(button()!.getAttribute('aria-controls')).not.toBeNull();
    expect(element.querySelector(`#${button()!.getAttribute('aria-controls')}`)).not.toBeNull();
    expect(panel()).toBeNull();
    expect(splitter()).toBeNull();

    await press();
    expect(named()).toBe('Hide timeline');
    expect(button()!.querySelector('i')!.className).toBe('pi pi-angle-double-right');
    expect(button()!.getAttribute('aria-expanded')).toBe('true');
    expect(panel()!.contains(button()!)).toBe(false);
    expect(panel()!.hidden).toBe(false);
    expect(panel()!.getAttribute('role')).toBe('region');
    expect(element.querySelector(`#${panel()!.getAttribute('aria-labelledby')}`)!.textContent).toBe(
      'Timeline',
    );
    expect(button()!.getAttribute('aria-controls')).toBe(panel()!.id);
    expect(splitter()!.getAttribute('aria-label')).toBe('Width of the timeline');

    // Each entry once, and the order of the page is that of what is seen.
    for (const name of ['id', 'data-entry', 'data-detail']) {
      const all = [...element.querySelectorAll(`[${name}]`)].map((e) => e.getAttribute(name));
      expect(new Set(all).size).toBe(all.length);
    }
    const following = Node.DOCUMENT_POSITION_FOLLOWING;
    const diagram = element.querySelector('app-item hx-flow')!;
    expect(diagram.compareDocumentPosition(splitter()!) & following).toBeTruthy();
    expect(splitter()!.compareDocumentPosition(panel()!) & following).toBeTruthy();

    const kept = button()!;
    kept.focus();
    await press();
    expect(button()).toBe(kept);
    expect(document.activeElement).toBe(kept);
    expect(named()).toBe('Show timeline');
    expect(button()!.getAttribute('aria-expanded')).toBe('false');
    expect(panel()).toBeNull();
    expect(element.querySelector<HTMLElement>('app-item [data-entry]')!.closest('[hidden]')).not.toBeNull();
  });

  it('names its button in a tooltip', async () => {
    await render();
    button()!.dispatchEvent(new MouseEvent('mouseenter'));
    await settle(1000);
    expect(document.querySelector('[role="tooltip"]')!.textContent!.trim()).toBe('Show timeline');
  });

  it('has no button in the tab Timeline', async () => {
    await render();
    await open('Timeline');
    expect(button()).toBeUndefined();
  });

  it.each([
    ['a click', (n: HTMLElement) => n.click()],
    ['Enter', (n: HTMLElement) => n.dispatchEvent(new KeyboardEvent('keydown', { key: 'Enter', bubbles: true }))],
    ['Space', (n: HTMLElement) => n.dispatchEvent(new KeyboardEvent('keydown', { key: ' ', bubbles: true }))],
  ])('opens for a step chosen by %s, and marks its sessions', async (_, chooseNode) => {
    await render();
    await open('Flow');

    chooseNode(node('merge'));
    await settle();
    expect(element.textContent).toContain('No session ran in the step merge.');
    expect(panel()).toBeNull();

    chooseNode(node('implement'));
    await settle();
    expect(selected()).toBe('Flow');
    expect(panel()).not.toBeNull();
    expect(marked()).toEqual(['job-1']);
    expect(shown).toEqual(['job-1']);
    // The step marks its sessions and leaves them closed.
    expect(element.querySelector('app-item details.session')).not.toBeNull();
    expect(opened()).toEqual([]);
    // The focus is not taken from the diagram.
    expect(panel()!.contains(document.activeElement)).toBe(false);

    [...element.querySelectorAll<HTMLButtonElement>('app-item button')]
      .find((b) => b.textContent!.trim() === 'Clear')!
      .click();
    await settle();
    expect(marked()).toEqual([]);
  });

  it('shows the entry of a link in the open panel, and in the tab while it is closed', async () => {
    await render();
    await open('Flow');
    await press();

    await TestBed.inject(Router).navigateByUrl('/items/acme/shop/42#job-1');
    await settle(1);
    expect(selected()).toBe('Flow');
    expect(marked()).toEqual(['job-1']);
    expect(shown).toContain('job-1');
    expect(opened()).toEqual(['job-1']);

    await press();
    await TestBed.inject(Router).navigateByUrl('/items/acme/shop/42#job-2');
    await settle(1);
    expect(selected()).toBe('Timeline');
    expect(marked()).toEqual(['job-2']);
    expect(opened()).toContain('job-2');
  });

  it('leaves the tab Timeline to an address that names an entry, also with a kept panel', async () => {
    kept.set(panelKey, JSON.stringify({ open: true, width: 500 }));
    await render('/items/acme/shop/42#job-1');
    expect(selected()).toBe('Timeline');
    expect(panel()).toBeNull();
    expect(shown).toEqual(['job-1']);
  });

  it('shows a new entry without a reload, in the same timeline', async () => {
    await render();
    await open('Flow');
    await press();
    const entries = () => element.querySelectorAll('app-item [data-entry]').length;
    const before = entries();
    const timeline = element.querySelector('app-item app-timeline-entries');

    dispatcher.stream.send({
      ...lease(5, 3, 'fix'),
      item: { repo: 'acme/shop', number: 42 },
    });
    await settle();

    expect(entries()).toBe(before + 1);
    expect(element.querySelector('app-item app-timeline-entries')).toBe(timeline);
    expect(panel()!.querySelector('[data-entry="job-3"]')).not.toBeNull();
  });

  it('takes its width from the keyboard, within what the window leaves', async () => {
    await render();
    await open('Flow');
    await press();
    await room(1000);
    const size = () => splitter()!.getAttribute('aria-valuenow');
    const key = async (name: string) => {
      splitter()!.dispatchEvent(new KeyboardEvent('keydown', { key: name, bubbles: true }));
      await settle();
    };
    expect(size()).toBe('400');
    // The panel is right of the edge: to the left it grows.
    await key('ArrowLeft');
    expect(size()).toBe('416');
    expect(side().style.width).toBe('416px');
    await key('End');
    expect(size()).toBe('592');
    await key('Home');
    expect(size()).toBe('320');

    await key('End');
    await room(800);
    expect(side().style.width).toBe('392px');
    // The window is wide again: the width the person chose is there again.
    await room(1000);
    expect(side().style.width).toBe('592px');
    expect(JSON.parse(kept.get(panelKey)!)).toEqual({ open: true, width: 592 });
  });

  it('is as the person left it after a reload and for another item', async () => {
    await render();
    await open('Flow');
    await press();
    splitter()!.dispatchEvent(new KeyboardEvent('keydown', { key: 'ArrowLeft', bubbles: true }));
    await settle();

    await reload();
    await open('Flow');
    expect(side().style.width).toBe('416px');

    await TestBed.inject(Router).navigateByUrl('/items/acme/shop/41');
    await settle(1);
    await open('Flow');
    expect(button()!.getAttribute('aria-expanded')).toBe('true');
    expect(side().style.width).toBe('416px');

    await press();
    await reload();
    await open('Flow');
    expect(panel()).toBeNull();
  });

  it.each([
    ['text that is no JSON', 'open'],
    ['a value of another shape', '{"open":"yes","width":500}'],
    ['a width that is none', '{"open":true,"width":null}'],
    ['null', 'null'],
  ])('is closed and of its first width with %s kept', async (_, value) => {
    kept.set(panelKey, value);
    await render();
    await open('Flow');
    expect(panel()).toBeNull();
    await press();
    expect(side().style.width).toBe('400px');
  });

  const failing = () => {
    throw new Error('blocked');
  };

  it.each([
    ['no storage', undefined],
    ['a blocked storage', { getItem: failing, setItem: failing }],
  ])('works without an error with %s', async (_, without) => {
    storage = without;
    await render();
    await open('Flow');
    expect(panel()).toBeNull();
    await press();
    expect(side().style.width).toBe('400px');
  });

  it('is not there in a window narrower than 1024 px, where a step opens the tab', async () => {
    window_ = 63;
    await render();
    await open('Flow');
    expect(button()).toBeUndefined();
    expect(element.querySelector('app-item .split')).toBeNull();

    node('implement').click();
    await settle();
    expect(selected()).toBe('Timeline');
    expect(marked()).toEqual(['job-1']);
    expect(kept.size).toBe(0);
  });

  it('leaves the tab Flow open when a window with an open panel gets narrower', async () => {
    await render();
    await open('Flow');
    await press();

    await resizeWindow(63);
    expect(selected()).toBe('Flow');
    expect(button()).toBeUndefined();
    expect(panel()).toBeNull();
    expect(splitter()).toBeNull();
    expect(element.querySelector<HTMLElement>('app-item [data-entry]')!.closest('[hidden]')).not.toBeNull();

    await resizeWindow(80);
    expect(panel()).not.toBeNull();
  });
});

describe('the widths of the panel', () => {
  it('is at least 320 px and leaves the diagram 400 px and the edge', () => {
    expect(widest(1000)).toBe(592);
    expect(widest(700)).toBe(320);
    expect(fitting(100, 1000)).toBe(320);
    expect(fitting(900, 1000)).toBe(592);
    // Not measured yet.
    expect(fitting(900, 0)).toBe(900);
  });
});
