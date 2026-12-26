import { ChangeDetectionStrategy, Component, input } from '@angular/core';
import { HxEmptyState, HxTag } from '@gravionlabs/helix-ui';
import type { ReadWorker } from '../data/read';
import { number } from './format';
import { Ago } from './ago';
import { health } from './view';

/**
 * The workers with their state, slots, tags, last heartbeat and accounts at a limit: the short list beside
 * the control room. The page of the workers is WorkerCards.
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
      font-size: 0.875rem;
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
    hx-tag {
      margin-left: var(--h-space-2);
    }
  `,
  template: `
    @if (workers().length) {
      <ul>
        @for (w of workers(); track w.user + '/' + w.name) {
          <li>
            <strong>{{ w.name }}</strong>
            @let state = healthOf(w);
            <hx-tag [severity]="state.severity" [icon]="state.icon" [value]="state.value" />
            <div class="slots" aria-hidden="true">
              @for (slot of slots(w); track $index) {
                <i [class.on]="slot"></i>
              }
            </div>
            <p>
              {{ number(w.used) }} of {{ number(w.slots) }} slots in use · user
              {{ w.user }}
            </p>
            <p>Tags: {{ w.tags.join(', ') || 'none' }}</p>
            <p>
              @if (w.last_seen) {
                Last heartbeat <app-ago [at]="w.last_seen" [now]="now()" />
              } @else {
                Never seen
              }
            </p>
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
  protected healthOf(worker: ReadWorker) {
    return health(worker, this.now());
  }

  protected slots(worker: ReadWorker): boolean[] {
    return Array.from({ length: worker.slots }, (_, i) => i < worker.used);
  }
}
