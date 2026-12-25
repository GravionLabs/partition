import { ChangeDetectionStrategy, Component, computed, inject, input, signal } from '@angular/core';
import { Router, RouterLink } from '@angular/router';
import type { ReadReportItem, ReadTrends } from '../data/read';
import { counted, type Outcome, periodParams, type Range } from '../items/period';
import { dollars, number } from '../room/format';
import { span } from '../room/time';
import { splits, timeNames } from '../room/times';

type Row = ReadTrends['repos'][number];

interface Column {
  title: string;
  value: (row: Row) => number | string | null;
  text: (row: Row) => string;
  /** The items the figure counts, when it has a set of them. */
  outcome?: Outcome;
}

const count = (title: string, value: (row: Row) => number, outcome: Outcome): Column => ({
  title,
  value,
  text: (row) => number(value(row)),
  outcome,
});

/** A time, and where `slow` picks one its 85th percentile; sorted by the first. */
const duration = (
  title: string,
  pick: (row: Row) => number | null | undefined,
  slow?: (row: Row) => number | null | undefined,
): Column => ({
  title,
  value: (row) => pick(row) ?? null,
  text: (row) => {
    const seconds = pick(row) ?? null;
    if (seconds === null) {
      return 'missing';
    }
    const high = slow?.(row) ?? null;
    const text = span(0, seconds * 1000);
    return high === null ? text : `${text} (85th percentile ${span(0, high * 1000)})`;
  },
});

const columns: Column[] = [
  { title: 'Repository', value: (r) => r.repo, text: (r) => r.repo },
  count('Merged', (r) => r.merged, 'merged'),
  count('Merged by hand', (r) => r.merged_by_hand, 'merged_by_hand'),
  count('Handed over', (r) => r.handovers, 'handed_over'),
  duration(
    timeNames.lead,
    (r) => r.median_lead_seconds,
    (r) => r.p85_lead_seconds,
  ),
  duration(
    timeNames.wait,
    (r) => r.median_waited_for_start_seconds,
    (r) => r.p85_waited_for_start_seconds,
  ),
  duration(
    timeNames.delivery,
    (r) => r.median_start_to_merged_seconds,
    (r) => r.p85_start_to_merged_seconds,
  ),
  {
    title: 'Known cost',
    value: (r) => r.cost.usd,
    text: (r) => (r.cost.usd === null ? 'missing' : dollars(r.cost.usd)),
  },
  duration('Working', (r) => r.working_seconds),
  duration('Waiting', (r) => r.waiting_seconds),
];

/** The figures of the period per repository; a row sets the filter, a count lists its items. */
@Component({
  selector: 'app-repo-table',
  imports: [RouterLink],
  changeDetection: ChangeDetectionStrategy.OnPush,
  styles: `
    :host {
      display: block;
      min-width: 0;
    }
    .scroll {
      overflow-x: auto;
    }
    table {
      width: 100%;
      border-collapse: collapse;
    }
    th,
    td {
      padding: 0.25rem 0.5rem;
      text-align: right;
      border-bottom: 1px solid var(--h-content-border-color);
    }
    th:first-child {
      text-align: left;
    }
    button {
      min-height: 2rem;
      padding: 0;
      font: inherit;
      color: inherit;
      text-align: inherit;
      background: transparent;
      border: 0;
      cursor: pointer;
    }
    tbody tr {
      cursor: pointer;
    }
    a {
      color: var(--h-primary-color);
      text-decoration: underline;
    }
    tbody button {
      text-decoration: underline;
      overflow-wrap: anywhere;
    }
    /* Narrow, every row is a block and names its figures itself. */
    @media (max-width: 48rem) {
      table,
      thead,
      tbody,
      tr,
      th,
      td {
        display: block;
      }
      thead tr {
        display: flex;
        flex-wrap: wrap;
        gap: 0 1rem;
      }
      thead th {
        border: 0;
        padding-inline: 0;
      }
      td {
        display: flex;
        justify-content: space-between;
        gap: 1rem;
        border: 0;
      }
      td::before {
        content: attr(data-title);
        text-align: left;
      }
      tbody tr {
        border-bottom: 1px solid var(--h-content-border-color);
        padding-block: 0.5rem;
      }
    }
  `,
  template: `
    <div class="scroll">
      <table aria-label="Figures per repository">
        <thead>
          <tr>
            @for (column of columns(); track column.title) {
              <th
                scope="col"
                [attr.aria-sort]="order().column === column.title ? order().direction : null"
              >
                <button type="button" (click)="sort(column.title)">
                  {{ column.title }}
                  @if (order().column === column.title) {
                    <span aria-hidden="true">{{
                      order().direction === 'ascending' ? '▲' : '▼'
                    }}</span>
                  }
                </button>
              </th>
            }
          </tr>
        </thead>
        <tbody>
          @for (row of sorted(); track row.repo) {
            <tr (click)="filter(row.repo)">
              <th scope="row">
                <button type="button" title="Show this repository only">
                  {{ row.repo }}
                </button>
              </th>
              @for (column of columns().slice(1); track column.title) {
                <td [attr.data-title]="column.title">
                  @if (column.outcome && column.value(row)) {
                    <a
                      routerLink="/items"
                      [queryParams]="params(row, column.outcome)"
                      queryParamsHandling="replace"
                      [attr.aria-label]="name(row, column)"
                      [attr.title]="name(row, column)"
                      (click)="$event.stopPropagation()"
                      >{{ column.text(row) }}</a
                    >
                  } @else {
                    {{ column.text(row) }}
                  }
                </td>
              }
            </tr>
          }
        </tbody>
      </table>
    </div>
  `,
})
export class RepoTable {
  readonly rows = input.required<Row[]>();
  /** The period the figures are of. */
  readonly range = input.required<Range>();
  /** The items of the report of the period; null while it is not read. */
  readonly items = input<ReadReportItem[] | null>(null);
  /** Without the two parts of the lead time where the dispatcher sends none. */
  protected readonly columns = computed(() =>
    this.rows().every(splits)
      ? columns
      : columns.filter((c) => c.title !== timeNames.wait && c.title !== timeNames.delivery),
  );
  protected readonly order = signal<{
    column: string;
    direction: 'ascending' | 'descending';
  }>({
    column: columns[0].title,
    direction: 'ascending',
  });
  private readonly router = inject(Router);

  protected readonly sorted = computed(() => {
    const { column, direction } = this.order();
    const { value } = this.columns().find((c) => c.title === column) ?? columns[0];
    const sign = direction === 'ascending' ? 1 : -1;
    return [...this.rows()].sort((a, b) => {
      const x = value(a);
      const y = value(b);
      // A figure without data comes last, whichever way.
      if (x === null || y === null) {
        return Number(x === null) - Number(y === null) || a.repo.localeCompare(b.repo);
      }
      const by = typeof x === 'string' ? x.localeCompare(y as string) : x - (y as number);
      return by * sign || a.repo.localeCompare(b.repo);
    });
  });

  /** Names start from A, figures from the largest; the same column again turns around. */
  protected sort(column: string): void {
    const now = this.order();
    const first = column === columns[0].title ? 'ascending' : 'descending';
    const turned = now.direction === 'ascending' ? 'descending' : 'ascending';
    this.order.set({
      column,
      direction: now.column === column ? turned : first,
    });
  }

  protected params(row: Row, outcome: Outcome) {
    return periodParams(this.range(), { repo: row.repo, outcome });
  }

  /** The figure and, as a handover counts more than once per item, how many items it is of. */
  protected name(row: Row, column: Column): string {
    const figure = `${column.text(row)} ${column.title.toLowerCase()}`;
    const items = this.items();
    const of = counted(
      (items ?? []).filter((i) => i.repo === row.repo),
      column.outcome!,
    ).length;
    if (!of) {
      return `${row.repo}: ${figure}, show the items`;
    }
    return `${row.repo}: ${figure}, show ${number(of)} ${of === 1 ? 'item' : 'items'}`;
  }

  protected filter(repo: string): void {
    void this.router.navigate([], {
      queryParams: { repo },
      queryParamsHandling: 'merge',
    });
  }
}
