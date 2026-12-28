import { ChangeDetectionStrategy, Component, computed, input, viewChild } from '@angular/core';
import { HxField } from '@gravionlabs/helix-ui';
import type { ReadWorker } from '../data/read';
import { exact } from '../room/time';
import { LimitForm } from './limit-form';
import { rowStyles } from './setting-form';
import { allowedNow, decides, slotCount } from './slots';

/** How many sessions may run on one worker, why, and its limit by hand. */
@Component({
  selector: 'app-worker-slots',
  imports: [HxField, LimitForm],
  changeDetection: ChangeDetectionStrategy.OnPush,
  styles: [
    rowStyles,
    `
      ul {
        margin: 0;
        padding: 0;
        list-style: none;
      }
    `,
  ],
  template: `
    @if (worker(); as w) {
      <hx-field label="Slots" hint="How many sessions may run here" group>
        <ul class="slots">
          <li>Maximum: {{ count(w.slots) }}</li>
          <li>May use now: {{ count(allowed(w)) }}</li>
          <li>Decided by: {{ decides(w) }}{{ end() }}</li>
        </ul>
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
  private readonly form = viewChild(LimitForm);

  /** Whether something is typed in the limit by hand. */
  dirty(): boolean {
    return !!this.form()?.dirty();
  }

  discard(): void {
    this.form()?.discard();
  }

  protected readonly count = slotCount;
  protected readonly allowed = allowedNow;
  protected readonly decides = decides;
  protected readonly end = computed(() => {
    const worker = this.worker();
    return worker?.slots_by === 'by_hand'
      ? worker.slots_until
        ? `, until ${exact(Date.parse(worker.slots_until))}`
        : ', without an end'
      : '';
  });
}
