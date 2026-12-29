import { ChangeDetectionStrategy, Component, computed, input, signal } from '@angular/core';
import { HxTag } from '@gravionlabs/helix-ui';
import type { ReadWorker } from '../data/read';
import { Grid } from '../grid/grid';
import { type GridColumn, type GridSort, nextSort } from '../grid/grid-model';
import { Ago } from '../room/ago';
import { health, silent } from '../room/view';
import { slotCount } from './slots';

/** One worker in the grid. A column sorts by the property of its name. */
interface Row {
  name: string;
  /** Null while it is not known: it sorts last. */
  version: string | null;
  /** The version with numbers of one length, so that 1.9 sorts before 1.10. */
  order: string | null;
  slots: number;
  state: string;
  /** The time of the last heartbeat, null without one. */
  heartbeat: number | null;
  worker: ReadWorker;
}

const columns: GridColumn<Row>[] = [
  { field: 'name', header: 'Worker', flex: 2, minWidth: 160, bare: true },
  { field: 'order', header: 'Version', flex: 1, minWidth: 112 },
  { field: 'slots', header: 'Slots', flex: 1, minWidth: 96 },
  { field: 'state', header: 'State', flex: 2, minWidth: 176 },
  { field: 'heartbeat', header: 'Last heartbeat', flex: 1, minWidth: 144 },
];

/** The workers with their version, slots, state and last heartbeat, in a grid (grid/grid.ts). */
@Component({
  selector: 'app-worker-table',
  imports: [Ago, Grid, HxTag],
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
  `,
  template: `
    @if (workers().length) {
      <app-grid
        label="Workers"
        [columns]="columns"
        [rows]="rows()"
        [rowKey]="rowKey"
        [sort]="sort()"
        (sortChange)="toggleSort($event)"
      >
        <ng-template #cell let-row let-field="field">
          @switch (field) {
            @case ('name') {
              <span class="name">{{ row.name }}</span>
            }
            @case ('order') {
              {{ row.version ?? 'unknown' }}
            }
            @case ('slots') {
              {{ count(row.slots) }}
            }
            @case ('state') {
              @let state = healthOf(row.worker);
              <hx-tag [severity]="state.severity" [icon]="state.icon" [value]="state.value" />
              {{ useOf(row.worker) }}
            }
            @case ('heartbeat') {
              @if (row.worker.last_seen) {
                <app-ago [at]="row.worker.last_seen" [now]="now()" />
              } @else {
                never
              }
            }
          }
        </ng-template>
      </app-grid>
    } @else {
      <p>The state names no worker.</p>
    }
  `,
})
export class WorkerTable {
  readonly workers = input.required<ReadWorker[]>();
  readonly now = input.required<number>();
  protected readonly count = slotCount;
  protected readonly columns = columns;
  protected readonly rowKey = (row: Row) => row.name;
  protected readonly sort = signal<GridSort | null>(null);
  protected readonly rows = computed<Row[]>(() =>
    this.workers().map((w) => ({
      name: `${w.user} / ${w.name}`,
      version: w.version || null,
      order: w.version ? w.version.replace(/\d+/g, (d) => d.padStart(9, '0')) : null,
      slots: w.slots,
      state: `${this.healthOf(w).value} ${this.useOf(w)}`,
      heartbeat: w.last_seen ? Date.parse(w.last_seen) : null,
      worker: w,
    })),
  );

  protected toggleSort(field: string): void {
    this.sort.set(nextSort(this.sort(), field));
  }

  protected healthOf(w: ReadWorker) {
    return health(w, this.now());
  }

  /** What it does, in words beside its state; a silent worker is not known to do anything. */
  protected useOf(w: ReadWorker): string {
    if (silent(w, this.now())) {
      return '';
    }
    return w.used ? `${w.used} in use` : 'idle';
  }
}
