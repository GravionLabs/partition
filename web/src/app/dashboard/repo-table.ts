import {
  ChangeDetectionStrategy,
  Component,
  computed,
  inject,
  input,
  signal,
} from "@angular/core";
import { Router, RouterLink } from "@angular/router";
import {
  HxButton,
  type HxColumn,
  HxDataTable,
  type HxSortFunction,
  HxTableBody,
} from "@gravionlabs/helix-ui";
import type { ReadReportItem, ReadTrends } from "../data/read";
import {
  counted,
  type Outcome,
  periodParams,
  type Range,
} from "../items/period";
import { dollars, number } from "../room/format";
import { span } from "../room/time";
import { splits, timeNames } from "../room/times";

type Row = ReadTrends["repos"][number];

interface Column {
  title: string;
  value: (row: Row) => number | string | null;
  text: (row: Row) => string;
  /** The items the figure counts, when it has a set of them. */
  outcome?: Outcome;
}

const count = (
  title: string,
  value: (row: Row) => number,
  outcome: Outcome,
): Column => ({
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
      return "missing";
    }
    const high = slow?.(row) ?? null;
    const text = span(0, seconds * 1000);
    return high === null
      ? text
      : `${text} (85th percentile ${span(0, high * 1000)})`;
  },
});

const columns: Column[] = [
  { title: "Repository", value: (r) => r.repo, text: (r) => r.repo },
  count("Merged", (r) => r.merged, "merged"),
  count("Merged by hand", (r) => r.merged_by_hand, "merged_by_hand"),
  count("Handed over", (r) => r.handovers, "handed_over"),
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
    title: "Known cost",
    value: (r) => r.cost.usd,
    text: (r) => (r.cost.usd === null ? "missing" : dollars(r.cost.usd)),
  },
  duration("Working", (r) => r.working_seconds),
  duration("Waiting", (r) => r.waiting_seconds),
];

/** The figures of the period per repository; a row sets the filter, a count lists its items. */
@Component({
  selector: "app-repo-table",
  imports: [HxButton, HxDataTable, HxTableBody, RouterLink],
  changeDetection: ChangeDetectionStrategy.OnPush,
  styles: `
    :host {
      display: block;
      min-width: 0;
    }
    th[scope="row"] {
      text-align: left;
    }
    td {
      text-align: right;
    }
    /* On the row, not on each cell: a cell of its own with a pointer would be a control. */
    :host ::ng-deep tbody tr {
      cursor: pointer;
    }
    a {
      color: var(--h-primary-color);
      text-decoration: underline;
    }
    /* The name lines up with its heading and is told from the figures without its color. */
    th button.hx-button {
      padding-inline: 0;
      text-align: left;
      text-decoration: underline;
      white-space: normal;
      overflow-wrap: anywhere;
    }
    /* Narrow, every row is a block and names its figures itself. */
    @media (max-width: 48rem) {
      :host ::ng-deep :is(table, thead, tbody, tr, td, th) {
        display: block;
        box-sizing: border-box;
        width: auto !important;
      }
      :host ::ng-deep thead tr {
        display: flex;
        flex-wrap: wrap;
        gap: 0 var(--h-space-4);
      }
      :host ::ng-deep thead th {
        border: 0;
        padding-inline: 0;
      }
      td {
        display: flex !important;
        justify-content: space-between;
        gap: var(--h-space-4);
        border: 0 !important;
      }
      td::before {
        content: attr(data-title);
        text-align: left;
      }
      :host ::ng-deep tbody th {
        border: 0;
      }
      :host ::ng-deep tbody tr {
        border-bottom: 1px solid var(--h-content-border-color);
        padding-block: var(--h-space-2);
      }
    }
  `,
  template: `
    <hx-data-table
      ariaLabel="Figures per repository"
      size="small"
      dataKey="repo"
      [columns]="headers()"
      [value]="rows()"
      [sortFunction]="sorting"
      [(sortField)]="sortField"
      [(sortOrder)]="sortOrder"
    >
      <ng-template hxTableBody let-row>
        <th scope="row" (click)="filter(row.repo)">
          <button
            hx-button
            type="button"
            variant="link"
            title="Show this repository only"
          >
            {{ row.repo }}
          </button>
        </th>
        @for (column of columns().slice(1); track column.title) {
          <td [attr.data-title]="column.title" (click)="filter(row.repo)">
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
      </ng-template>
    </hx-data-table>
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
      : columns.filter(
          (c) => c.title !== timeNames.wait && c.title !== timeNames.delivery,
        ),
  );
  protected readonly sortField = signal<string | null>(columns[0].title);
  protected readonly sortOrder = signal<1 | -1>(1);
  /**
   * Names start from A, figures from the largest; the same column again turns around. The table
   * drops the sort after the second direction, so the sorted column starts with the one it has.
   */
  protected readonly headers = computed<HxColumn[]>(() =>
    this.columns().map(({ title }, i) => {
      const name = i === 0;
      const sorted = this.sortField() === title;
      const ascending = sorted ? this.sortOrder() === 1 : name;
      return {
        field: title,
        header: title,
        sortable: true,
        align: name ? "left" : "right",
        sortFirstOrder: ascending ? "asc" : "desc",
      };
    }),
  );
  private readonly router = inject(Router);

  protected readonly sorting: HxSortFunction = (rows, [meta]) => {
    const { value } =
      this.columns().find((c) => c.title === meta.field) ?? columns[0];
    return [...(rows as Row[])].sort((a, b) => {
      const x = value(a);
      const y = value(b);
      // A figure without data comes last, whichever way.
      if (x === null || y === null) {
        return (
          Number(x === null) - Number(y === null) ||
          a.repo.localeCompare(b.repo)
        );
      }
      const by =
        typeof x === "string"
          ? x.localeCompare(y as string)
          : x - (y as number);
      return by * meta.order || a.repo.localeCompare(b.repo);
    });
  };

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
    return `${row.repo}: ${figure}, show ${number(of)} ${of === 1 ? "item" : "items"}`;
  }

  protected filter(repo: string): void {
    void this.router.navigate([], {
      queryParams: { repo },
      queryParamsHandling: "merge",
    });
  }
}
