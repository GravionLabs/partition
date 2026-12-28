import {
  ChangeDetectionStrategy,
  Component,
  computed,
  effect,
  forwardRef,
  inject,
  untracked,
} from '@angular/core';
import { toSignal } from '@angular/core/rxjs-interop';
import { ActivatedRoute, type Params, Router } from '@angular/router';
import { HxEmptyState, HxPageHeader } from '@gravionlabs/helix-ui';
import { Grid } from '../grid/grid';
import { type GridColumn, type GridSort, nextSort } from '../grid/grid-model';
import { Me } from '../data/me';
import { StateStore } from '../data/state.store';
import { number } from '../room/format';
import { injectRepoFilter } from '../room/page';
import { RepoFilter } from '../room/repo-filter';
import { itemPage } from '../room/view';
import { readChoice, type SortField, sortFields } from './choice';
import { ItemsFilter } from './items-filter';
import { ItemsValue } from './items-value';
import { headers, type Option, ItemsView } from './items-view';
import { entry, fitting, type ItemEntry } from './list';
import { readPeriod } from './period';
import { PeriodItems } from './period-items';

/** The rows one page had before the rows scrolled; an address may still name such a page. */
const pageSize = 50;

/** The choice "Mine" among the users. No user is named so: Postgres takes no NUL in a text. */
const own = '\0mine';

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

/**
 * Every item the person may see in one grid, the merged and closed ones too, searched, filtered
 * and sorted as the address says. A row opens the page of its item. The rows scroll within the grid
 * (grid/grid.ts). With a
 * period in the address the page lists the items of it instead (period-items.ts).
 */
@Component({
  selector: 'app-items-page',
  imports: [
    Grid,
    HxEmptyState,
    HxPageHeader,
    ItemsFilter,
    ItemsValue,
    PeriodItems,
    RepoFilter,
  ],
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
        <app-grid
          label="Items"
          [fill]="true"
          [columns]="columns"
          [rows]="rows()"
          [rowKey]="rowKey"
          [sort]="sort()"
          [start]="start"
          (sortChange)="toggleSort($event)"
          (picked)="open($event)"
        >
          <ng-template #cell let-row let-field="field">
            <app-items-value [row]="row" [field]="field" />
          </ng-template>
          <ng-template #filter let-field>
            <app-items-filter [field]="field" />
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

  protected readonly columns: GridColumn<ItemEntry>[] = sortFields.map((field) => ({
    field,
    header: headers[field],
    bare: field === 'number' || field === 'title',
    ...widths[field],
  }));
  protected readonly rowKey = (row: ItemEntry) => row.key;
  /** A new one with every choice, so that the rows are read from the first one on. */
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
