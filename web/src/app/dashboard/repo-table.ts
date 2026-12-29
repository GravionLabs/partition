import {
  ChangeDetectionStrategy,
  Component,
  computed,
  inject,
  input,
  signal,
} from "@angular/core";
import { Router, RouterLink } from "@angular/router";
import { HxButton } from "@gravionlabs/helix-ui";
import type { ReadReportItem, ReadTrends } from "../data/read";
import { Grid } from "../grid/grid";
import type { GridColumn, GridSort } from "../grid/grid-model";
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

/** Without the two parts of the lead time, for a dispatcher that sends none. */
const unsplit = columns.filter(
  (c) => c.title !== timeNames.wait && c.title !== timeNames.delivery,
);

/** The columns of the grid: each sorts by the value of its title. */
const gridColumns = (shown: Column[]) =>
  shown.map(({ title }, i): GridColumn<Values> => ({
    field: title,
    header: title,
    flex: i ? 1 : 2,
    // Ten of them fit in the 60rem below which a row is a block.
    minWidth: 96,
    bare: !i,
  }));
const allColumns = gridColumns(columns);
const unsplitColumns = gridColumns(unsplit);

/** A row of the grid: the value of each column by its title, and the figures. */
type Values = Record<string, unknown> & { row: Row };

/**
 * The figures of the period per repository, in a grid (grid/grid.ts); a row sets the filter, a
 * count lists its items.
 */
@Component({
  selector: "app-repo-table",
  imports: [Grid, HxButton, RouterLink],
  changeDetection: ChangeDetectionStrategy.OnPush,
  styles: `
    :host {
      display: block;
      min-width: 0;
    }
    /* On the row, not on each cell: a cell of its own with a pointer would be a control. */
    :host ::ng-deep .ag-row {
      cursor: pointer;
    }
    a {
      color: var(--h-primary-color);
      text-decoration: underline;
    }
    /* The name lines up with its heading and is told from the figures without its color. */
    button.hx-button {
      padding: 0;
      font-weight: 600;
      text-align: left;
      text-decoration: underline;
      white-space: normal;
      overflow-wrap: anywhere;
    }
  `,
  template: `
    <!-- The columns of a grid do not change: with others it is another grid. -->
    @for (grid of [gridded()]; track grid) {
      <app-grid
        label="Figures per repository"
        [columns]="grid"
        [rows]="values()"
        [rowKey]="rowKey"
        [sort]="sort()"
        (sortChange)="toggleSort($event)"
        (picked)="filter($event.row.repo)"
      >
        <ng-template #cell let-values let-field="field">
          @let row = values.row;
          @let column = columnOf(field);
          @if (field === "Repository") {
            <!-- Its click is one of the row, which sets the filter. -->
            <button
              hx-button
              type="button"
              variant="link"
              title="Show this repository only"
              [attr.data-repo]="row.repo"
            >
              {{ row.repo }}
            </button>
          } @else if (column.outcome && column.value(row)) {
            <a
              routerLink="/items"
              [queryParams]="params(row, column.outcome)"
              queryParamsHandling="replace"
              [attr.aria-label]="name(row, column)"
              [attr.title]="name(row, column)"
              >{{ column.text(row) }}</a
            >
          } @else {
            {{ column.text(row) }}
          }
        </ng-template>
      </app-grid>
    }
  `,
})
export class RepoTable {
  readonly rows = input.required<Row[]>();
  /** The period the figures are of. */
  readonly range = input.required<Range>();
  /** The items of the report of the period; null while it is not read. */
  readonly items = input<ReadReportItem[] | null>(null);
  private readonly shown = computed(() =>
    this.rows().every(splits) ? columns : unsplit,
  );
  protected readonly gridded = computed(() =>
    this.shown() === columns ? allColumns : unsplitColumns,
  );
  /** By repository, so that equal values of a sorted column keep this order. */
  protected readonly values = computed<Values[]>(() =>
    [...this.rows()]
      .sort((a, b) => a.repo.localeCompare(b.repo))
      .map((row) => ({
        ...Object.fromEntries(this.shown().map((c) => [c.title, c.value(row)])),
        row,
      })),
  );
  protected readonly rowKey = (values: Values) => values.row.repo;
  protected readonly sort = signal<GridSort>({
    field: columns[0].title,
    dir: "asc",
  });
  private readonly router = inject(Router);

  /** Names start from A, figures from the largest; the same column again turns around. */
  protected toggleSort(field: string): void {
    const { field: sorted, dir } = this.sort();
    const first = field === columns[0].title ? "asc" : "desc";
    const turned = dir === "asc" ? "desc" : "asc";
    this.sort.set({ field, dir: sorted === field ? turned : first });
  }

  protected columnOf(title: string): Column {
    return columns.find((c) => c.title === title)!;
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
    return `${row.repo}: ${figure}, show ${number(of)} ${of === 1 ? "item" : "items"}`;
  }

  protected filter(repo: string): void {
    void this.router.navigate([], {
      queryParams: { repo },
      queryParamsHandling: "merge",
    });
  }
}
