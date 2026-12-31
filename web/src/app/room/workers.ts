import { ChangeDetectionStrategy, Component, computed, input } from '@angular/core';
import { HxEmptyState, HxTag } from '@gravionlabs/helix-ui';
import type { ReadWorker } from '../data/read';
import { number } from './format';
import { Ago } from './ago';
import { health } from './view';

/**
 * The workers with their state and slots: the short list beside the control room. A worker that
 * is not live also says its last heartbeat, and one at a limit the account. The page of the workers
 * (WorkerCards) has the rest.
 */
@Component({
  selector: 'app-workers',
  imports: [Ago, HxEmptyState, HxTag],
  changeDetection: ChangeDetectionStrategy.OnPush,
  styles: `
    ul {
      list-style: none;
      margin: 0;
      padding: 0;
    }
    li {
      border-top: 1px solid var(--h-content-border-color);
      padding: 0.75rem 0;
      overflow-wrap: anywhere;
    }
    p {
      margin: 0.125rem 0;
      font-size: var(--h-font-size-sm);
      color: var(--h-text-muted-color);
    }
    .slots {
      display: flex;
      gap: 0.25rem;
      margin: 0.5rem 0;
    }
    .slots i {
      flex: 1;
      height: 0.75rem;
      border: 1px solid var(--h-primary-color);
      border-radius: 3px;
    }
    .slots .on {
      background: var(--h-primary-color);
    }
    .head {
      display: flex;
      flex-wrap: wrap;
      align-items: center;
      gap: var(--h-space-1) var(--h-space-2);
    }
    .used {
      margin-left: auto;
      font-size: var(--h-font-size-sm);
      color: var(--h-text-muted-color);
    }
  `,
  template: `
    @if (workers().length) {
      <ul>
        @for (w of workers(); track w.user + '/' + w.name) {
          <li>
            <div class="head">
              <strong>{{ w.name }}</strong>
              @let state = healthOf(w);
              <hx-tag [severity]="state.severity" [icon]="state.icon" [value]="state.value" />
              <span class="used">{{ number(w.used) }} of {{ number(w.slots) }} slots in use</span>
            </div>
            @if (shared().has(w.name)) {
              <p>User {{ w.user }}</p>
            }
            <div class="slots" aria-hidden="true">
              @for (slot of slots(w); track $index) {
                <i [class.on]="slot"></i>
              }
            </div>
            @if (state.value !== 'Live') {
              <p>
                @if (w.last_seen) {
                  Last heartbeat <app-ago [at]="w.last_seen" [now]="now()" />
                } @else {
                  Never seen
                }
              </p>
            }
            @for (limit of w.accounts_at_limit; track limit.harness + '/' + limit.account) {
              <p>
                At its limit: {{ limit.harness }} account {{ limit.account }}
                @if (limit.resets_at) {
                  , resets <app-ago [at]="limit.resets_at" [now]="now()" />
                }
              </p>
            }
          </li>
        }
      </ul>
    } @else {
      <hx-empty-state size="small" icon="pi pi-server" [headingLevel]="3" title="No worker." />
    }
  `,
})
export class Workers {
  protected readonly number = number;
  readonly workers = input.required<ReadWorker[]>();
  readonly now = input.required<number>();
  /** The names two workers have: only their user tells them apart. */
  protected readonly shared = computed(() => {
    const names = this.workers().map((w) => w.name);
    return new Set(names.filter((name, at) => names.indexOf(name) !== at));
  });
  protected healthOf(worker: ReadWorker) {
    return health(worker, this.now());
  }

  protected slots(worker: ReadWorker): boolean[] {
    return Array.from({ length: worker.slots }, (_, i) => i < worker.used);
  }
}
