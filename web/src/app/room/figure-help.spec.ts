import { TestBed } from '@angular/core/testing';
import { Router } from '@angular/router';
import {
  Dispatcher,
  FakeSession,
  item,
  origin,
  report,
  state,
  totals,
  trends,
} from '../../testing/dispatcher';
import { App } from '../app';
import { appConfig } from '../app.config';
import { BROWSER } from '../auth/browser';
import { Session } from '../auth/session';
import { FETCH } from '../data/api';
import { Docs } from '../data/docs';
import { Follower } from '../data/follower';
import { figureHelp } from './figure-help';

const docs = 'https://docs.example/p';

let dispatcher: Dispatcher;
let element: HTMLElement;

async function settle(ms = 0): Promise<void> {
  await vi.advanceTimersByTimeAsync(ms);
  TestBed.tick();
  await vi.advanceTimersByTimeAsync(0);
  TestBed.tick();
}

async function render(path: string, address = docs): Promise<void> {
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
  // As the sign-in does with `docs_url` of GET /config.json.
  TestBed.inject(Docs).set(address);
  await TestBed.inject(Router).navigateByUrl(path);
  await settle(1);
  await settle(1);
}

const clean = (e: Element) => e.textContent!.replace(/\s+/g, ' ').trim();
const button = (name: string) =>
  element.querySelector<HTMLButtonElement>(`button[aria-label="About ${name}"]`)!;
const popover = () => document.querySelector<HTMLElement>('.hx-popover');
const tooltip = () => document.querySelector<HTMLElement>('.hx-tooltip-overlay');
const readMore = () => popover()?.querySelector('a') ?? null;
const key = async (target: Element, name: string, more: KeyboardEventInit = {}) => {
  const event = new KeyboardEvent('keydown', { key: name, bubbles: true, cancelable: true, ...more });
  target.dispatchEvent(event);
  await settle(1);
  return event;
};

const measured = () =>
  report({
    targets: [
      { figure: 'lead_p85', target: 129600, value: 1, result: 'met' },
      { figure: 'handover_rate', target: 0.2, value: 0.1, result: 'met' },
      { figure: 'conflicts_per_merged_item', target: 0.1, value: 0.5, result: 'too_few_items' },
      { figure: 'release_success_rate', target: 0.95, value: null, result: 'no_data', releases: 0 },
    ],
    release_figures: {
      released: 1,
      failed: 0,
      stopped: 0,
      empty: 0,
      success_rate: 1,
      median_lead_seconds: 60,
    },
    releases: [
      {
        repo: 'acme/shop',
        number: 1,
        step: 'released',
        requested_at: '2026-12-21T08:00:00Z',
        ended_at: '2026-12-21T09:00:00Z',
        duration_seconds: 3600,
      },
    ],
  });

it('has a sentence and a section for every figure', () => {
  for (const [name, { sentence, section }] of Object.entries(figureHelp)) {
    expect(sentence, name).toMatch(/^[A-Z][^.]*\.$/);
    expect(section, name).not.toBe('');
  }
});

it('says a lower bound only where a cost can be missing', () => {
  for (const [name, { sentence }] of Object.entries(figureHelp)) {
    if (sentence.includes('lower bound')) {
      expect(sentence, name).toMatch(/lower bound where some/);
    }
  }
});

describe('the help of a figure', () => {
  beforeEach(() => {
    vi.useFakeTimers({ now: Date.parse('2026-12-22T10:00:00Z') });
    window.matchMedia = (query: string) =>
      ({
        matches: false,
        media: query,
        addEventListener: () => undefined,
        removeEventListener: () => undefined,
      }) as unknown as MediaQueryList;
    dispatcher = new Dispatcher();
    dispatcher.snapshot = state(10, { items: [item(1)] });
    dispatcher.trends = trends();
    dispatcher.figures = totals({
      merged: 6,
      merged_by_hand: 1,
      median_lead_seconds: 3600,
      median_waited_for_start_seconds: 600,
      median_start_to_merged_seconds: 2400,
    });
    dispatcher.report = measured();
  });

  afterEach(() => {
    TestBed.inject(Follower).stop();
    element.remove();
    document.querySelectorAll('.cdk-overlay-container').forEach((o) => o.remove());
    vi.useRealTimers();
  });

  it('stands beside the name of every figure of the dashboard, with a sentence', async () => {
    await render('/dashboard');
    const cards = [...element.querySelectorAll('app-dashboard-page hx-stat-card')];
    const names = cards.map((card) => clean(card.querySelector('.hx-stat-card-label')!));
    // Cards, targets, quality, disturbances and releases.
    expect(new Set(names)).toEqual(
      new Set(Object.keys(figureHelp).filter((name) => name !== 'Merged by hand')),
    );
    for (const [i, card] of cards.entries()) {
      const name = names[i]!;
      const help = card.querySelector('.hx-stat-card-label button');
      expect(help?.getAttribute('aria-label'), name).toBe(
        `About ${name.charAt(0).toLowerCase()}${name.slice(1)}`,
      );
    }
    expect(element.textContent).not.toContain('What the times count');
  });

  it('stands beside the name of every figure of Today', async () => {
    await render('/');
    const lines = [...element.querySelectorAll('app-today > dl > dt')];
    expect(lines.map((dt) => dt.querySelector('button')?.getAttribute('aria-label'))).toEqual([
      'About merged',
      'About merged by hand',
      'About handed over',
      'About lead time',
      'About wait time',
      'About delivery time',
      'About known cost',
    ]);
    expect(element.textContent).not.toContain('What the times count');
  });

  it('shows the sentence with the pointer and with the focus', async () => {
    await render('/dashboard');
    const help = button('lead time');
    for (const [show, hide] of [
      ['mouseenter', 'mouseleave'],
      ['focusin', 'focusout'],
    ] as const) {
      help.dispatchEvent(new FocusEvent(show));
      await settle(1);
      expect(clean(tooltip()!), show).toBe(figureHelp['Lead time'].sentence);
      help.dispatchEvent(new FocusEvent(hide));
      await settle(1);
      expect(tooltip(), hide).toBeNull();
    }
  });

  it('opens the sentence with the way to the section, and Escape closes it', async () => {
    await render('/dashboard');
    const help = button('lead time');
    // A button: a tap, Enter and Space click it.
    expect(help.type).toBe('button');
    expect(help.getAttribute('aria-expanded')).toBe('false');
    help.dispatchEvent(new FocusEvent('focusin'));
    help.click();
    await settle(1);

    expect(help.getAttribute('aria-expanded')).toBe('true');
    expect(tooltip()).toBeNull();
    expect(popover()!.getAttribute('aria-label')).toBe('About lead time');
    expect(clean(popover()!.querySelector('p')!)).toBe(figureHelp['Lead time'].sentence);
    const link = readMore()!;
    expect(clean(link)).toBe('Read more');
    expect(link.getAttribute('href')).toBe(`${docs}/figures#lead-time`);
    expect(link.target).toBe('_blank');
    expect(link.rel).toBe('noopener');
    expect(document.activeElement).toBe(link);

    await key(link, 'Escape');
    expect(popover()).toBeNull();
    expect(help.getAttribute('aria-expanded')).toBe('false');
    expect(document.activeElement).toBe(help);
  });

  it('closes on Tab from the link and goes on from the button', async () => {
    await render('/dashboard');
    const help = button('lead time');
    for (const shiftKey of [false, true]) {
      help.click();
      await settle(1);
      const event = await key(readMore()!, 'Tab', { shiftKey });
      expect(popover()).toBeNull();
      expect(document.activeElement).toBe(help);
      // Forward, the browser moves on from the button; backward, it stays there.
      expect(event.defaultPrevented).toBe(shiftKey);
    }
  });

  it('keeps the sentence and has no link without an address of the documentation', async () => {
    await render('/', '');
    button('lead time').click();
    await settle(1);
    expect(clean(popover()!)).toBe(figureHelp['Lead time'].sentence);
    expect(readMore()).toBeNull();
    await key(document.body, 'Escape');
    expect(popover()).toBeNull();
  });
});
