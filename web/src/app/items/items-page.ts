import {
  ChangeDetectionStrategy,
  Component,
  computed,
  effect,
  forwardRef,
  inject,
  signal,
  untracked,
} from '@angular/core';
import { toSignal } from '@angular/core/rxjs-interop';
import { ActivatedRoute, type Params, Router } from '@angular/router';
import { HxButton, HxEmptyState, HxInput, HxPageHeader } from '@gravionlabs/helix-ui';
import { Grid } from '../grid/grid';
import {
  type Filtered,
  type GridColumn,
  type GridSort,
  nextSort,
} from '../grid/grid-model';
import { Api } from '../data/api';
import { Me } from '../data/me';
import { injectPolled } from '../data/poll';
import type { ReadItemFigures } from '../data/read-item-figures';
import { StateStore } from '../data/state.store';
import { number } from '../room/format';
import { injectRepoFilter } from '../room/page';
import { RepoFilter } from '../room/repo-filter';
import { readEvery } from '../room/today';
import { itemPage } from '../room/view';
import {
  type ConditionField,
  conditionFields,
  readChoice,
  type SortField,
  sortFields,
} from './choice';
import { figureFields, keepColumns, optionalFields, storedColumns } from './columns';
import { ItemsColumns } from './items-columns';
import {
  type Model,
  modelOf,
  rawOf,
} from './filters';
import { filterOf } from './column-filters';
import { ItemsValue } from './items-value';
import { headers, type Option, ItemsView, type Selection } from './items-view';
import { entry, fitting, type ItemEntry } from './list';
import { readPeriod } from './period';
import { PeriodItems } from './period-items';

/** The rows one page had before the rows scrolled; an address may still name such a page. */
const pageSize = 50;

/** The choice "Mine" among the users. No user is named so: Postgres takes no NUL in a text. */
const own = '\0mine';

/**
 * The widths of the columns as they start: a share of the rest, and the least. Those shown at first
 * fit a window of 1280 px without scrolling sideways.
 */
const widths: Record<SortField, { flex: number; minWidth: number }> = {
  number: { flex: 1, minWidth: 88 },
  title: { flex: 3, minWidth: 136 },
  repo: { flex: 2, minWidth: 112 },
  user: { flex: 1, minWidth: 104 },
  step: { flex: 1, minWidth: 104 },
  level: { flex: 1, minWidth: 120 },
  sessions: { flex: 1, minWidth: 96 },
  pull: { flex: 1, minWidth: 100 },
  started: { flex: 1, minWidth: 104 },
  finished: { flex: 1, minWidth: 104 },
  wait: { flex: 1, minWidth: 104 },
  worked: { flex: 1, minWidth: 112 },
  later: { flex: 1, minWidth: 112 },
  rounds: { flex: 1, minWidth: 112 },
  cost: { flex: 1, minWidth: 112 },
};

/** The parameters of the address that filter a column. */
const filters: Partial<Record<SortField, string[]>> = {
  ...Object.fromEntries(conditionFields.map((field) => [field, [field]])),
  step: ['step'],
  user: ['user', 'mine'],
  level: ['priority'],
};

/**
 * Every item the person may see in one grid, the merged and closed ones too, searched, filtered
 * and sorted as the address says, with the columns the person chose (columns.ts). A row opens the
 * page of its item. The rows scroll within the grid (grid/grid.ts). With a period in the address
 * the page lists the items of it instead (period-items.ts).
 */
@Component({
  selector: 'app-items-page',
  imports: [
    Grid,
    HxButton,
    HxEmptyState,
    HxInput,
    HxPageHeader,
    ItemsColumns,
    ItemsValue,
    PeriodItems,
    RepoFilter,
  ],
  providers: [{ provide: ItemsView, useExisting: forwardRef(() => ItemsPage) }],
  changeDetection: ChangeDetectionStrategy.OnPush,
  styleUrl: './items-page.css',
  template: `
    @if (period(); as period) {
      <app-period-items [period]="period" />
    } @else {
      <hx-page-header title="Items" subtitle="What was delivered, and what is on its way?">
        <div hxPageActions class="page-actions">
          <!-- Without the column of the repository its filter is here, as on the other pages. -->
          @if (hidden().includes('repo')) {
            <app-repo-filter
              [repo]="filter.repo()"
              [repos]="filter.repos()"
              [reset]="{ page: null }"
            />
          }
          <app-items-columns [shown]="shown()" (picked)="showColumns($event)" />
        </div>
      </hx-page-header>
      <div class="tools">
        <div class="searching">
          <input
            hx-input
            size="small"
            id="search"
            type="text"
            role="searchbox"
            placeholder="Search all columns"
            aria-label="Search all columns"
            [value]="choice().q"
            (input)="search($any($event.target).value)"
          />
          @if (choice().q) {
            <button
              hx-button
              type="button"
              variant="text"
              severity="secondary"
              size="small"
              aria-label="Clear the search"
              (click)="clearSearch()"
            >
              <span class="pi pi-times" aria-hidden="true"></span>
            </button>
          }
        </div>
        <button
          hx-button
          type="button"
          variant="outlined"
          severity="secondary"
          size="small"
          data-clear
          (click)="clearFilters()"
        >
          Clear filters
        </button>
      </div>
      <p class="count" role="status">
        @if (rows().length === entries().length) {
          {{ number(rows().length) }} {{ rows().length === 1 ? 'item' : 'items' }}
        } @else {
          {{ number(rows().length) }} of {{ number(entries().length) }} items
        }
      </p>
      @if (figuresMissing()) {
        @if (figures.failed()) {
          <p class="count" role="alert">
            The figures could not be read. They are asked for again every minute.
          </p>
        } @else {
          <p class="count">Reading the figures…</p>
        }
      }
      @if (!entries().length) {
        <hx-empty-state icon="pi pi-list" [title]="empty()" />
      } @else {
        <app-grid
          label="Items"
          [fill]="true"
          [columns]="columns"
          [hidden]="hidden()"
          [rows]="rows()"
          [rowKey]="rowKey"
          [sort]="sort()"
          [choice]="choice()"
          [filterModel]="models()"
          [filtered]="filtered()"
          (filterChange)="filterBy($event)"
          [start]="start"
          (sortChange)="toggleSort($event)"
          (picked)="open($event)"
        >
          <ng-template #cell let-row let-field="field">
            <app-items-value [row]="row" [field]="field" />
          </ng-template>
        </app-grid>
        @if (!rows().length) {
          <hx-empty-state icon="pi pi-list" [title]="empty()" />
        }
      }
    }
  `,
})
export class ItemsPage extends ItemsView {
  private readonly store = inject(StateStore);
  private readonly api = inject(Api);
  private readonly me = inject(Me);
  private readonly router = inject(Router);
  private readonly route = inject(ActivatedRoute);
  protected readonly filter = injectRepoFilter();
  protected readonly number = number;
  private readonly query = toSignal(this.route.queryParamMap, {
    initialValue: this.route.snapshot.queryParamMap,
  });
  readonly choice = computed(() => readChoice(this.query()));
  /** With a period in the address, the items of it are listed instead of all. */
  protected readonly period = computed(() => readPeriod(this.query()));
  private readonly chosen = signal(storedColumns());
  /**
   * The columns that can be hidden and are shown: the chosen ones, and those the address filters
   * or sorts by, so that nothing narrows the list unseen.
   */
  protected readonly shown = computed(() => {
    const choice = this.choice();
    const used = (field: SortField) =>
      choice.sort === field ||
      (filters[field] ?? []).some(
        (name) => !!(choice.conditions[name as ConditionField] ?? choice[name as keyof typeof choice]),
      );
    return optionalFields.filter((field) => this.chosen().includes(field) || used(field));
  });
  protected readonly hidden = computed(() =>
    optionalFields.filter((field) => !this.shown().includes(field)),
  );
  private readonly wanted = computed(
    () => !this.period() && this.shown().some((field) => figureFields.includes(field)),
  );
  protected readonly figures = injectPolled<ReadItemFigures | null>(readEvery, () => {
    const wanted = this.wanted();
    return {
      key: String(wanted),
      read: async (signal) => {
        if (!wanted) {
          return null;
        }
        const response = await this.api.get('/v1/item-figures', signal);
        if (!response.ok) {
          throw new Error(`item figures: ${response.status}`);
        }
        return (await response.json()) as ReadItemFigures;
      },
    };
  });
  protected readonly figuresMissing = computed(() => this.wanted() && !this.figures.value());
  protected readonly entries = computed(() => {
    const figures = new Map(
      (this.figures.value()?.items ?? []).map((f) => [`${f.repo}#${f.number}`, f]),
    );
    return (this.store.state()?.items ?? []).map((item) =>
      entry(item, figures.get(`${item.repo}#${item.number}`)),
    );
  });
  protected readonly rows = computed(() =>
    fitting(
      this.entries(),
      this.filter.repo(),
      this.choice(),
      this.me.me()?.user,
      this.searched(),
    ),
  );
  /** The title is always shown, and a hidden column is not searched. */
  private readonly searched = computed<SortField[]>(() => ['title', ...this.shown()]);
  protected readonly models = computed(() => {
    const { conditions } = this.choice();
    return Object.fromEntries(
      conditionFields.flatMap((field) => {
        const model = modelOf(field, conditions[field]);
        return model ? [[field, model]] : [];
      }),
    );
  });
  protected readonly filtered = computed(() => {
    const repo = this.filter.repo();
    const choice = this.choice();
    return [
      ...conditionFields.filter((field) => !!choice.conditions[field]),
      ...(repo ? ['repo'] : []),
      ...(choice.step ? ['step'] : []),
      ...(choice.user || choice.mine ? ['user'] : []),
      ...(choice.priority ? ['level'] : []),
    ];
  });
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
      repo: offered('All repositories', this.filter.repos()),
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

  protected readonly columns: GridColumn<ItemEntry>[] = sortFields.map((field) => ({
    field,
    header: headers[field],
    bare: field === 'number' || field === 'title',
    ...widths[field],
    filter: filterOf(field),
  }));
  protected readonly rowKey = (row: ItemEntry) => row.key;
  protected readonly sort = computed<GridSort | null>(() => {
    const { sort, order } = this.choice();
    return sort ? { field: sort, dir: order === 1 ? 'asc' : 'desc' } : null;
  });
  /** The first row of the page an old address names, to be scrolled to once. */
  protected readonly start = (this.choice().page - 1) * pageSize;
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
  }

  options(name: Selection): Option[] {
    return this.offered()[name];
  }

  selected(name: Selection): string {
    if (name === 'repo') {
      return this.filter.repo();
    }
    const choice = this.choice();
    return name === 'user' && choice.mine ? own : choice[name];
  }

  pickOption(name: Selection, value: string): void {
    if (name === 'user') {
      this.change(value === own ? { user: null, mine: 1 } : { user: value, mine: null });
    } else {
      this.change({ [name]: value });
    }
  }

  protected search(q: string): void {
    this.change({ q });
  }

  protected clearSearch(): void {
    this.change({ q: null });
    document.getElementById('search')?.focus();
  }

  protected clearFilters(): void {
    const names = ['q', 'repo', ...Object.values(filters).flat()];
    this.change(Object.fromEntries(names.map((name) => [name, null])));
  }

  protected filterBy({ field, model }: Filtered): void {
    const name = field as ConditionField;
    if (conditionFields.includes(name)) {
      this.change({ [name]: rawOf(name, model as Model | null) });
    }
  }

  /** A hidden column takes its filter and the sorting by it with it. */
  protected showColumns(next: SortField[]): void {
    const gone = this.shown().filter((field) => !next.includes(field));
    this.chosen.set(next);
    keepColumns(next);
    const cleared = gone.flatMap((field) => filters[field] ?? []);
    const { sort } = this.choice();
    if (gone.some((field) => field === sort)) {
      cleared.push('sort', 'dir');
    }
    if (cleared.length) {
      this.change(Object.fromEntries(cleared.map((name) => [name, null])));
    }
  }

  protected toggleSort(field: string): void {
    const next = nextSort(this.sort(), field);
    this.change({ sort: next?.field ?? null, dir: next?.dir === 'desc' ? 'desc' : null });
  }

  protected open(row: ItemEntry): void {
    void this.router.navigate(itemPage(row.repo, row.number), { queryParamsHandling: 'preserve' });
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
