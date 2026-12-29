import { ChangeDetectionStrategy, Component, CSP_NONCE, signal } from '@angular/core';
import { TestBed } from '@angular/core/testing';
import { HxInput } from '@gravionlabs/helix-ui';
import { Grid } from './grid';
import { compare, type GridColumn, type GridSort, nextSort } from './grid-model';

interface Fruit {
  name: string;
  note: string;
}

@Component({
  imports: [Grid, HxInput],
  changeDetection: ChangeDetectionStrategy.OnPush,
  template: `
    <app-grid
      label="Fruit"
      [columns]="columns"
      [rows]="rows()"
      [rowKey]="key"
      [sort]="sort()"
      [fill]="fill"
      [focusableRows]="focusable"
      [focusRow]="focusRow"
      (sortChange)="sorted.push($event)"
      (picked)="picked.push($event.name)"
      (rowFocused)="focused = focused + 1"
    >
      <ng-template #cell let-row let-field="field">
        @if (field === 'name') {
          <span data-name>{{ row.name }}</span> <a href="#x">more</a>
        } @else {
          {{ row.note }}
        }
      </ng-template>
      <ng-template #filter let-field
        ><input hx-input [attr.aria-label]="'Filter ' + field"
      /></ng-template>
    </app-grid>
  `,
})
class Page {
  readonly columns: GridColumn<Fruit>[] = [
    { field: 'name', header: 'Name', flex: 1, minWidth: 96, bare: true },
    {
      field: 'note',
      header: 'Note',
      flex: 1,
      minWidth: 96,
      sortable: false,
      blank: (row) => !row.note,
    },
  ];
  readonly rows = signal<Fruit[]>([
    { name: 'pear', note: 'ripe' },
    { name: 'apple', note: '' },
  ]);
  readonly sort = signal<GridSort | null>(null);
  readonly key = (row: Fruit) => row.name;
  static options = { fill: false, focusable: false, focusRow: '' };
  readonly fill = Page.options.fill;
  readonly focusable = Page.options.focusable;
  readonly focusRow = Page.options.focusRow;
  readonly picked: string[] = [];
  readonly sorted: string[] = [];
  focused = 0;
}

let element: HTMLElement;
let page: Page;
let resize: (width: number) => Promise<void>;

async function settle(): Promise<void> {
  await vi.advanceTimersByTimeAsync(50);
  TestBed.tick();
  await vi.advanceTimersByTimeAsync(50);
}

async function render(options: Partial<typeof Page.options> = {}): Promise<void> {
  Page.options = { fill: false, focusable: false, focusRow: '', ...options };
  TestBed.configureTestingModule({
    providers: [{ provide: CSP_NONCE, useValue: 'nonce-of-grid' }],
  });
  const fixture = TestBed.createComponent(Page);
  page = fixture.componentInstance;
  element = fixture.nativeElement as HTMLElement;
  // Focus needs the element in the page.
  document.body.append(element);
  await settle();
}

const grid = () => element.querySelector<HTMLElement>('app-grid')!;
const rows = () => [...element.querySelectorAll<HTMLElement>('.ag-row')];
const row = (name: string) => rows().find((r) => r.getAttribute('row-id') === name)!;
const names = () => [...element.querySelectorAll('[data-name]')].map((e) => e.textContent);
const press = (on: Element, key: string) => {
  const event = new KeyboardEvent('keydown', { key, bubbles: true, cancelable: true });
  let reached = false;
  const listen = () => (reached = true);
  grid().addEventListener('keydown', listen);
  on.dispatchEvent(event);
  grid().removeEventListener('keydown', listen);
  return { reached, prevented: event.defaultPrevented };
};

beforeEach(() => {
  vi.useFakeTimers();
  let callback: () => void = () => undefined;
  vi.stubGlobal(
    'ResizeObserver',
    class {
      constructor(private readonly on: () => void) {}
      // AG Grid observes elements of its own.
      observe(target: Element) {
        if (target.localName === 'app-grid') {
          callback = this.on;
        }
      }
      unobserve() {}
      disconnect() {}
    },
  );
  resize = async (width) => {
    Object.defineProperty(grid(), 'clientWidth', { value: width, configurable: true });
    callback();
    await settle();
    await settle();
  };
});

afterEach(() => {
  element.remove();
  vi.unstubAllGlobals();
  vi.useRealTimers();
});

describe('the grid every page shares', () => {
  it('is named, and its styles carry the nonce', async () => {
    await render();

    expect(element.querySelector('ag-grid-angular')!.getAttribute('aria-label')).toBe('Fruit');
    expect([...document.querySelectorAll('style')].map((s) => s.nonce)).toContain('nonce-of-grid');
  });

  it('keeps the elements and the focus of a row over new rows of the same key', async () => {
    await render({ focusable: true });
    const before = row('pear');
    before.focus();

    page.rows.set([{ name: 'pear', note: 'soft' }]);
    await settle();

    expect(row('pear')).toBe(before);
    expect(row('pear').textContent).toContain('soft');
    expect(document.activeElement).toBe(before);
  });

  it('leaves Tab to the page', async () => {
    await render();

    expect(press(element.querySelector('[data-name]')!, 'Tab').reached).toBe(false);
    expect(press(element.querySelector('button[data-sort]')!, 'Tab').reached).toBe(false);
    for (const scroller of element.querySelectorAll('[class*="scroll-viewport"]')) {
      expect(scroller.getAttribute('tabindex')).toBe('-1');
    }
    expect(rows().map((r) => r.getAttribute('tabindex'))).not.toContain('0');
  });

  it('picks a row by a click, but not by a link in it', async () => {
    await render();

    element.querySelector<HTMLAnchorElement>('a')!.click();
    row('apple').click();
    await settle();

    expect(page.picked).toEqual(['apple']);
  });

  it('picks a focusable row by Enter and Space, and keeps Tab from the grid', async () => {
    await render({ focusable: true });
    expect(row('pear').tabIndex).toBe(0);

    expect(press(row('pear'), 'Enter').prevented).toBe(true);
    expect(press(row('apple'), ' ').prevented).toBe(true);
    // A key of a link in the row is the link's.
    expect(press(row('pear').querySelector('a')!, 'Enter').prevented).toBe(false);
    expect(press(row('pear'), 'a').prevented).toBe(false);
    expect(press(row('pear'), 'Tab').reached).toBe(false);

    expect(page.picked).toEqual(['pear', 'apple']);
  });

  it('gives the focus to the row it is asked for', async () => {
    await render({ focusable: true, focusRow: 'apple' });

    expect(document.activeElement).toBe(row('apple'));
    expect(page.focused).toBe(1);
  });

  it('focuses nothing for a row that is not there', async () => {
    await render({ focusable: true, focusRow: 'plum' });

    expect(document.activeElement).toBe(document.body);
    expect(page.focused).toBe(0);
  });

  it('asks the page to sort, and sorts as the page says', async () => {
    await render();
    const button = element.querySelector<HTMLButtonElement>('button[data-sort="name"]')!;
    expect(element.querySelector('button[data-sort="note"]')).toBeNull();

    button.click();
    await settle();
    expect(page.sorted).toEqual(['name']);
    expect(names()).toEqual(['pear', 'apple']);

    page.sort.set({ field: 'name', dir: 'asc' });
    await settle();
    expect(names()).toEqual(['apple', 'pear']);
    expect(button.getAttribute('aria-label')).toBe('Sort by Name, ascending');
  });

  it('turns every row into one block below 60rem, with the headings above', async () => {
    await render();
    expect(element.querySelector('.headings')).toBeNull();

    await resize(959);

    // A column that does not sort has no heading above the grid.
    expect(element.querySelectorAll('.headings app-grid-heading')).toHaveLength(1);
    expect(element.querySelector('.headings input')!.getAttribute('aria-label')).toBe('Filter name');
    const block = (name: string) =>
      row(name).querySelector('[col-id="item"]')!.textContent!.replace(/\s+/g, ' ').trim();
    expect(block('pear')).toBe('pearmoreNote ripe');
    expect(block('apple')).toBe('applemore');

    await resize(960);

    expect(element.querySelector('.headings')).toBeNull();
    expect(row('pear').querySelector('[col-id="item"]')).toBeNull();
  });

  it.each([
    [false, false],
    [true, true],
  ])('takes the height of its page only when told to: %s', async (fill, filled) => {
    await render({ fill });

    expect(grid().classList.contains('fill')).toBe(filled);
    expect(element.querySelector('.ag-layout-auto-height') === null).toBe(filled);
  });
});

describe('the order of a column', () => {
  it.each<[GridSort | null, GridSort | null]>([
    [null, { field: 'a', dir: 'asc' }],
    [{ field: 'b', dir: 'desc' }, { field: 'a', dir: 'asc' }],
    [{ field: 'a', dir: 'asc' }, { field: 'a', dir: 'desc' }],
    [{ field: 'a', dir: 'desc' }, null],
  ])('goes on from %o', (sort, next) => {
    expect(nextSort(sort, 'a')).toEqual(next);
  });

  it.each([
    ['b', 'a', 1],
    [2, 10, -1],
    [undefined, 0, -1],
    [undefined, undefined, 0],
    [null, 0, 1],
    ['z', null, -1],
    [null, null, 0],
  ])('compares %s with %s', (a, b, sign) => {
    expect(Math.sign(compare(a, b))).toBe(sign);
  });

  // The grid turns the answer around for a descending column, so a value not known is last there.
  it.each([
    [null, 'a', -1],
    [1, null, 1],
    [null, null, 0],
    [2, 10, -1],
  ])('answers a descending column for %s and %s', (a, b, sign) => {
    // `|| 0`: an answer of -0 is one of equal values too.
    expect(Math.sign(compare(a, b, true)) || 0).toBe(sign);
  });
});
