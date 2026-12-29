import { ChangeDetectionStrategy, Component, computed, inject } from '@angular/core';
import { toSignal } from '@angular/core/rxjs-interop';
import { ActivatedRoute, type Params, Router } from '@angular/router';
import { HxEmptyState, HxPageHeader, HxSelect, HxTag } from '@gravionlabs/helix-ui';
import { ranges } from '../dashboard/figures';
import { Api } from '../data/api';
import { injectPolled } from '../data/poll';
import type { ReadReport } from '../data/read';
import { Grid } from '../grid/grid';
import { type GridColumn, nextSort } from '../grid/grid-model';
import { FilterSelect } from '../room/filter-select';
import { number } from '../room/format';
import { injectRepoFilter } from '../room/page';
import { RepoFilter } from '../room/repo-filter';
import { exact, span } from '../room/time';
import { readEvery } from '../room/today';
import {
  compareVersions,
  defaultPeriod,
  ends,
  ofRepo,
  readTableChoice,
  releaseRows,
  type ReleaseRow,
  sortParams,
  tablePeriods,
} from './all-releases';
import { outcome } from './releases';

const columns: GridColumn<ReleaseRow>[] = [
  { field: 'repo', header: 'Repository', flex: 2, minWidth: 144 },
  { field: 'number', header: 'Number', flex: 1, minWidth: 96 },
  {
    field: 'version',
    header: 'Version',
    flex: 1,
    minWidth: 112,
    compare: compareVersions,
  },
  { field: 'outcome', header: 'Outcome', flex: 1, minWidth: 136 },
  { field: 'started', header: 'Started', flex: 1, minWidth: 128 },
  { field: 'ended', header: 'Ended', flex: 1, minWidth: 128 },
  { field: 'duration', header: 'Duration', flex: 1, minWidth: 104 },
];

/**
 * Every release that ended in a period, in one grid (grid/grid.ts). It reads the report of the
 * period; which releases are shown and in which order says all-releases.ts.
 */
@Component({
  selector: 'app-all-releases-page',
  imports: [FilterSelect, Grid, HxEmptyState, HxPageHeader, HxSelect, HxTag, RepoFilter],
  changeDetection: ChangeDetectionStrategy.OnPush,
  styles: `
    :host {
      display: flex;
      flex-direction: column;
      min-width: 0;
      /* The page is as high as the window leaves it; the rows scroll within the grid. */
      height: 100%;
      min-height: 0;
      overflow-wrap: anywhere;
    }
    :host > * {
      flex: none;
    }
    :host > app-grid.fill {
      flex: 1 0 auto;
    }
    :host > app-grid.none {
      flex: none;
    }
    .count {
      margin: 0 0 var(--h-space-2);
      color: var(--h-text-muted-color);
    }
    a {
      color: var(--h-primary-color);
      text-decoration: underline;
    }
  `,
  template: `
    <hx-page-header title="All releases">
      <div hxPageActions class="page-actions">
        <app-repo-filter [repo]="filter.repo()" [repos]="repos()" />
        <app-filter-select
          name="days"
          label="Period"
          [options]="periods"
          [value]="'' + choice().days"
          (picked)="period($event)"
        />
      </div>
    </hx-page-header>
    @if (failed()) {
      <p role="alert">The releases could not be read. They are asked for again every minute.</p>
    }
    @if (releases(); as releases) {
      @if (!releases.length) {
        <hx-empty-state icon="pi pi-tag" [title]="none()" />
      } @else {
        <p class="count" role="status">
          @if (rows().length === releases.length) {
            {{ number(rows().length) }}
            {{ rows().length === 1 ? 'release' : 'releases' }}
          } @else {
            {{ number(rows().length) }} of {{ number(releases.length) }} releases
          }
        </p>
        <app-grid
          label="All releases"
          [fill]="true"
          [columns]="columns"
          [rows]="rows()"
          [rowKey]="rowKey"
          [sort]="choice().sort"
          [choice]="choice()"
          (sortChange)="toggleSort($event)"
        >
          <ng-template #cell let-row let-field="field">
            @switch (field) {
              @case ('repo') {
                <span [attr.data-release]="row.key">{{ row.repo }}</span>
              }
              @case ('number') {
                {{ row.number }}
              }
              @case ('version') {
                @if (!row.version) {
                  No version
                } @else if (row.url) {
                  <a [href]="row.url" target="_blank" rel="noopener noreferrer">{{
                    row.version
                  }}</a>
                } @else {
                  {{ row.version }}
                }
              }
              @case ('outcome') {
                @let how = outcomeOf(row.step);
                <hx-tag [severity]="how.severity" [icon]="how.icon" [value]="how.value" />
              }
              @case ('started') {
                {{ exact(row.started) }}
              }
              @case ('ended') {
                {{ exact(row.ended) }}
              }
              @case ('duration') {
                {{ duration(row.duration) }}
              }
            }
          </ng-template>
          <ng-template #filter let-field>
            @if (field === 'outcome') {
              <hx-select
                size="small"
                inputId="filter-outcome"
                ariaLabel="Filter by outcome"
                optionLabel="label"
                optionValue="value"
                [options]="outcomes"
                [value]="choice().step"
                (valueChange)="write({ outcome: $any($event) || null })"
              />
            }
          </ng-template>
        </app-grid>
        @if (!rows().length) {
          <hx-empty-state icon="pi pi-tag" title="No release fits the filter." />
        }
      }
    } @else if (!failed()) {
      <p role="status">Reading the releases…</p>
    }
  `,
})
export class AllReleasesPage {
  private readonly api = inject(Api);
  private readonly router = inject(Router);
  private readonly route = inject(ActivatedRoute);
  private readonly query = toSignal(this.route.queryParamMap, {
    initialValue: this.route.snapshot.queryParamMap,
  });
  protected readonly filter = injectRepoFilter();
  protected readonly number = number;
  protected readonly exact = exact;
  protected readonly outcomeOf = outcome;
  protected readonly columns = columns;
  protected readonly periods = tablePeriods.map((days) => ({
    value: String(days),
    label: `Last ${number(days)} days`,
  }));
  protected readonly outcomes = [
    { value: '', label: 'All outcomes' },
    ...ends.map((step) => ({ value: step, label: outcome(step).value })),
  ];
  protected readonly choice = computed(() => readTableChoice(this.query()));
  private readonly days = computed(() => this.choice().days);

  // Of every repository, so that the filter offers each one that has a release.
  private readonly report = injectPolled<ReadReport>(readEvery, () => {
    const days = this.days();
    const query = new URLSearchParams(ranges(Date.now(), days).current).toString();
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
  /** A dispatcher of an older version sends none. */
  private readonly all = computed(() => {
    const report = this.report.value();
    return report ? (report.releases ?? []) : null;
  });
  /** Those of the period and the repository; null before the first read. */
  protected readonly releases = computed(() => {
    const all = this.all();
    return all && ofRepo(all, this.filter.repo());
  });
  protected readonly rows = computed(() => releaseRows(this.all() ?? [], this.choice()));
  protected readonly repos = computed(() =>
    [...new Set([...this.filter.repos(), ...(this.all() ?? []).map((r) => r.repo)])].sort(),
  );
  protected readonly none = computed(() => {
    const repo = this.filter.repo();
    return `No release${repo ? ` of ${repo}` : ''} ended in these ${number(this.days())} days.`;
  });

  protected readonly rowKey = (row: ReleaseRow) => row.key;
  protected readonly duration = (seconds: number) => span(0, seconds * 1000);

  protected period(days: string): void {
    this.write({ days: days === String(defaultPeriod) ? null : days });
  }

  /** Ascending and descending in turn: a table of releases is always in some order. */
  protected toggleSort(field: string): void {
    this.write(sortParams(nextSort(this.choice().sort, field) ?? { field, dir: 'asc' }));
  }

  protected write(queryParams: Params): void {
    void this.router.navigate([], {
      relativeTo: this.route,
      queryParams,
      queryParamsHandling: 'merge',
    });
  }
}
