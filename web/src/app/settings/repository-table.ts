import { ChangeDetectionStrategy, Component, computed, input, output, signal } from '@angular/core';
import { HxEmptyState, HxInput, HxSelect } from '@gravionlabs/helix-ui';
import type { ReadSetting } from '../data/read';
import { Grid } from '../grid/grid';
import { type GridColumn, type GridSort, nextSort } from '../grid/grid-model';
import { ownLabels, type Repository, switchedOn } from './repository';

interface Row {
  repo: string;
  state: string;
  base: string;
  user: string;
  labels: string[];
  switched: string[];
}

/** The filters: the part of a name, and the chosen value of the others, `''` for all. */
interface Filters {
  repo: string;
  state: string;
  base: string;
  user: string;
}

type Chosen = 'state' | 'base' | 'user';

const columns: GridColumn<Row>[] = [
  { field: 'repo', header: 'Name', flex: 2, minWidth: 160, bare: true },
  { field: 'state', header: 'State', flex: 1, minWidth: 128, bare: true },
  { field: 'base', header: 'Base', flex: 1, minWidth: 112 },
  { field: 'user', header: 'User', flex: 1, minWidth: 112 },
  {
    field: 'labels',
    header: 'Labels',
    flex: 2,
    minWidth: 144,
    sortable: false,
    blank: (row) => !row.labels.length,
  },
  { field: 'switched', header: 'Switched on for it', flex: 2, minWidth: 176, sortable: false },
];

/**
 * Every repository in one grid (grid/grid.ts), sorted by its headings and filtered by name, state,
 * base and user. A row opens its page, by a click, Enter or Space.
 */
@Component({
  selector: 'app-repository-table',
  imports: [Grid, HxEmptyState, HxInput, HxSelect],
  changeDetection: ChangeDetectionStrategy.OnPush,
  styles: `
    :host {
      display: block;
      min-width: 0;
      overflow-wrap: anywhere;
    }
    .name {
      font-weight: 600;
    }
    ul {
      margin: 0;
      padding: 0;
      list-style: none;
    }
  `,
  template: `
    @if (all().length) {
      <app-grid
        label="Repositories"
        [columns]="columns"
        [rows]="rows()"
        [rowKey]="rowKey"
        [sort]="sort()"
        [focusableRows]="true"
        [focusRow]="focusRow()"
        (rowFocused)="rowFocused.emit()"
        (sortChange)="toggleSort($event)"
        (picked)="opened.emit($event.repo)"
      >
        <ng-template #cell let-row let-field="field">
          @switch (field) {
            @case ('repo') {
              <span class="name" [attr.data-repo]="row.repo">{{ row.repo }}</span>
            }
            @case ('state') {
              {{ row.state }}
            }
            @case ('base') {
              {{ row.base }}
            }
            @case ('user') {
              {{ row.user }}
            }
            @case ('labels') {
              <ul>
                @for (line of row.labels; track $index) {
                  <li>{{ line }}</li>
                }
              </ul>
            }
            @case ('switched') {
              <ul>
                @for (line of row.switched; track $index) {
                  <li>{{ line }}</li>
                } @empty {
                  <li>nothing</li>
                }
              </ul>
            }
          }
        </ng-template>
        <ng-template #filter let-field>
          @if (field === 'repo') {
            <input
              hx-input
              size="small"
              type="search"
              aria-label="Filter by name"
              [value]="filters().repo"
              (input)="filterBy('repo', $any($event.target).value)"
            />
          } @else {
            <hx-select
              size="small"
              [inputId]="'filter-' + field"
              [ariaLabel]="'Filter by ' + field"
              optionLabel="label"
              optionValue="value"
              [options]="options()[chosen(field)]"
              [value]="filters()[chosen(field)]"
              (valueChange)="filterBy(chosen(field), $any($event))"
            />
          }
        </ng-template>
      </app-grid>
    }
    @if (!rows().length) {
      <hx-empty-state
        icon="pi pi-list"
        [title]="
          all().length
            ? 'No repository fits the filters.'
            : 'There is no repository you may see.'
        "
      />
    }
  `,
})
export class RepositoryTable {
  readonly settings = input.required<ReadSetting[]>();
  /** The repository whose row gets the focus when the grid appears, `''` for none. */
  readonly focusRow = input('');
  readonly rowFocused = output<void>();
  readonly opened = output<string>();

  protected readonly columns = columns;
  /** The field of a filter that is a choice; the template knows it as a text alone. */
  protected readonly chosen = (field: string) => field as Chosen;
  protected readonly rowKey = (row: Row) => row.repo;
  protected readonly sort = signal<GridSort | null>({ field: 'repo', dir: 'asc' });
  protected readonly filters = signal<Filters>({ repo: '', state: '', base: '', user: '' });

  protected readonly all = computed<Row[]>(() =>
    this.settings().map((s) => {
      const value = s.value as Repository;
      return {
        repo: s.repo!,
        state: value.on ? 'Switched on' : 'Switched off',
        base: value.base,
        user: value.user,
        labels: ownLabels(value),
        switched: switchedOn(value),
      };
    }),
  );

  protected readonly rows = computed(() => {
    const { repo, ...chosen } = this.filters();
    const name = repo.trim().toLowerCase();
    return this.all().filter(
      (row) =>
        row.repo.toLowerCase().includes(name) &&
        Object.entries(chosen).every(([field, value]) => !value || row[field as Chosen] === value),
    );
  });

  protected readonly options = computed(() => {
    const of = (field: Chosen, all: string) => {
      // What was chosen stays to be seen, also when no repository has it any more.
      const values = new Set([...this.all().map((row) => row[field]), this.filters()[field]]);
      return [
        { value: '', label: all },
        ...[...values].filter(Boolean).sort().map((value) => ({ value, label: value })),
      ];
    };
    return {
      state: of('state', 'All states'),
      base: of('base', 'All bases'),
      user: of('user', 'All users'),
    };
  });

  protected filterBy(field: keyof Filters, value: string): void {
    this.filters.update((filters) => ({ ...filters, [field]: value }));
  }

  protected toggleSort(field: string): void {
    this.sort.set(nextSort(this.sort(), field));
  }
}
