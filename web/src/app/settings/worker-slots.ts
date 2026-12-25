import { ChangeDetectionStrategy, Component, computed, input } from '@angular/core';
import { HxField } from '@gravionlabs/helix-ui';
import type { ReadWorker } from '../data/read';
import { Ago } from '../room/ago';
import { exact } from '../room/time';
import { silent } from '../room/view';
import { LimitForm } from './limit-form';
import { rowStyles } from './setting-form';
import { allowedNow, decides, slotCount } from './slots';

/** How many sessions may run on one worker, why, and its limit by hand. */
@Component({
  selector: 'app-worker-slots',
  imports: [Ago, HxField, LimitForm],
  changeDetection: ChangeDetectionStrategy.OnPush,
  styles: [
    rowStyles,
    `
      ul {
        margin: 0;
        padding: 0;
        list-style: none;
      }
      .silent {
        margin-right: var(--h-space-2);
        padding: 0 var(--h-space-2);
        border: 1px solid currentColor;
        border-radius: var(--h-border-radius-md);
      }
    `,
  ],
  template: `
    @if (worker(); as w) {
      <hx-field label="Slots" hint="How many sessions may run here" group>
        <ul class="slots">
          <li>Maximum: {{ count(w.slots) }}</li>
          <li>May use now: {{ count(allowed(w)) }}</li>
          <li>In use: {{ count(w.used) }}</li>
          <li>Decided by: {{ decides(w) }}{{ end() }}</li>
        </ul>
      </hx-field>
      <hx-field label="Heartbeat" hint="When the worker was last seen" group>
        <span class="heartbeat">
          @if (isSilent()) {
            <span class="silent">silent</span>
          }
          @if (w.last_seen) {
            Last heartbeat <app-ago [at]="w.last_seen" [now]="now()" />
          } @else {
            Never seen
          }
        </span>
      </hx-field>
      <hx-field
        label="Limit by hand"
        [hint]="why() || 'Lowers the slots, now or until a time'"
        group
      >
        <p class="beside">
          A limit set by hand holds beside the schedule. While both hold, the number set by hand
          applies, also where the schedule names more or fewer. Once it ends or is removed, the
          schedule counts again.
        </p>
      </hx-field>
      @if (!why()) {
        <app-limit-form [user]="user()" [worker]="w" />
      }
    } @else {
      <p>The state names no such worker, so its slots are not shown.</p>
    }
  `,
})
export class WorkerSlots {
  readonly user = input.required<string>();
  readonly worker = input.required<ReadWorker | undefined>();
  /** Why the person may not set a limit; empty when they may. */
  readonly why = input.required<string>();
  readonly now = input.required<number>();

  protected readonly count = slotCount;
  protected readonly allowed = allowedNow;
  protected readonly decides = decides;
  protected readonly isSilent = computed(() => {
    const worker = this.worker();
    return !!worker && silent(worker, this.now());
  });
  protected readonly end = computed(() => {
    const worker = this.worker();
    return worker?.slots_by === 'by_hand'
      ? worker.slots_until
        ? `, until ${exact(Date.parse(worker.slots_until))}`
        : ', without an end'
      : '';
  });
}
