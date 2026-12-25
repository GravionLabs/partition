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

let dispatcher: Dispatcher;
let fixture: ComponentFixture<App>;
let element: HTMLElement;
let wide: boolean;
let resized: () => void;

async function settle(ms = 0): Promise<void> {
  await vi.advanceTimersByTimeAsync(ms);
  TestBed.tick();
  await vi.advanceTimersByTimeAsync(0);
}

async function render(): Promise<void> {
  const path = '/items/acme/shop/42';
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

describe('the diagram of an item', () => {
  beforeEach(() => {
    vi.useFakeTimers({ now: Date.parse('2026-12-22T11:00:00Z') });
    wide = true;
    // jsdom has none, and the graph library watches the size of its nodes.
    vi.stubGlobal(
      'ResizeObserver',
      class {
        observe(): void {}
        unobserve(): void {}
        disconnect(): void {}
      },
    );
    window.matchMedia = (query: string) =>
      ({
        get matches() {
          return query.startsWith('(min-width') && wide;
        },
        media: query,
        addEventListener: (_: string, listener: () => void) => {
          if (query.startsWith('(min-width')) {
            resized = listener;
          }
        },
        removeEventListener: () => undefined,
      }) as unknown as MediaQueryList;
    dispatcher = new Dispatcher();
    dispatcher.flows = flows;
    dispatcher.snapshot = state(4, { items: [item(42, 'review')] });
    dispatcher.itemParts = { 0: part(past, 4) };
  });

  afterEach(() => {
    TestBed.inject(Follower).stop();
    vi.useRealTimers();
    vi.unstubAllGlobals();
  });

  it('takes the place of the bar on a wide page', async () => {
    await render();

    expect(diagramElement()).not.toBeNull();
    expect(bar()).toBeNull();
    expect(node('review')!.getAttribute('data-state')).toBe('current');
    expect(node('implement')!.getAttribute('data-state')).toBe('done');
    expect(node('repair')).toBeNull();
  });

  it('leaves the bar on a narrow page, also one that was wide', async () => {
    wide = false;
    await render();
    expect(diagramElement()).toBeNull();
    expect(bar()).not.toBeNull();

    wide = true;
    resized();
    await settle();
    expect(diagramElement()).not.toBeNull();
    expect(bar()).toBeNull();
  });

  it('leaves the bar for a flow the dispatcher does not describe', async () => {
    dispatcher.flows = { version: 1, flows: [], routes: [] };
    await render();

    expect(diagramElement()).toBeNull();
    expect(bar()).not.toBeNull();
  });

  it('leaves the bar while the flows cannot be read, and asks again', async () => {
    dispatcher.flowReads.push(new TypeError('offline'));
    await render();
    expect(diagramElement()).toBeNull();
    expect(bar()).not.toBeNull();

    await settle(flowsEvery);
    expect(diagramElement()).not.toBeNull();
  });

  it('claims nothing while the history is being read', async () => {
    dispatcher.itemParts = { 0: new TypeError('offline') };
    await render();

    expect(diagramElement()).toBeNull();
    expect(bar()).toBeNull();
  });

  it('is there for a handed over item, under its reason', async () => {
    dispatcher.snapshot = state(5, { items: [item(42, 'handover')] });
    dispatcher.itemParts = { 0: part([...past, step(5, 'review', 'handover')], 5) };
    await render();

    expect(element.querySelector('app-item .needs')).not.toBeNull();
    expect(node('handover')!.getAttribute('data-state')).toBe('current');
  });

  it('shows all disturbances with the switch', async () => {
    await render();
    const toggle = element.querySelector<HTMLInputElement>('app-flow-diagram [role="switch"]')!;

    toggle.click();
    await settle();
    expect(node('repair')).not.toBeNull();
    expect(node('closed')).not.toBeNull();

    toggle.click();
    await settle();
    expect(node('repair')).toBeNull();
  });

  it('marks the sessions of the step that is chosen, and brings the newest into view', async () => {
    const shown: string[] = [];
    HTMLElement.prototype.scrollIntoView = function () {
      shown.push(this.getAttribute('data-entry')!);
    };
    try {
      await render();

      node('implement')!.click();
      await settle();
      expect(marked()).toEqual(['job-1']);
      expect(shown).toEqual(['job-1']);
      expect(element.textContent).toContain('1 session of the step implement marked');

      node('merge')!.click();
      await settle();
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

    /** jsdom lays nothing out: the size of the viewport is given by hand. */
    async function laidOut(): Promise<HxFlow> {
      await render();
      const viewport = element.querySelector<HTMLElement>('.hx-flow-viewport')!;
      Object.defineProperty(viewport, 'clientWidth', { value: 600 });
      Object.defineProperty(viewport, 'clientHeight', { value: 300 });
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
      node('implement')!.click();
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
