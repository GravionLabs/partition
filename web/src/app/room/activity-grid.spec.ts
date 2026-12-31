import { TestBed } from '@angular/core/testing';
import { provideRouter } from '@angular/router';
import type { ReadActivity } from '../data/read-activity';
import { ActivityGrid, unfoldedKey } from './activity-grid';
import { FOLDS_STORAGE } from './folds';

const now = Date.parse('2026-12-22T10:00:00Z');
let stored: Map<string, string>;
let narrow: boolean;

const activity: ReadActivity = {
  version: 1,
  since: '',
  until: '',
  read_at: '',
  merges: [{ time: '2026-12-22T09:05:00Z', repo: 'acme/shop', number: 7, title: 'Show the date' }],
  spans: [
    { kind: 'base_red', repo: 'acme/app', from: '2026-12-22T09:00:00Z', to: null },
    { kind: 'handover', repo: 'acme/app', number: 8, title: 'Send mails', from: '2026-12-22T09:00:00Z', to: null },
    { kind: 'idle', from: '2026-12-22T02:00:00Z', to: '2026-12-22T03:00:00Z' },
  ],
};

async function render(read: ReadActivity | null = activity, failed = false, repo = '') {
  TestBed.configureTestingModule({
    providers: [
      provideRouter([]),
      {
        provide: FOLDS_STORAGE,
        useValue: {
          getItem: (key: string) => stored.get(key) ?? null,
          setItem: (key: string, value: string) => void stored.set(key, value),
        },
      },
    ],
  });
  const fixture = TestBed.createComponent(ActivityGrid);
  fixture.componentRef.setInput('activity', read);
  fixture.componentRef.setInput('failed', failed);
  fixture.componentRef.setInput('now', now);
  fixture.componentRef.setInput('repo', repo);
  const element = fixture.nativeElement as HTMLElement;
  // Focus needs the element in the page.
  document.body.append(element);
  await fixture.whenStable();
  return { fixture, element };
}

const grids = (element: HTMLElement) => [...element.querySelectorAll<HTMLElement>('[role="grid"]')];
const cell = (element: HTMLElement, label: string) =>
  element.querySelector<HTMLElement>(`[role="gridcell"][aria-label^="${label} to"]`)!;
/** The columns of today. */
const todays = (element: HTMLElement) =>
  [...grids(element)[0].querySelectorAll('[role="row"]')][1].querySelectorAll<HTMLElement>(
    '[role="gridcell"]',
  );
const press = (key: string) =>
  document.activeElement!.dispatchEvent(new KeyboardEvent('keydown', { key, bubbles: true }));
const details = (element: HTMLElement) =>
  element.querySelector('.details')?.textContent?.replace(/\s+/g, ' ').trim();
const button = (element: HTMLElement) => element.querySelector<HTMLButtonElement>('button')!;

describe('ActivityGrid', () => {
  beforeEach(() => {
    vi.stubEnv('TZ', 'UTC');
    // A region with a clock of 24 hours.
    vi.spyOn(navigator, 'languages', 'get').mockReturnValue(['de-DE']);
    stored = new Map();
    narrow = false;
    window.matchMedia = (media: string) =>
      ({
        matches: narrow,
        media,
        addEventListener: () => undefined,
        removeEventListener: () => undefined,
      }) as unknown as MediaQueryList;
  });
  afterEach(() => {
    vi.unstubAllEnvs();
    vi.restoreAllMocks();
    document.body.replaceChildren();
  });

  it('draws a line per day, with idle hatched and red on top of a person', async () => {
    const { element } = await render();
    const rows = grids(element)[0].querySelectorAll('[role="rowheader"]');
    expect([...rows].map((r) => r.textContent!.trim())).toEqual(['Mon', 'Tue']);
    expect(cell(element, '02:00').getAttribute('aria-label')).toBe('02:00 to 02:15: quiet');
    const idle = todays(element)[8];
    expect(idle.getAttribute('aria-label')).toBe('02:00 to 02:15: idle');
    expect(idle.querySelector('.area.idle')).not.toBeNull();
    const both = todays(element)[36];
    expect(both.getAttribute('aria-label')).toBe('09:00 to 09:15: 1 merged, red base, needs a person');
    expect(both.querySelector('.strip.red')).not.toBeNull();
    expect(both.querySelector('.strip.person')).toBeNull();
    expect(both.querySelector<HTMLElement>('.bar')!.style.height).toBe('100%');
    expect(todays(element)[90].getAttribute('aria-label')).toBe('22:30 to 22:45: to come');
    expect(todays(element)[90].querySelector('.idle, .bar, .red, .person')).toBeNull();
  });

  it('draws the legend with the elements and classes of the columns, unfolded too', async () => {
    stored.set(unfoldedKey, 'true');
    const { element } = await render();
    const swatches = [...element.querySelectorAll('.legend .swatch')].map((s) => [
      s.classList.contains('idle'),
      [...s.children].map((c) => c.className),
    ]);
    expect(swatches).toEqual([
      [false, ['bar']],
      [true, []],
      [false, ['strip red']],
      [false, ['strip person']],
    ]);
    for (const mark of ['.area > .bar', '.area.idle', '.strip.red']) {
      expect(grids(element)[0].querySelector(`.cell ${mark}`), mark).not.toBeNull();
    }
    // A line per repository has one for each trouble.
    for (const mark of ['.area > .bar', '.strip.red', '.strip.person']) {
      expect(grids(element)[1].querySelector(`.cell ${mark}`), mark).not.toBeNull();
    }
  });

  it('unfolds the repositories, the most merges first, and keeps the choice', async () => {
    const { fixture, element } = await render();
    expect(grids(element).length).toBe(1);
    button(element).click();
    await fixture.whenStable();
    expect(button(element).getAttribute('aria-expanded')).toBe('true');
    expect(stored.get(unfoldedKey)).toBe('true');
    const names = [...grids(element)[1].querySelectorAll('[role="rowheader"]')].map((r) =>
      r.getAttribute('aria-label'),
    );
    expect(names).toEqual(['acme/shop, Mon', 'acme/shop, Tue', 'acme/app, Mon', 'acme/app, Tue']);
  });

  it('starts unfolded when the browser kept it so', async () => {
    stored.set(unfoldedKey, 'true');
    const { element } = await render();
    expect(grids(element).length).toBe(2);
  });

  it('shows below the grid what happened in a clicked column, with links to the items', async () => {
    const { fixture, element } = await render();
    todays(element)[36].click();
    await fixture.whenStable();
    expect(details(element)).toContain('Tuesday');
    expect(details(element)).toContain('Merged acme/shop#7 Show the date');
    expect(details(element)).toContain('Red base of acme/app since');
    expect(details(element)).toContain('Needs a person: acme/app#8 Send mails since');
    expect([...element.querySelectorAll('.details a')].map((a) => a.getAttribute('href'))).toEqual([
      '/items/acme/shop/7',
      '/items/acme/app/8',
    ]);
  });

  it('chooses a column by the arrows and Enter', async () => {
    const { fixture, element } = await render();
    const stop = element.querySelector<HTMLElement>('[role="gridcell"][tabindex="0"]')!;
    // Tab reaches the column of now.
    expect(stop.getAttribute('aria-label')).toMatch(/^10:00 to 10:15:/);
    stop.focus();
    press('ArrowRight');
    expect(document.activeElement).toBe(stop);
    press('ArrowUp');
    expect(document.activeElement!.getAttribute('data-at')).toBe('0:40');
    press('ArrowDown');
    for (let i = 0; i < 32; i++) {
      press('ArrowLeft');
    }
    press('Enter');
    await fixture.whenStable();
    expect(details(element)).toContain('02:00 to 02:15');
    expect(details(element)).toContain('Idle since');
  });

  it('keeps the focus when the line of a narrow window moves on', async () => {
    narrow = true;
    const { fixture, element } = await render();
    const stop = element.querySelector<HTMLElement>('[role="gridcell"][tabindex="0"]')!;
    stop.focus();
    fixture.componentRef.setInput('now', now + 15 * 60_000);
    await fixture.whenStable();
    expect(document.activeElement).toBe(stop);
  });

  it('shows the last 12 hours in one line in a narrow window', async () => {
    narrow = true;
    const { element } = await render();
    expect(grids(element)[0].querySelectorAll('[role="row"]').length).toBe(1);
    expect(grids(element)[0].querySelectorAll('[role="gridcell"]').length).toBe(48);
  });

  it('narrows to the repository and keeps the idle time', async () => {
    const { element } = await render(activity, false, 'acme/shop');
    expect(todays(element)[36].getAttribute('aria-label')).toBe('09:00 to 09:15: 1 merged');
    expect(todays(element)[8].getAttribute('aria-label')).toBe('02:00 to 02:15: idle');
  });

  it('keeps the place of the grid while the first read is out', async () => {
    const { element } = await render(null);
    expect(element.querySelector('.reading hx-skeleton')).not.toBeNull();
    expect(element.querySelector('.reading .body [role="grid"]')).not.toBeNull();
    expect(element.textContent).toContain('Reading the time grid');
  });

  it('says that it could not be read', async () => {
    const { element } = await render(null, true);
    expect(element.textContent).toContain('The time grid could not be read.');
    expect(element.querySelector('[role="grid"]')).toBeNull();
  });
});
