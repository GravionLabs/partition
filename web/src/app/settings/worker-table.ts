import { ChangeDetectionStrategy, Component, input } from '@angular/core';
import { HxTable, HxTag } from '@gravionlabs/helix-ui';
import type { ReadWorker } from '../data/read';
import { Ago } from '../room/ago';
import { health, silent } from '../room/view';
import { slotCount } from './slots';

/** The workers with their version, slots, state and last heartbeat. */
@Component({
  selector: 'app-worker-table',
  imports: [Ago, HxTable, HxTag],
  changeDetection: ChangeDetectionStrategy.OnPush,
  styles: `
    :host {
      display: block;
      min-width: 0;
      overflow-wrap: anywhere;
      container-type: inline-size;
    }
    table {
      width: 100%;
    }
    .label {
      display: none;
      margin-inline-end: var(--h-space-2);
      color: var(--h-text-muted-color);
    }
    /* In a narrow view a worker is a block, and each cell says what it is. */
    @container (max-width: 40rem) {
      table,
      tbody,
      tr,
      td,
      th[scope='row'] {
        display: block;
        text-align: start;
      }
      thead {
        display: none;
      }
      .label {
        display: inline;
      }
    }
  `,
  template: `
    @if (workers().length) {
      <table hx-table size="small" aria-label="Workers">
        <thead>
          <tr>
            <th scope="col">Worker</th>
            <th scope="col">Version</th>
            <th scope="col">Slots</th>
            <th scope="col">State</th>
            <th scope="col">Last heartbeat</th>
          </tr>
        </thead>
        <tbody>
          @for (w of workers(); track w.user + '/' + w.name) {
            <tr>
              <th scope="row">{{ w.user }} / {{ w.name }}</th>
              <td><span class="label">Version</span>{{ w.version || 'unknown' }}</td>
              <td><span class="label">Slots</span>{{ count(w.slots) }}</td>
              <td>
                <span class="label">State</span>
                @let state = healthOf(w);
                <hx-tag [severity]="state.severity" [icon]="state.icon" [value]="state.value" />
                {{ useOf(w) }}
              </td>
              <td>
                <span class="label">Last heartbeat</span>
                @if (w.last_seen) {
                  <app-ago [at]="w.last_seen" [now]="now()" />
                } @else {
                  never
                }
              </td>
            </tr>
          }
        </tbody>
      </table>
    } @else {
      <p>The state names no worker.</p>
    }
  `,
})
export class WorkerTable {
  readonly workers = input.required<ReadWorker[]>();
  readonly now = input.required<number>();
  protected readonly count = slotCount;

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
