import {
  CSP_NONCE,
  ChangeDetectionStrategy,
  Component,
  DestroyRef,
  ElementRef,
  afterNextRender,
  computed,
  effect,
  forwardRef,
  inject,
  signal,
  untracked,
} from '@angular/core';
import { toSignal } from '@angular/core/rxjs-interop';
import { ActivatedRoute, type Params, Router } from '@angular/router';
import { helixGridTheme } from '@gravionlabs/helix-ag-grid';
import { HxEmptyState, HxPageHeader } from '@gravionlabs/helix-ui';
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
  RenderApiModule,
  RowApiModule,
  RowAutoHeightModule,
  type RowClickedEvent,
  ScrollApiModule,
} from 'ag-grid-community';
import { Me } from '../data/me';
import { StateStore } from '../data/state.store';
import { number } from '../room/format';
import { injectRepoFilter } from '../room/page';
import { RepoFilter } from '../room/repo-filter';
import { itemPage } from '../room/view';
import { readChoice, type SortField, sortFields } from './choice';
import { blockColumn, ItemsCell } from './items-cell';
import { ItemsGridHeader, ItemsHeading } from './items-heading';
import { type Option, ItemsView } from './items-view';
import { entry, fitting, type ItemEntry } from './list';
import { readPeriod } from './period';
import { PeriodItems } from './period-items';

/** The rows one page had before the rows scrolled; an address may still name such a page. */
const pageSize = 50;

/** The choice "Mine" among the users. No user is named so: Postgres takes no NUL in a text. */
const own = '\0mine';

/** Narrower than this (60rem) a row is a block, and the headings stand above the grid. */
const narrowBelow = 960;

/** The widths of the columns as they start: a share of the rest, and the least. */
const widths: Record<SortField, { flex: number; minWidth: number }> = {
  number: { flex: 1, minWidth: 96 },
  title: { flex: 3, minWidth: 144 },
  repo: { flex: 2, minWidth: 120 },
  user: { flex: 1, minWidth: 116 },
  step: { flex: 1, minWidth: 116 },
  level: { flex: 1, minWidth: 136 },
  sessions: { flex: 1, minWidth: 96 },
  pull: { flex: 1, minWidth: 120 },
};

/** Numbers by their value, words by the alphabet; a pull request there is none of comes first. */
function compare(a: unknown, b: unknown): number {
  if (typeof a === 'string') {
    return a.localeCompare(b as string);
  }
  return ((a as number | undefined) ?? -1) - ((b as number | undefined) ?? -1);
}

/**
 * Every item the person may see in one grid, the merged and closed ones too, searched, filtered
 * and sorted as the address says. A row opens the page of its item. The rows scroll; in a narrow
 * window a row is a block and the headings, which sort and filter, stand above the grid. With a
 * period in the address the page lists the items of it instead (period-items.ts).
 */
@Component({
  selector: 'app-items-page',
  imports: [AgGridAngular, HxEmptyState, HxPageHeader, ItemsHeading, PeriodItems, RepoFilter],
  providers: [{ provide: ItemsView, useExisting: forwardRef(() => ItemsPage) }],
  changeDetection: ChangeDetectionStrategy.OnPush,
  styleUrl: './items-page.css',
  host: { '[class.of-period]': '!!period()' },
  template: `
    @if (period(); as period) {
      <app-period-items [period]="period" />
    } @else {
      <hx-page-header title="Items" subtitle="What was delivered, and what is on its way?">
        <div hxPageActions class="page-actions">
          <app-repo-filter [repo]="filter.repo()" [repos]="filter.repos()" [reset]="{ page: null }" />
        </div>
      </hx-page-header>
      <p class="count" role="status">
        @if (rows().length === entries().length) {
          {{ number(rows().length) }} {{ rows().length === 1 ? 'item' : 'items' }}
        } @else {
          {{ number(rows().length) }} of {{ number(entries().length) }} items
        }
      </p>
      @if (!entries().length) {
        <hx-empty-state icon="pi pi-list" [title]="empty()" />
      } @else {
        @if (narrow()) {
          <div class="headings" role="group" aria-label="Sort and filter">
            @for (field of fields; track field) {
              <app-items-heading [field]="field" />
            }
          </div>
        }
        <ag-grid-angular
          aria-label="Items"
          [class.none]="!rows().length"
          [theme]="theme"
          [modules]="modules"
          [styleNonce]="nonce"
          [columnDefs]="columns"
          [defaultColDef]="defaults"
          [rowData]="rows()"
          [getRowId]="rowId"
          [headerHeight]="narrow() ? 0 : undefined"
          [suppressCellFocus]="true"
          [tabIndex]="-1"
          [suppressHeaderFocus]="true"
          [suppressNoRowsOverlay]="true"
          [suppressColumnVirtualisation]="true"
          [suppressDragLeaveHidesColumns]="true"
          [ensureDomOrder]="true"
          [animateRows]="false"
          (gridReady)="ready($event)"
          (rowClicked)="open($event)"
        />
        @if (!rows().length) {
          <hx-empty-state icon="pi pi-list" [title]="empty()" />
        }
      }
    }
  `,
})
export class ItemsPage extends ItemsView {
  private readonly store = inject(StateStore);
  private readonly me = inject(Me);
  private readonly router = inject(Router);
  private readonly route = inject(ActivatedRoute);
  protected readonly filter = injectRepoFilter();
  protected readonly number = number;
  protected readonly fields = sortFields;
  // Quartz names a light color scheme of its own, which would draw the focus rings and the
  // scrollbars of the browser light in the dark theme too.
  protected readonly theme = helixGridTheme.withParams({
    browserColorScheme: 'inherit',
    cellHorizontalPadding: 8,
  });
  private readonly host = inject<ElementRef<HTMLElement>>(ElementRef).nativeElement;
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

  private readonly query = toSignal(this.route.queryParamMap, {
    initialValue: this.route.snapshot.queryParamMap,
  });
  readonly choice = computed(() => readChoice(this.query()));
  /** With a period in the address, the items of it are listed instead of all. */
  protected readonly period = computed(() => readPeriod(this.query()));
  protected readonly entries = computed(() => (this.store.state()?.items ?? []).map(entry));
  protected readonly rows = computed(() =>
    fitting(this.entries(), this.filter.repo(), this.choice(), this.me.me()?.user),
  );
  protected readonly empty = computed(() => {
    if (!this.entries().length) {
      return 'There is no item you may see.';
    }
    if (this.choice().mine && !this.me.me()) {
      return 'Which items are yours is not read yet.';
    }
    return 'No item fits the search and the filters.';
  });

  private readonly offered = computed(() => {
    const { step, user } = this.choice();
    // What the address chose stays to be seen, also when no item has it.
    const of = (values: string[], chosen: string) =>
      [...new Set([...values, chosen])].filter(Boolean).sort();
    const offered = (all: string, values: string[], before: Option[] = []) => [
      { value: '', label: all },
      ...before,
      ...values.map((value) => ({ value, label: value })),
    ];
    return {
      step: offered(
        'All steps',
        of(
          this.entries().map((e) => e.step),
          step,
        ),
      ),
      user: offered(
        'All users',
        of(
          this.entries().map((e) => e.user),
          user,
        ),
        [{ value: own, label: 'Mine' }],
      ),
      priority: offered('All priorities', ['high', 'normal', 'low']),
    };
  });

  protected readonly narrow = signal(false);
  protected readonly defaults: ColDef<ItemEntry> = {
    cellRenderer: ItemsCell,
    headerComponent: ItemsGridHeader,
    resizable: true,
    sortable: true,
    autoHeight: true,
    autoHeaderHeight: true,
    // A renderer also shows what is not the value of its column.
    equals: () => false,
  };
  /**
   * The definitions never change, so widths and order stay: new ones would give each column its
   * `flex` and its place again. The width of the page only shows and hides columns.
   */
  protected readonly columns: ColDef<ItemEntry>[] = [
    ...sortFields.map((field) => ({
      colId: field,
      field,
      comparator: compare,
      ...widths[field],
    })),
    // Its heading is not shown: the headings stand above the grid.
    {
      colId: blockColumn,
      headerName: 'Item',
      headerComponent: null,
      autoHeaderHeight: false,
      flex: 1,
      initialHide: true,
      sortable: false,
    },
  ];
  protected readonly rowId = ({ data }: { data: ItemEntry }) => data.key;

  private readonly api = signal<GridApi<ItemEntry> | null>(null);
  /** The page an address names, to be scrolled to once. */
  private start = this.choice().page;
  /** What `write` collects for one navigation: a choice changes several things at once. */
  private pending: Params | null = null;

  constructor() {
    super();
    // Roles may have changed since another page read them.
    this.me.outdate();
    // Who the person is; a failed read is tried again with the next state.
    effect(() => {
      this.store.state();
      untracked(() => void this.me.read());
    });
    // A narrow window shows the block in place of the columns.
    effect(() => {
      const api = this.api();
      const narrow = this.narrow();
      if (!api || api.isDestroyed()) {
        return;
      }
      untracked(() => {
        api.setColumnsVisible([...sortFields], !narrow);
        api.setColumnsVisible([blockColumn], narrow);
      });
    });
    // The sorting of the address, and other rows are read from the first one on.
    effect(() => {
      const api = this.api();
      const { sort, order } = this.choice();
      if (!api || api.isDestroyed()) {
        return;
      }
      untracked(() => {
        api.applyColumnState({
          state: sort ? [{ colId: sort, sort: order === 1 ? 'asc' : 'desc' }] : [],
          defaultState: { sort: null },
        });
        if (api.getDisplayedRowCount()) {
          api.ensureIndexVisible(0, 'top');
        }
      });
    });

    const host = this.host;
    const destroyed = inject(DestroyRef);
    afterNextRender(() => {
      if (typeof ResizeObserver === 'undefined') {
        return;
      }
      const observer = new ResizeObserver(() => {
        // A page that is not laid out has no width.
        if (host.clientWidth) {
          this.narrow.set(host.clientWidth < narrowBelow);
        }
      });
      observer.observe(host);
      destroyed.onDestroy(() => observer.disconnect());
    });
  }

  protected ready(event: GridReadyEvent<ItemEntry>): void {
    this.api.set(event.api);
    // The browser lets Tab reach an element that only scrolls; the scrollbars of the grid are
    // such ones, and nothing of them shows the focus. The rows scroll with their links.
    for (const scroller of this.host.querySelectorAll('[class*="scroll-viewport"]')) {
      scroller.setAttribute('tabindex', '-1');
    }
    // After the sorting and the rows are in place.
    const first = (this.start - 1) * pageSize;
    this.start = 1;
    if (first) {
      setTimeout(() => {
        const count = event.api.isDestroyed() ? 0 : event.api.getDisplayedRowCount();
        if (count) {
          event.api.ensureIndexVisible(Math.min(first, count - 1), 'top');
        }
      });
    }
  }

  options(name: 'step' | 'user' | 'priority'): Option[] {
    return this.offered()[name];
  }

  selected(name: 'step' | 'user' | 'priority'): string {
    const choice = this.choice();
    return name === 'user' && choice.mine ? own : choice[name];
  }

  search(name: 'q' | 'number' | 'sessions' | 'pull', value: string): void {
    this.change({ [name]: value });
  }

  pickOption(name: string, value: string): void {
    if (name === 'user') {
      this.change(value === own ? { user: null, mine: 1 } : { user: value, mine: null });
    } else {
      this.change({ [name]: value });
    }
  }

  toggleSort(field: SortField): void {
    const { sort, order } = this.choice();
    if (sort !== field) {
      this.change({ sort: field, dir: null });
    } else if (order === 1) {
      this.change({ dir: 'desc' });
    } else {
      this.change({ sort: null, dir: null });
    }
  }

  moveColumn(field: SortField, by: 1 | -1): void {
    const api = this.api();
    const shown = api?.getAllDisplayedColumns().map((c) => c.getColId()) ?? [];
    const from = shown.indexOf(field);
    const to = from + by;
    // In a narrow window the column is not shown and has no place to leave.
    if (api && from >= 0 && to >= 0 && to < shown.length) {
      // The hidden column of a narrow window is the last one, behind every place here.
      const all = api.getColumnState().map((c) => c.colId);
      api.moveColumns([field], all.indexOf(shown[to]));
    }
  }

  widenColumn(field: SortField, by: number): void {
    const api = this.api();
    const column = api?.getColumn(field);
    if (column) {
      api!.setColumnWidths([{ key: field, newWidth: column.getActualWidth() + by }]);
    }
  }

  protected open({ data, event }: RowClickedEvent<ItemEntry>): void {
    // A link of the row, such as that of the pull request, goes its own way.
    if (data && !(event?.target as Element | null)?.closest('a')) {
      void this.router.navigate(itemPage(data.repo, data.number), { queryParamsHandling: 'preserve' });
    }
  }

  /** A change of the search, a filter or the sorting starts at the first row. */
  protected change(params: Params): void {
    this.write({ ...params, page: null });
  }

  private write(params: Params): void {
    if (!this.pending) {
      queueMicrotask(() => {
        const queryParams = Object.fromEntries(
          Object.entries(this.pending!).map(([name, value]) => [name, value || null]),
        );
        this.pending = null;
        // No entry in the history per key typed: back leaves the page.
        void this.router.navigate([], {
          relativeTo: this.route,
          queryParams,
          queryParamsHandling: 'merge',
          replaceUrl: true,
        });
      });
      this.pending = {};
    }
    Object.assign(this.pending, params);
  }
}
