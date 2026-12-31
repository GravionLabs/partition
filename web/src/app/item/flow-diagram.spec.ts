import { TestBed, type ComponentFixture } from '@angular/core/testing';
import { By } from '@angular/platform-browser';
import { Router } from '@angular/router';
import { FCanvasComponent } from '@foblex/flow';
import { HxFlow } from '@gravionlabs/helix-flow';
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
import { flowsEvery } from '../data/flows';
import { roomyFrom } from './wide';

let dispatcher: Dispatcher;
let fixture: ComponentFixture<App>;
let element: HTMLElement;
let wide: boolean;
let resized: () => void;
/** Whether the window has room for the panel of the timeline too. */
let roomy: boolean;
/** What watches a size: jsdom lays nothing out, so a change is reported by hand. */
let observers: { callback: () => void; watched: Set<Element> }[];

function resize(target: Element): void {
  for (const { callback, watched } of observers) {
    if (watched.has(target)) {
      callback();
    }
  }
}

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
    ],
  });
  fixture = TestBed.createComponent(App);
  element = fixture.nativeElement as HTMLElement;
  await TestBed.inject(Router).navigateByUrl(path);
  await settle(1);
}

const part = (events: ReadEvent[], position: number) =>
  Dispatcher.answer({ version: 1, repo: 'acme/shop', number: 42, events, position, more: false });

const tabs = () => [...element.querySelectorAll<HTMLElement>('app-item [role="tab"]')];
const selected = () =>
  tabs()
    .filter((t) => t.getAttribute('aria-selected') === 'true')
    .map((t) => t.textContent!.trim());
const timelinePanel = () =>
  element.querySelector<HTMLElement>('app-item [data-entry]')!.closest('section')!;

async function open(name: 'Timeline' | 'Flow'): Promise<void> {
  tabs()
    .find((t) => t.textContent!.trim() === name)!
    .click();
  await settle();
}

const diagramElement = () => element.querySelector('app-item hx-flow');
const bar = () => element.querySelector('app-item .steps');
const node = (id: string) => element.querySelector<HTMLElement>(`[data-node-id="${id}"]`);
const marked = () =>
  [...element.querySelectorAll('[data-entry].target')].map((e) => e.getAttribute('data-entry'));

const step = (position: number, from: string, to: string): ReadEvent => ({
  ...recorded[1],
  position,
  data: { from, to },
});
const lease = (position: number, job: number, role: string): ReadEvent => ({
  ...recorded[2],
  position,
  data: { job, lease: job, worker: 'mac', role },
});

const past = [
  step(1, 'new', 'implement'),
  lease(2, 1, 'implement'),
  step(3, 'implement', 'review'),
  lease(4, 2, 'review'),
];

/** A wide window, the observers of sizes and a dispatcher that knows the flows. */
function stubBrowser(): void {
  wide = true;
  roomy = false;
  const listeners: (() => void)[] = [];
  resized = () => listeners.forEach((listener) => listener());
  // jsdom has none, and the graph library watches the size of its nodes.
  observers = [];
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
  window.matchMedia = (query: string) =>
    ({
      get matches() {
        return query === roomyFrom ? wide && roomy : query.startsWith('(min-width') && wide;
      },
      media: query,
      addEventListener: (_: string, listener: () => void) => {
        if (query.startsWith('(min-width')) {
          listeners.push(listener);
        }
      },
      removeEventListener: () => undefined,
    }) as unknown as MediaQueryList;
  dispatcher = new Dispatcher();
  dispatcher.flows = flows;
}

describe('the diagram of an item', () => {
  beforeEach(() => {
    vi.useFakeTimers({ now: Date.parse('2026-12-22T11:00:00Z') });
    stubBrowser();
    dispatcher.snapshot = state(4, { items: [item(42, 'review')] });
    dispatcher.itemParts = { 0: part(past, 4) };
  });

  afterEach(() => {
    TestBed.inject(Follower).stop();
    vi.useRealTimers();
    vi.unstubAllGlobals();
  });

  it('has a tab of its own beside the timeline, which is the first and shown first', async () => {
    await render();
    expect(tabs().map((t) => t.textContent!.trim())).toEqual(['Flow', 'Timeline']);
    expect(selected()).toEqual(['Flow']);
    expect(diagramElement()).not.toBeNull();
    expect(timelinePanel().hidden).toBe(true);
    for (const tab of tabs()) {
      expect(element.querySelector(`#${tab.getAttribute('aria-controls')}`)).not.toBeNull();
    }

    await open('Timeline');
    expect(diagramElement()).toBeNull();
    expect(timelinePanel().hidden).toBe(false);

    await open('Flow');
    expect(diagramElement()).not.toBeNull();
  });

  it('takes the height of the page only while the diagram is shown', async () => {
    await render();
    const page = element.querySelector('app-item')!;
    expect(page.classList.contains('fills')).toBe(true);

    await open('Timeline');
    expect(page.classList.contains('fills')).toBe(false);

    await open('Flow');
    wide = false;
    resized();
    await settle();
    expect(page.classList.contains('fills')).toBe(false);
  });

  it('starts with the flow again for another item', async () => {
    await render();
    await open('Timeline');

    await TestBed.inject(Router).navigateByUrl('/items/acme/shop/41');
    await settle(1);
    await TestBed.inject(Router).navigateByUrl('/items/acme/shop/42');
    await settle(1);

    expect(selected()).toEqual(['Flow']);
  });

  it.each(['job-1', 'last-session'])(
    'opens with the timeline at an address that names %s',
    async (fragment) => {
      HTMLElement.prototype.scrollIntoView = () => undefined;
      try {
        await render(`/items/acme/shop/42#${fragment}`);
        expect(selected()).toEqual(['Timeline']);
        expect(marked()).toHaveLength(1);
      } finally {
        delete (HTMLElement.prototype as Partial<HTMLElement>).scrollIntoView;
      }
    },
  );

  it.each([
    ['the history', () => (dispatcher.itemParts = { 0: new TypeError('offline') })],
    ['the flows', () => {
      const never = new Promise<Response>(() => undefined);
      dispatcher.flowReads.push(never, never, never);
    }],
  ])('shows no timeline and no bar while %s is being read', async (_, hold) => {
    hold();
    await render();

    expect(element.querySelector('app-item [role="status"] hx-skeleton')).not.toBeNull();
    expect(element.querySelector<HTMLElement>('app-item h2#timeline')!.closest('[hidden]')).not.toBeNull();
    expect(bar()).toBeNull();
    expect(tabs()).toEqual([]);
  });

  it('keeps the tab a person chose while live events arrive', async () => {
    await render();
    await open('Timeline');

    dispatcher.stream.send({ ...lease(5, 3, 'fix'), item: { repo: 'acme/shop', number: 42 } });
    await settle();

    expect(element.querySelector('app-item [data-entry="job-3"]')).not.toBeNull();
    expect(selected()).toEqual(['Timeline']);
  });

  it('keeps the timeline of a link chosen in a narrow window when it gets wider', async () => {
    HTMLElement.prototype.scrollIntoView = () => undefined;
    try {
      wide = false;
      await render();
      await TestBed.inject(Router).navigateByUrl('/items/acme/shop/42#job-1');
      await settle(1);
      wide = true;
      resized();
      await settle();
      expect(selected()).toEqual(['Timeline']);
    } finally {
      delete (HTMLElement.prototype as Partial<HTMLElement>).scrollIntoView;
    }
  });

  it('shows the timeline when a link to an entry is followed', async () => {
    await render();

    await TestBed.inject(Router).navigateByUrl('/items/acme/shop/42#job-1');
    await settle(1);

    expect(selected()).toEqual(['Timeline']);
    expect(marked()).toEqual(['job-1']);
  });

  it('takes the place of the bar on a wide page', async () => {
    await render();
    expect(bar()).toBeNull();

    await open('Flow');
    expect(diagramElement()).not.toBeNull();
    expect(bar()).toBeNull();
    expect(node('review')!.getAttribute('data-state')).toBe('current');
    expect(node('implement')!.getAttribute('data-state')).toBe('done');
    expect(node('repair')).toBeNull();
  });

  it('leaves the bar on a narrow page, also one that was wide', async () => {
    wide = false;
    await render();
    expect(tabs()).toEqual([]);
    expect(bar()).not.toBeNull();

    wide = true;
    resized();
    await settle();
    await open('Flow');
    expect(diagramElement()).not.toBeNull();
    expect(bar()).toBeNull();

    wide = false;
    resized();
    await settle();
    expect(tabs()).toEqual([]);
    expect(bar()).not.toBeNull();
    expect(timelinePanel().hidden).toBe(false);
  });

  it('leaves the bar for a flow the dispatcher does not describe', async () => {
    dispatcher.flows = { version: 1, flows: [], routes: [] };
    await render();

    expect(tabs()).toEqual([]);
    expect(bar()).not.toBeNull();
  });

  it('draws an item on a version that is gone with the latest one and names its own', async () => {
    const versions = [{ ...flows.flows[0].versions[0], version: 18 }];
    dispatcher.flows = { version: 1, flows: [{ name: 'default', latest: 18, versions }], routes: [] };
    await render();
    expect(element.textContent).toContain('flow default v1');
    await open('Flow');
    expect(diagramElement()).not.toBeNull();
  });

  it('leaves the bar while the flows cannot be read, and asks again', async () => {
    dispatcher.flowReads.push(new TypeError('offline'));
    await render();
    expect(tabs()).toEqual([]);
    expect(bar()).not.toBeNull();

    await settle(flowsEvery);
    await open('Flow');
    expect(diagramElement()).not.toBeNull();
  });

  it('claims nothing while the history is being read', async () => {
    dispatcher.itemParts = { 0: new TypeError('offline') };
    await render();

    expect(tabs()).toEqual([]);
    expect(bar()).toBeNull();
  });

  it('is there for a handed over item, under its reason', async () => {
    dispatcher.snapshot = state(5, { items: [item(42, 'handover')] });
    dispatcher.itemParts = { 0: part([...past, step(5, 'review', 'handover')], 5) };
    await render();
    await open('Flow');

    expect(element.querySelector('app-item .needs')).not.toBeNull();
    expect(node('handover')!.getAttribute('data-state')).toBe('current');
  });

  it('shows all disturbances with the switch, also after a look at the timeline', async () => {
    await render();
    await open('Flow');
    const toggle = () =>
      element.querySelector<HTMLInputElement>('app-flow-diagram [role="switch"]')!;

    toggle().click();
    await settle();
    expect(node('repair')).not.toBeNull();
    expect(node('closed')).not.toBeNull();

    await open('Timeline');
    await open('Flow');
    expect(toggle().checked).toBe(true);
    expect(node('repair')).not.toBeNull();

    toggle().click();
    await settle();
    expect(node('repair')).toBeNull();
  });

  it('marks the sessions of the step that is chosen in the timeline, and brings the newest into view', async () => {
    const shown: string[] = [];
    HTMLElement.prototype.scrollIntoView = function () {
      // The browser scrolls to nothing that is hidden.
      expect(this.closest('[hidden]')).toBeNull();
      shown.push(this.getAttribute('data-entry')!);
    };
    try {
      await render();
      await open('Flow');

      node('implement')!.click();
      await settle();
      expect(selected()).toEqual(['Timeline']);
      expect(marked()).toEqual(['job-1']);
      expect(shown).toEqual(['job-1']);
      expect(element.textContent).toContain('1 session of the step implement marked');

      await open('Flow');
      node('merge')!.click();
      await settle();
      expect(selected()).toEqual(['Flow']);
      expect(marked()).toEqual([]);
      expect(element.textContent).toContain('No session ran in the step merge.');

      node('review')!.click();
      await settle();
      const clear = [...element.querySelectorAll('app-item button')].find(
        (b) => b.textContent!.trim() === 'Clear',
      ) as HTMLButtonElement;
      expect(marked()).toEqual(['job-2']);
      clear.click();
      await settle();
      expect(marked()).toEqual([]);
    } finally {
      delete (HTMLElement.prototype as Partial<HTMLElement>).scrollIntoView;
    }
  });

  describe('its view', () => {
    const canvas = () =>
      fixture.debugElement.query(By.directive(FCanvasComponent)).componentInstance as FCanvasComponent;
    const view = () => {
      const { position, scale } = canvas().transform;
      return { ...position, scale };
    };

    let size: { width: number; height: number };

    /** jsdom lays nothing out: the size of the viewport is given by hand. */
    async function laidOut(): Promise<HxFlow> {
      size = { width: 600, height: 300 };
      await render();
      await open('Flow');
      const viewport = element.querySelector<HTMLElement>('.hx-flow-viewport')!;
      Object.defineProperty(viewport, 'clientWidth', { get: () => size.width });
      Object.defineProperty(viewport, 'clientHeight', { get: () => size.height });
      viewport.style.position = 'absolute';
      const flow = fixture.debugElement.query(By.directive(HxFlow)).componentInstance as HxFlow;
      flow.fit();
      return flow;
    }

    const repair = () => dispatcher.stream.send({ ...step(5, 'review', 'repair') });
    const zoom = () => {
      canvas().transform.scale = 1.5;
      canvas().transform.position = { x: -20, y: 7 };
      element
        .querySelector('app-flow-diagram hx-flow')!
        .dispatchEvent(new WheelEvent('wheel', { bubbles: true }));
    };

    const frame = () => element.querySelector('app-flow-diagram hx-flow')!;

    it.each([
      ['height', { width: 600, height: 900 }],
      ['width', { width: 300, height: 300 }],
    ])('fits anew when its %s changes', async (_, changed) => {
      await laidOut();
      const before = view();

      size = changed;
      resize(frame());

      expect(view()).not.toEqual(before);
    });

    it('keeps zoom and position when its size changes, once the person zoomed or moved', async () => {
      await laidOut();
      const first = view();
      size = { width: 900, height: 900 };
      resize(frame());
      expect(view()).not.toEqual(first);
      zoom();

      size = { width: 300, height: 600 };
      resize(frame());

      expect(view()).toEqual({ x: -20, y: 7, scale: 1.5 });
    });

    it('keeps zoom and position through a live event, also one that adds a step', async () => {
      await laidOut();
      zoom();

      repair();
      await settle(10);

      expect(node('repair')).not.toBeNull();
      expect(view()).toEqual({ x: -20, y: 7, scale: 1.5 });
    });

    it('fits a step that is added while the person has not touched the view', async () => {
      await laidOut();
      canvas().transform.scale = 1.5;

      repair();
      await settle(10);

      expect(view().scale).not.toBe(1.5);
    });

    const moved = (buttons: number) =>
      element
        .querySelector('app-flow-diagram hx-flow')!
        .dispatchEvent(Object.assign(new Event('pointermove', { bubbles: true }), { buttons }));

    it.each([
      ['a drag', () => moved(1)],
      [
        'a zoom button',
        () => element.querySelector<HTMLButtonElement>('button[aria-label="Zoom in"]')!.click(),
      ],
    ])('keeps the view after %s', async (_, touch) => {
      await laidOut();
      touch();
      canvas().transform.scale = 1.5;
      canvas().transform.position = { x: -20, y: 7 };

      repair();
      await settle(10);

      expect(view()).toEqual({ x: -20, y: 7, scale: 1.5 });
    });

    const doubleClick = (target: Element) =>
      target.dispatchEvent(new MouseEvent('dblclick', { bubbles: true }));

    it('keeps the view after a double click that zooms', async () => {
      await laidOut();
      const before = view().scale;
      doubleClick(element.querySelector('app-flow-diagram f-flow')!);
      const zoomed = view();
      expect(zoomed.scale).toBeGreaterThan(before);

      repair();
      await settle(10);

      expect(node('repair')).not.toBeNull();
      expect(view()).toEqual(zoomed);
    });

    it('does not take a double click on a step as one that moved the view', async () => {
      await laidOut();
      doubleClick(node('implement')!.querySelector('.hx-flow-label')!);
      canvas().transform.scale = 1.5;

      repair();
      await settle(10);

      expect(view().scale).not.toBe(1.5);
    });

    it('does not take a press that only chooses a step as one that moved the view', async () => {
      await laidOut();
      moved(0);
      // No session ran in this step, so its choice does not lead to the timeline.
      node('merge')!.click();
      canvas().transform.scale = 1.5;

      repair();
      await settle(10);

      expect(view().scale).not.toBe(1.5);
    });

    it('fits again when the person asks for it, and follows from then on', async () => {
      await laidOut();
      zoom();

      element.querySelector<HTMLButtonElement>('button[aria-label="Fit"]')!.click();
      expect(view().scale).not.toBe(1.5);

      canvas().transform.scale = 1.5;
      repair();
      await settle(10);
      expect(view().scale).not.toBe(1.5);
    });
  });
});

describe('the counts of the diagram of an item', () => {
  beforeEach(() => vi.useFakeTimers({ now: Date.parse('2026-12-22T11:00:00Z') }));

  afterEach(() => {
    TestBed.inject(Follower).stop();
    vi.useRealTimers();
    vi.unstubAllGlobals();
  });

  const events = [
    ...past,
    step(5, 'review', 'fix'),
    step(6, 'fix', 'review'),
    lease(7, 3, 'review'),
  ];

  async function counts(): Promise<void> {
    stubBrowser();
    dispatcher.snapshot = state(7, { items: [item(42, 'review')] });
    dispatcher.itemParts = { 0: part(events, 7) };
    await render();
    await open('Flow');
  }

  const badge = (id: string) => node(id)!.querySelector('hx-badge')?.textContent!.trim();
  const tooltip = () => document.querySelector('[role="tooltip"]')?.textContent!.trim();
  const content = (id: string) => node(id)!.querySelector<HTMLElement>('.step')!;

  it('has a badge with the passes on each step the item was in, beside name and state', async () => {
    await counts();

    expect(badge('new')).toBe('1×');
    expect(badge('implement')).toBe('1×');
    expect(badge('review')).toBe('2×');
    expect(badge('fix')).toBe('1×');
    expect(badge('merge')).toBeUndefined();
    expect(content('review').querySelector('.hx-flow-label')!.textContent!.trim()).toBe('review');
    expect(content('review').querySelector('.hx-flow-state')!.textContent!.trim()).toBe(
      'running · 0 s',
    );
  });

  it('tells the kind of each step by color, icon and word, beside its state', async () => {
    await counts();

    expect(node('review')!.getAttribute('data-tone')).toBe('blue');
    expect(node('review')!.getAttribute('data-state')).toBe('current');
    expect(content('review').querySelector('.hx-flow-icon .pi-eye')).not.toBeNull();
    expect(content('review').querySelector('.hx-flow-kind')!.textContent!.trim()).toBe('session');
    expect(node('merge')!.getAttribute('data-tone')).toBe('violet');
    expect(node('new')!.getAttribute('data-shape')).toBe('start');
  });

  it.each([
    ['hover', 'mouseenter', 'mouseleave'],
    ['keyboard focus', 'focus', 'blur'],
  ])('opens a tooltip with passes and sessions on %s', async (how, on, off) => {
    await counts();
    const act = async (name: string) => {
      if (how === 'hover') {
        content('review').dispatchEvent(new MouseEvent(name));
      } else if (name === 'focus') {
        node('review')!.focus();
      } else {
        node('review')!.blur();
      }
      await settle(200);
    };

    expect(tooltip()).toBeUndefined();
    await act(on);
    expect(tooltip()).toBe('2 passes, 2 sessions');
    await act(off);
    expect(tooltip()).toBeUndefined();
  });

  it('closes the tooltip on Escape and when the view moves', async () => {
    await counts();
    for (const event of [
      new KeyboardEvent('keydown', { key: 'Escape', bubbles: true }),
      new KeyboardEvent('keydown', { key: 'ArrowLeft', bubbles: true }),
      new WheelEvent('wheel', { bubbles: true }),
    ]) {
      node('fix')!.blur();
      node('fix')!.focus();
      await settle(200);
      expect(tooltip()).toBe('1 pass, 0 sessions');

      node('fix')!.dispatchEvent(event);
      await settle();
      expect(tooltip()).toBeUndefined();
    }
  });

  it('opens no tooltip for a step the item was not in', async () => {
    await counts();
    node('merge')!.focus();
    content('merge').dispatchEvent(new MouseEvent('mouseenter'));
    await settle(200);

    expect(tooltip()).toBeUndefined();
  });

  it('says passes, sessions and the number of each way in the list for screen readers', async () => {
    await counts();
    const list = element.querySelector('app-flow-diagram .hx-flow-list')!;
    const texts = [...list.querySelectorAll(':scope > li')].map((li) =>
      li.firstChild!.textContent!.trim(),
    );

    expect(texts).toContain('review, session, current, 2 passes, 2 sessions, running');
    expect(texts).toContain('new, start, done, 1 pass, 0 sessions');
    expect(texts).toContain('merge, merge, open');
    const ways = [...list.querySelectorAll('ul li')].map((li) => li.textContent!.trim());
    expect(ways).toContain('to fix, 1×, done');
    expect(ways).toContain('to review, 1×, current');
    expect(ways).toContain('to merge, open');
  });

  const word = (id: string) =>
    content(id).querySelector('.hx-flow-state')!.textContent!.trim().replace(/\s+/g, ' ');
  const moving = () => content('review').querySelector('.running .pi-spinner.pi-spin');
  const name = () => node('review')!.getAttribute('aria-label');
  const send = async (event: ReadEvent) => {
    dispatcher.stream.send({ ...event });
    await settle(10);
  };

  /** The results of the two sessions of the review that the events leave running. */
  const results = async (from: number, outcome: string) => {
    for (const [i, job] of [2, 3].entries()) {
      await send({ ...recorded[6], position: from + i, data: { job, outcome } });
    }
  };

  it('says how long the session runs, and goes on without a reload or a new name', async () => {
    await counts();
    await results(8, 'succeeded');
    // The dispatcher of the tests says it is 10:00 when its state is read.
    await send({ ...lease(10, 4, 'review'), time: '2026-12-22T10:00:00Z' });
    expect(word('review')).toMatch(/^running · \d+ s$/);
    expect(moving()).not.toBeNull();
    const named = name();

    await settle(5 * 60_000);

    expect(word('review')).toBe('running · 5 min');
    expect(name()).toBe(named);
  });

  it('says waiting once the session ended or lost its lease, and running with the next one', async () => {
    await counts();
    await results(8, 'failed');
    expect(word('review')).toBe('waiting');
    expect(content('review').querySelector('.pi-clock')).not.toBeNull();
    expect(moving()).toBeNull();
    expect(name()).toMatch(/, waiting$/);

    await send(lease(10, 4, 'review'));
    expect(word('review')).toBe('running · 0 s');
    expect(name()).toMatch(/, running$/);

    await send({ ...recorded[2], position: 11, type: 'job.lease_lost', data: { job: 4 } });
    expect(word('review')).toBe('waiting');
  });

  it('reads as before in a step that waits for a person', async () => {
    await counts();
    await send(step(8, 'review', 'handover'));

    expect(word('handover')).toBe('current');
    expect(word('merge')).toBe('open');
    expect(node('handover')!.getAttribute('aria-label')).not.toMatch(/waiting|running/);
  });

  it('reads as before at an end', async () => {
    await counts();
    await send(step(8, 'review', 'merged'));

    expect(word('merged')).toBe('done');
  });
});
