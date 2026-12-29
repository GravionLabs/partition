import { ChangeDetectionStrategy, Component, computed, inject, input } from '@angular/core';
import { toSignal } from '@angular/core/rxjs-interop';
import { ActivatedRoute, type Params, Router, RouterLink } from '@angular/router';
import { HxEmptyState, HxPageHeader } from '@gravionlabs/helix-ui';
import { Api } from '../data/api';
import { injectPolled } from '../data/poll';
import type { ReadReport, ReadReportItem } from '../data/read';
import { StateStore } from '../data/state.store';
import { Grid } from '../grid/grid';
import { type GridColumn, type GridSort, nextSort } from '../grid/grid-model';
import { dollars, number } from '../room/format';
import { injectRepoFilter } from '../room/page';
import { RepoFilter } from '../room/repo-filter';
import { date, span } from '../room/time';
import { timeNames } from '../room/times';
import { readEvery } from '../room/today';
import { itemPage } from '../room/view';
import { counted, dayRange, type Outcome, type Period } from './period';

/** The rows one page had before the rows scrolled; an address may still name such a page. */
const pageSize = 50;

interface Row {
  key: string;
  repo: string;
  number: number;
  /** Null without one: it sorts last. */
  title: string | null;
  outcome: string;
  /** What else happened to the item in the period. */
  marks: string[];
  lead: number | null;
  sessions: number;
  cost: number | null;
  unpriced: number;
  rounds: number;
}

const titles: Record<Outcome, string> = {
  '': 'All items',
  merged: 'Merged',
  merged_by_hand: 'Merged by hand',
  handed_over: 'Handed over',
  reverted: 'Merge taken back',
  conflicts: 'With a conflict',
  lease_losses: 'With a lost lease',
};

const columns: GridColumn<Row>[] = [
  { field: 'number', header: 'Number', flex: 1, minWidth: 96, bare: true },
  { field: 'title', header: 'Title', flex: 3, minWidth: 144, bare: true },
  { field: 'repo', header: 'Repository', flex: 2, minWidth: 120 },
  { field: 'outcome', header: 'Outcome', flex: 2, minWidth: 128 },
  { field: 'lead', header: timeNames.lead, flex: 1, minWidth: 96 },
  { field: 'sessions', header: 'Sessions', flex: 1, minWidth: 96 },
  { field: 'cost', header: 'Known cost', flex: 1, minWidth: 112 },
  { field: 'rounds', header: 'Review rounds', flex: 1, minWidth: 104 },
];

const times = (n: number, one: string, many: string) => `${number(n)} ${n === 1 ? one : many}`;

function row(item: ReadReportItem, title: string): Row {
  const marks = [
    item.reverted ? 'Merge taken back' : '',
    item.handed_over_at.length ? times(item.handed_over_at.length, 'handover', 'handovers') : '',
    item.conflicts ? times(item.conflicts, 'conflict', 'conflicts') : '',
    item.lease_losses ? times(item.lease_losses, 'lost lease', 'lost leases') : '',
  ].filter(Boolean);
  return {
    key: `${item.repo}#${item.number}`,
    repo: item.repo,
    number: item.number,
    title: title || null,
    outcome: item.outcome,
    marks,
    lead: item.lead_seconds,
    sessions: Object.values(item.sessions).reduce((sum, n) => sum + n, 0),
    cost: item.cost_usd,
    unpriced: item.sessions_without_cost,
    rounds: item.review_rounds,
  };
}

const startRow = (page: number) =>
  Number.isInteger(page) && page > 0 ? (page - 1) * pageSize : 0;

/**
 * The items of a period, those a count of the dashboard counted: the report of the period, so the
 * list shows what was counted. A row opens the page of its item. The rows scroll within the grid
 * (grid/grid.ts), and the sorting is that of the address.
 */
@Component({
  selector: 'app-period-items',
  imports: [Grid, HxEmptyState, HxPageHeader, RepoFilter, RouterLink],
  changeDetection: ChangeDetectionStrategy.OnPush,
  styleUrl: './period-items.css',
  template: `
    <hx-page-header title="Items of the period" [subtitle]="subtitle()">
      <div hxPageActions class="page-actions">
        <app-repo-filter [repo]="filter.repo()" [repos]="filter.repos()" [reset]="{ page: null }" />
      </div>
    </hx-page-header>
    <p class="count">
      <a routerLink="/items" [queryParams]="all()" queryParamsHandling="replace">All items</a>
    </p>
    @if (failed()) {
      <p role="alert">The items could not be read. They are asked for again every minute.</p>
    }
    @if (rows(); as rows) {
      <p class="count" role="status">
        {{ number(rows.length) }} {{ rows.length === 1 ? 'item' : 'items' }}
      </p>
      @if (!rows.length) {
        <hx-empty-state icon="pi pi-list" title="No item of the period fits." />
      } @else {
        <app-grid
          label="Items of the period"
          [fill]="true"
          [columns]="columns"
          [rows]="rows"
          [rowKey]="rowKey"
          [sort]="sort()"
          [choice]="choice()"
          [start]="start"
          (sortChange)="toggleSort($event)"
          (picked)="open($event)"
        >
          <ng-template #cell let-row let-field="field">
            @switch (field) {
              @case ('number') {
                <span class="number" [attr.data-item]="row.key">#{{ row.number }}</span>
              }
              @case ('title') {
                <a class="title" [routerLink]="page(row)" queryParamsHandling="preserve">{{
                  row.title ?? 'No title'
                }}</a>
              }
              @case ('repo') {
                {{ row.repo }}
              }
              @case ('outcome') {
                {{ row.outcome }}
                @if (row.marks.length) {
                  <span class="note">{{ row.marks.join(', ') }}</span>
                }
              }
              @case ('lead') {
                {{ row.lead === null ? 'None' : lead(row.lead) }}
              }
              @case ('sessions') {
                {{ number(row.sessions) }}
              }
              @case ('cost') {
                {{ row.cost === null ? 'missing' : dollars(row.cost) }}
                @if (row.unpriced) {
                  <span class="note">{{ number(row.unpriced) }} without a cost</span>
                }
              }
              @case ('rounds') {
                {{ number(row.rounds) }}
              }
            }
          </ng-template>
        </app-grid>
      }
    } @else if (!failed()) {
      <p role="status">Reading the items…</p>
    }
  `,
})
export class PeriodItems {
  readonly period = input.required<Period>();

  private readonly api = inject(Api);
  private readonly store = inject(StateStore);
  private readonly router = inject(Router);
  private readonly route = inject(ActivatedRoute);
  private readonly query = toSignal(this.route.queryParamMap, {
    initialValue: this.route.snapshot.queryParamMap,
  });
  protected readonly filter = injectRepoFilter();
  protected readonly number = number;
  protected readonly dollars = dollars;

  private readonly report = injectPolled<ReadReport>(readEvery, () => {
    const { since, until } = this.period();
    const repo = this.filter.repo();
    const query = new URLSearchParams({ since, until, ...(repo && { repo }) }).toString();
    return {
      key: query,
      read: async (signal) => {
        const response = await this.api.get(`/v1/report?${query}`, signal);
        if (!response.ok) {
          throw new Error(`report: ${response.status}`);
        }
        return (await response.json()) as ReadReport;
      },
    };
  });
  protected readonly failed = this.report.failed;
  protected readonly rows = computed(() => {
    const report = this.report.value();
    if (!report) {
      return null;
    }
    const { outcome, day } = this.period();
    const names = new Map(
      (this.store.state()?.items ?? []).map((i) => [`${i.repo}#${i.number}`, i.title ?? '']),
    );
    return counted(report.items, outcome, day).map((i) =>
      row(i, names.get(`${i.repo}#${i.number}`) ?? ''),
    );
  });
  protected readonly subtitle = computed(() => {
    const { since, until, outcome, day } = this.period();
    const range = day ? dayRange(day) : { since, until };
    const from = date(Date.parse(range.since));
    // `until` is the first moment after the period.
    const to = date(Date.parse(range.until) - 1);
    return `${titles[outcome]}, ${from === to ? from : `${from} to ${to}`}`;
  });
  protected readonly all = computed<Params>(() =>
    this.filter.repo() ? { repo: this.filter.repo() } : {},
  );

  protected readonly columns = columns;
  protected readonly rowKey = (row: Row) => row.key;
  protected readonly sort = computed<GridSort | null>(() => {
    const field = this.query().get('sort');
    return columns.some((c) => c.field === field)
      ? { field: field!, dir: this.query().get('dir') === 'desc' ? 'desc' : 'asc' }
      : null;
  });
  /** With another sorting or repository the rows are read from the first one on. */
  protected readonly choice = computed(
    () => `${this.filter.repo()} ${this.sort()?.field} ${this.sort()?.dir}`,
  );
  /** The first row of the page an old address names, to be scrolled to once. */
  protected readonly start = startRow(Number(this.route.snapshot.queryParamMap.get('page')));

  protected lead(seconds: number): string {
    return span(0, seconds * 1000);
  }

  protected page(row: Row): string[] {
    return itemPage(row.repo, row.number);
  }

  protected open(row: Row): void {
    void this.router.navigate(this.page(row));
  }

  protected toggleSort(field: string): void {
    const next = nextSort(this.sort(), field);
    void this.router.navigate([], {
      relativeTo: this.route,
      queryParams: {
        sort: next?.field ?? null,
        dir: next?.dir === 'desc' ? 'desc' : null,
        page: null,
      },
      queryParamsHandling: 'merge',
      replaceUrl: true,
    });
  }
}
