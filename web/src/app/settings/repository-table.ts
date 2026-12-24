import { ChangeDetectionStrategy, Component, computed, input, output } from '@angular/core';
import { HxCell, type HxColumn, HxDataTable, HxTableEmpty } from '@gravionlabs/helix-ui';
import type { ReadSetting } from '../data/read';
import { ownLabels, type Repository, switchedOn } from './repository';

interface Row {
  repo: string;
  state: string;
  base: string;
  user: string;
  labels: string[];
  switched: string[];
}

/**
 * Every repository in one table, sorted and filtered by name. A row opens its dialog, by a click,
 * Enter or Space. In a narrow window a row is a block, so nothing scrolls sideways.
 */
@Component({
  selector: 'app-repository-table',
  imports: [HxCell, HxDataTable, HxTableEmpty],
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
    .label {
      display: none;
      color: var(--h-text-muted-color);
    }
    @media (max-width: 640px) {
      :host ::ng-deep :is(table, thead, tbody, tr, td, th) {
        display: block;
        box-sizing: border-box;
        width: auto !important;
      }
      /* The header of the name sorts, and its filter is below it; the others have none. */
      :host ::ng-deep thead th:not(:first-child) {
        display: none;
      }
      :host ::ng-deep tbody tr {
        padding: var(--h-space-2) 0;
        border-bottom: 1px solid var(--h-content-border-color);
      }
      :host ::ng-deep tbody td {
        padding-block: 0;
        border: 0;
      }
      .label {
        display: inline;
        margin-inline-end: var(--h-space-2);
      }
      td ul,
      ul {
        display: inline;
      }
      li {
        display: inline;
      }
      li:not(:last-child)::after {
        content: '; ';
      }
    }
  `,
  template: `
    <hx-data-table
      ariaLabel="Repositories"
      size="small"
      dataKey="repo"
      [columns]="columns"
      [value]="rows()"
      sortField="repo"
      filterDisplay="row"
      filterLabel="Filter by name"
      selectionMode="single"
      [selection]="selected()"
      (selectionChange)="pick($event)"
    >
      <ng-template hxCell="repo" let-row>
        <span class="name" [attr.data-repo]="row.repo">{{ row.repo }}</span>
      </ng-template>
      <ng-template hxCell="state" let-row>{{ row.state }}</ng-template>
      <ng-template hxCell="base" let-row>
        <span class="label">Base</span>{{ row.base }}
      </ng-template>
      <ng-template hxCell="user" let-row>
        <span class="label">User</span>{{ row.user }}
      </ng-template>
      <ng-template hxCell="labels" let-row>
        @if (row.labels.length) {
          <span class="label">Labels</span>
          <ul>
            @for (line of row.labels; track $index) {
              <li>{{ line }}</li>
            }
          </ul>
        }
      </ng-template>
      <ng-template hxCell="switched" let-row>
        <span class="label">Switched on for it</span>
        <ul>
          @for (line of row.switched; track $index) {
            <li>{{ line }}</li>
          } @empty {
            <li>nothing</li>
          }
        </ul>
      </ng-template>
      <ng-template hxTableEmpty>
        {{ rows().length ? 'No repository has such a name.' : 'There is no repository you may see.' }}
      </ng-template>
    </hx-data-table>
  `,
})
export class RepositoryTable {
  readonly settings = input.required<ReadSetting[]>();
  /** The repository whose dialog is open; `''` for none. */
  readonly open = input('');
  readonly opened = output<string>();

  protected readonly columns: HxColumn[] = [
    { field: 'repo', header: 'Name', sortable: true, filter: true },
    { field: 'state', header: 'State' },
    { field: 'base', header: 'Base' },
    { field: 'user', header: 'User' },
    { field: 'labels', header: 'Labels' },
    { field: 'switched', header: 'Switched on for it' },
  ];

  protected readonly rows = computed<Row[]>(() =>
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

  protected readonly selected = computed(
    () => this.rows().find((r) => r.repo === this.open()) ?? null,
  );

  protected pick(row: unknown): void {
    // A click on the row that is picked already takes the pick back, which opens nothing.
    if (row) {
      this.opened.emit((row as Row).repo);
    }
  }
}
