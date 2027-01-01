import {
  afterNextRender,
  ChangeDetectionStrategy,
  Component,
  computed,
  contentChild,
  CSP_NONCE,
  DestroyRef,
  effect,
  ElementRef,
  forwardRef,
  inject,
  input,
  output,
  signal,
  type TemplateRef,
  untracked,
} from '@angular/core';
import { helixGridTheme } from '@gravionlabs/helix-ag-grid';
import { AgGridAngular } from 'ag-grid-angular';
import {
  CellStyleModule,
  ClientSideRowModelApiModule,
  ClientSideRowModelModule,
  type ColDef,
  ColumnApiModule,
  ColumnAutoSizeModule,
  type GridApi,
  type GridReadyEvent,
  type Module,
  type ProcessRowParams,
  RenderApiModule,
  RowApiModule,
  RowAutoHeightModule,
  type RowClickedEvent,
  ScrollApiModule,
} from 'ag-grid-community';
import { GridCell } from './grid-cell';
import { GridHeader, GridHeading } from './grid-heading';
import {
  blockColumn,
  type CellContext,
  compare,
  type GridColumn,
  type GridSort,
  GridView,
} from './grid-model';

/** Narrower than this (60rem) a row is a block, and the headings stand above the grid. */
const narrowBelow = 960;

/**
 * What every AG Grid of the app shares: the theme, the nonce, the rules for Tab and focus, sorting
 * by the keyboard, and one block per row in a narrow page. The page gives the columns and the rows,
 * a template `#cell` for a value and, where it filters, a template `#filter`; it holds the sorting
 * and gets the picked row. In a narrow page a row is a block and the headings, which sort and
 * filter, stand above the grid. The grid is as high as its rows, unless it fills its page.
 */
@Component({
  selector: 'app-grid',
  imports: [AgGridAngular, GridHeading],
  providers: [{ provide: GridView, useExisting: forwardRef(() => Grid) }],
  changeDetection: ChangeDetectionStrategy.OnPush,
  styleUrl: './grid.css',
  host: { '[class.fill]': 'fill()', '[class.none]': '!rows().length' },
  template: `
    @if (narrow()) {
      <div class="headings" role="group" aria-label="Sort and filter">
        @for (column of headings(); track column.field) {
          <app-grid-heading [field]="column.field" />
        }
      </div>
    }
    <ag-grid-angular
      [attr.aria-label]="label()"
      [theme]="theme"
      [modules]="modules"
      [styleNonce]="nonce"
      [columnDefs]="definitions()"
      [defaultColDef]="defaults"
      [rowData]="rows()"
      [getRowId]="rowId"
      [domLayout]="fill() ? 'normal' : 'autoHeight'"
      [headerHeight]="narrow() ? 0 : undefined"
      [processRowPostCreate]="prepare"
      [suppressCellFocus]="true"
      [tabIndex]="-1"
      [suppressHeaderFocus]="true"
      [suppressNoRowsOverlay]="true"
      [suppressColumnVirtualisation]="true"
      [suppressDragLeaveHidesColumns]="true"
      [ensureDomOrder]="true"
      [animateRows]="false"
      (gridReady)="ready($event)"
      (firstDataRendered)="returnFocus()"
      (rowClicked)="clicked($event)"
    />
  `,
})
export class Grid<T extends object = object> extends GridView {
  /** The name of the grid for a screen reader. */
  readonly label = input.required<string>();
  /** The columns do not change while the grid is there: widths and order stay. */
  readonly columns = input.required<GridColumn[], GridColumn<T>[]>({
    transform: (columns) => columns as GridColumn[],
  });
  /** The fields of the columns that are not shown; these may change. */
  readonly hidden = input<readonly string[]>([]);
  readonly rows = input.required<T[]>();
  readonly rowKey = input.required<(row: T) => string>();
  readonly sort = input<GridSort | null>(null);
  /**
   * What the person chose to see. With another one the rows are read from the first one on; other
   * rows alone, as of a new state, keep the place.
   */
  readonly choice = input<unknown>();
  /** The grid takes the height its page gives it, and the rows scroll within it. */
  readonly fill = input(false);
  /** A row is reached by Tab and picked by Enter or Space, not by a click alone. */
  readonly focusableRows = input(false);
  /** The row to be scrolled to once, counted from the first. */
  readonly start = input(0);
  /** The key of the row that gets the focus when the grid appears, `''` for none. */
  readonly focusRow = input('');
  readonly sortChange = output<string>();
  readonly picked = output<T>();
  readonly rowFocused = output<void>();

  readonly cell = contentChild.required<TemplateRef<CellContext>>('cell');
  readonly filter = contentChild<TemplateRef<{ $implicit: string }>>('filter');

  private readonly host = inject<ElementRef<HTMLElement>>(ElementRef).nativeElement;
  // Quartz names a light color scheme of its own, which would draw the focus rings and the
  // scrollbars of the browser light in the dark theme too.
  protected readonly theme = helixGridTheme.withParams({
    browserColorScheme: 'inherit',
    cellHorizontalPadding: 8,
  });
  /** The style elements the grid adds carry the nonce of the content security policy. */
  protected readonly nonce = inject(CSP_NONCE, { optional: true }) ?? undefined;
  protected readonly modules: Module[] = [
    ClientSideRowModelModule,
    ClientSideRowModelApiModule,
    CellStyleModule,
    ColumnApiModule,
    ColumnAutoSizeModule,
    RenderApiModule,
    RowApiModule,
    RowAutoHeightModule,
    ScrollApiModule,
  ];
  protected readonly defaults: ColDef<T> = {
    cellRenderer: GridCell,
    headerComponent: GridHeader,
    resizable: true,
    sortable: true,
    autoHeight: true,
    autoHeaderHeight: true,
    // A renderer also shows what is not the value of its column.
    equals: () => false,
  };
  protected readonly definitions = computed<ColDef<T>[]>(() => [
    ...this.columns().map(({ field, flex, minWidth, sortable = true, compare: own }) => ({
      colId: field,
      field: field as ColDef<T>['field'],
      comparator:
        own ??
        ((a: unknown, b: unknown, _: unknown, __: unknown, descending: boolean) =>
          compare(a, b, descending)),
      flex,
      minWidth,
      sortable,
      // Never drawn, not even until the grid is ready; later changes are the effect's.
      initialHide: untracked(() => this.hidden().includes(field)),
    })),
    // Its heading is not shown: the headings stand above the grid.
    {
      colId: blockColumn,
      headerName: 'Row',
      headerComponent: null,
      autoHeaderHeight: false,
      flex: 1,
      initialHide: true,
      sortable: false,
    },
  ]);
  /** A column that does not sort has nothing to offer above the grid. */
  readonly shown = computed(() => this.columns().filter((c) => !this.hidden().includes(c.field)));
  protected readonly headings = computed(() => this.shown().filter((c) => c.sortable !== false));
  protected readonly rowId = ({ data }: { data: T }) => this.rowKey()(data);

  protected readonly narrow = signal(false);
  private readonly api = signal<GridApi<T> | null>(null);

  constructor() {
    super();
    // A narrow page shows the block in place of the columns.
    effect(() => {
      const api = this.api();
      const narrow = this.narrow();
      const hidden = this.hidden();
      const shown = this.shown().map((c) => c.field);
      if (!api || api.isDestroyed()) {
        return;
      }
      untracked(() => {
        api.setColumnsVisible(shown, !narrow);
        api.setColumnsVisible([...hidden], false);
        api.setColumnsVisible([blockColumn], narrow);
      });
    });
    // The sorting of the page; after it, or another choice, the rows are read from the first one.
    effect(() => {
      const api = this.api();
      const sort = this.sort();
      this.choice();
      if (!api || api.isDestroyed()) {
        return;
      }
      untracked(() => {
        api.applyColumnState({
          state: sort ? [{ colId: sort.field, sort: sort.dir }] : [],
          defaultState: { sort: null },
        });
        if (this.fill() && api.getDisplayedRowCount()) {
          api.ensureIndexVisible(0, 'top');
        }
      });
    });

    const destroyed = inject(DestroyRef);
    afterNextRender(() => {
      if (typeof ResizeObserver === 'undefined') {
        return;
      }
      const observer = new ResizeObserver(() => {
        // A grid that is not laid out has no width.
        if (this.host.clientWidth) {
          this.narrow.set(this.host.clientWidth < narrowBelow);
        }
      });
      observer.observe(this.host);
      destroyed.onDestroy(() => observer.disconnect());
    });
  }

  toggleSort(field: string): void {
    this.sortChange.emit(field);
  }

  moveColumn(field: string, by: 1 | -1): void {
    const api = this.api();
    const shown = api?.getAllDisplayedColumns().map((c) => c.getColId()) ?? [];
    const from = shown.indexOf(field);
    const to = from + by;
    // In a narrow page the column is not shown and has no place to leave.
    if (api && from >= 0 && to >= 0 && to < shown.length) {
      // The hidden column of a narrow page is the last one, behind every place here.
      const all = api.getColumnState().map((c) => c.colId);
      api.moveColumns([field], all.indexOf(shown[to]));
    }
  }

  widenColumn(field: string, by: number): void {
    const api = this.api();
    const column = api?.getColumn(field);
    if (column) {
      api!.setColumnWidths([{ key: field, newWidth: column.getActualWidth() + by }]);
    }
  }

  protected ready(event: GridReadyEvent<T>): void {
    this.api.set(event.api);
    // The browser lets Tab reach an element that only scrolls; the scrollbars of the grid are
    // such ones, and nothing of them shows the focus. The rows scroll with what is in them.
    for (const scroller of this.host.querySelectorAll('[class*="scroll-viewport"]')) {
      scroller.setAttribute('tabindex', '-1');
    }
    // After the sorting and the rows are in place.
    const first = this.start();
    if (first) {
      setTimeout(() => {
        const count = event.api.isDestroyed() ? 0 : event.api.getDisplayedRowCount();
        if (count) {
          event.api.ensureIndexVisible(Math.min(first, count - 1), 'top');
        }
      });
    }
  }

  protected readonly prepare = ({ eRow, node }: ProcessRowParams<T>): void => {
    if (!this.focusableRows()) {
      return;
    }
    const row = eRow as HTMLElement;
    row.tabIndex = 0;
    row.onkeydown = (event: KeyboardEvent) => {
      if (event.key === 'Tab') {
        // The grid would take it for itself.
        event.stopPropagation();
      } else if (event.target === row && (event.key === 'Enter' || event.key === ' ')) {
        // Space would scroll the page.
        event.preventDefault();
        this.picked.emit(node.data!);
      }
    };
  };

  protected returnFocus(): void {
    const key = this.focusRow();
    const api = this.api();
    const node = key && api?.getRowNode(key);
    if (!api || !node) {
      return;
    }
    api.ensureNodeVisible(node);
    const rows = this.host.querySelectorAll<HTMLElement>('.ag-row');
    const row = [...rows].find((e) => e.getAttribute('row-id') === key);
    if (row) {
      row.focus();
      this.rowFocused.emit();
    }
  }

  protected clicked({ data, event }: RowClickedEvent<T>): void {
    // A link of the row, such as that of a pull request, goes its own way.
    if (data && !(event?.target as Element | null)?.closest('a')) {
      this.picked.emit(data);
    }
  }
}
