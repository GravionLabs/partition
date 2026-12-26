import { ChangeDetectionStrategy, Component, computed, inject, input } from '@angular/core';
import { toSignal } from '@angular/core/rxjs-interop';
import { ActivatedRoute, type Params, Router, RouterLink } from '@angular/router';
import {
  HxCell,
  type HxColumn,
  HxDataTable,
  HxEmptyState,
  HxPageHeader,
  type HxSortFunction,
} from '@gravionlabs/helix-ui';
import { Api } from '../data/api';
import { injectPolled } from '../data/poll';
import type { ReadReport, ReadReportItem } from '../data/read';
import { StateStore } from '../data/state.store';
import { dollars, number, pageRange } from '../room/format';
import { injectRepoFilter } from '../room/page';
import { RepoFilter } from '../room/repo-filter';
import { date, span } from '../room/time';
import { timeNames } from '../room/times';
import { readEvery } from '../room/today';
import { itemPage } from '../room/view';
import { counted, dayRange, type Outcome, type Period } from './period';

/** The rows of one page of the table. */
const size = 50;

interface Row {
  key: string;
  repo: string;
  number: number;
  title: string;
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
    title,
    outcome: item.outcome,
    marks,
    lead: item.lead_seconds,
    sessions: Object.values(item.sessions).reduce((sum, n) => sum + n, 0),
    cost: item.cost_usd,
    unpriced: item.sessions_without_cost,
    rounds: item.review_rounds,
  };
}

/**
 * The items of a period, those a count of the dashboard counted: the report of the period, so the
 * list shows what was counted. A row opens the page of its item.
 */
@Component({
  selector: 'app-period-items',
  imports: [HxCell, HxDataTable, HxEmptyState, HxPageHeader, RepoFilter, RouterLink],
  changeDetection: ChangeDetectionStrategy.OnPush,
  styleUrl: './items-table.css',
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
        <hx-data-table
          ariaLabel="Items of the period"
          size="small"
          dataKey="key"
          scrollHeight="100%"
          [columns]="columns"
          [value]="rows"
          [sortFunction]="sorting"
          [sortField]="sort()"
          [sortOrder]="order()"
          (sortFieldChange)="change({ sort: $event, page: null })"
          (sortOrderChange)="change({ dir: $event === -1 ? 'desc' : null, page: null })"
          paginator
          [showCurrentPageReport]="false"
          [rows]="size"
          [first]="first()"
          (firstChange)="change({ page: $event ? $event / size + 1 : null })"
          selectionMode="single"
          (selectionChange)="open($event)"
        >
          <ng-template hxCell="number" let-row>
            <span class="number" [attr.data-item]="row.key">#{{ row.number }}</span>
          </ng-template>
          <ng-template hxCell="title" let-row>
            <a class="title" [routerLink]="page(row)" queryParamsHandling="preserve">{{
              row.title || 'No title'
            }}</a>
          </ng-template>
          <ng-template hxCell="repo" let-row>
            <span class="label">Repository</span>{{ row.repo }}
          </ng-template>
          <ng-template hxCell="outcome" let-row>
            <span class="label">Outcome</span>{{ row.outcome }}
            @if (row.marks.length) {
              <span class="note">{{ row.marks.join(', ') }}</span>
            }
          </ng-template>
          <ng-template hxCell="lead" let-row>
            <span class="label">{{ leadName }}</span>{{ row.lead === null ? 'None' : lead(row.lead) }}
          </ng-template>
          <ng-template hxCell="sessions" let-row>
            <span class="label">Sessions</span>{{ number(row.sessions) }}
          </ng-template>
          <ng-template hxCell="cost" let-row>
            <span class="label">Known cost</span>{{ row.cost === null ? 'missing' : dollars(row.cost) }}
            @if (row.unpriced) {
              <span class="note">{{ number(row.unpriced) }} without a cost</span>
            }
          </ng-template>
          <ng-template hxCell="rounds" let-row>
            <span class="label">Review rounds</span>{{ number(row.rounds) }}
          </ng-template>
        </hx-data-table>
        <p class="range" aria-live="polite">{{ pageRange(first(), size, rows.length) }}</p>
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
  protected readonly pageRange = pageRange;
  protected readonly dollars = dollars;
  protected readonly size = size;
  protected readonly leadName = timeNames.lead;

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

  protected readonly columns: HxColumn[] = [
    { field: 'number', header: 'Number', sortable: true },
    { field: 'title', header: 'Title', sortable: true },
    { field: 'repo', header: 'Repository', sortable: true },
    { field: 'outcome', header: 'Outcome', sortable: true },
    { field: 'lead', header: timeNames.lead, sortable: true },
    { field: 'sessions', header: 'Sessions', sortable: true },
    { field: 'cost', header: 'Known cost', sortable: true },
    { field: 'rounds', header: 'Review rounds', sortable: true },
  ];

  protected readonly sort = computed(() => {
    const sort = this.query().get('sort');
    return this.columns.some((c) => c.field === sort) ? sort : null;
  });
  protected readonly order = computed(() => (this.query().get('dir') === 'desc' ? -1 : 1));
  protected readonly first = computed(() => {
    const pages = Math.max(1, Math.ceil((this.rows()?.length ?? 0) / size));
    const page = Number(this.query().get('page'));
    return (Math.min(Number.isInteger(page) && page > 0 ? page : 1, pages) - 1) * size;
  });

  /** A figure without data comes last, whichever way. */
  protected readonly sorting: HxSortFunction = (rows, meta) =>
    [...(rows as Row[])].sort((a, b) => {
      for (const { field, order } of meta) {
        const x = a[field as keyof Row] as number | string | null;
        const y = b[field as keyof Row] as number | string | null;
        const by =
          x === null || y === null
            ? Number(x === null) - Number(y === null)
            : order * (typeof x === 'string' ? x.localeCompare(y as string) : x - (y as number));
        if (by) {
          return by;
        }
      }
      return 0;
    });

  protected lead(seconds: number): string {
    return span(0, seconds * 1000);
  }

  protected page(row: Row): string[] {
    return itemPage(row.repo, row.number);
  }

  protected open(row: unknown): void {
    if (row) {
      void this.router.navigate(this.page(row as Row));
    }
  }

  private pending: Params | null = null;

  /** The table changes several things at once: one navigation takes them all. */
  protected change(params: Params): void {
    if (!this.pending) {
      this.pending = {};
      queueMicrotask(() => {
        const queryParams = this.pending!;
        this.pending = null;
        void this.router.navigate([], {
          relativeTo: this.route,
          queryParams,
          queryParamsHandling: 'merge',
          replaceUrl: true,
        });
      });
    }
    Object.assign(this.pending, params);
  }
}
