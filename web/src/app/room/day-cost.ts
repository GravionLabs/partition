import { ChangeDetectionStrategy, Component, computed, input } from '@angular/core';
import { HxProgressBar } from '@gravionlabs/helix-ui';
import type { ReadCostLimit } from '../data/read';
import { dollars, fullDay } from './format';

const states: Record<ReadCostLimit['state'], string> = {
  below: 'Below the limit',
  near: 'Near the limit',
  reached: 'Limit reached',
};

/**
 * The cost of the day against its limit, for all repositories. Without a limit the state has none,
 * and the cost of the day is the line under Today.
 */
@Component({
  selector: 'app-day-cost',
  imports: [HxProgressBar],
  changeDetection: ChangeDetectionStrategy.OnPush,
  styles: `
    :host {
      display: block;
    }
    h2 {
      margin: 1.5rem 0 0.5rem;
      font-size: var(--h-font-size-lg);
    }
    p {
      margin: 0.5rem 0 0;
    }
    .scope {
      font-size: var(--h-font-size-sm);
      color: var(--h-text-muted-color);
    }
  `,
  template: `
    <h2 id="day-cost">Cost of the day</h2>
    <p>{{ spent() }} of {{ allowed() }}</p>
    <hx-progress-bar [value]="share()" ariaLabel="Cost of the day against its limit" />
    <p>
      <strong>{{ words() }}</strong>
    </p>
    <p>{{ unknown() }}</p>
    <p class="scope">All repositories, {{ day() }} in {{ limit().time_zone }}</p>
  `,
})
export class DayCost {
  readonly limit = input.required<ReadCostLimit>();

  protected readonly spent = computed(() => dollars(this.limit().spent_usd));
  protected readonly allowed = computed(() => dollars(this.limit().limit_usd));
  protected readonly day = computed(() => fullDay(this.limit().day));
  protected readonly words = computed(() => states[this.limit().state]);
  protected readonly share = computed(() => {
    const { spent_usd, limit_usd } = this.limit();
    return limit_usd > 0 ? Math.min(100, (spent_usd / limit_usd) * 100) : 100;
  });
  protected readonly unknown = computed(() => {
    const n = this.limit().sessions_without_cost;
    return n === 1 ? '1 session has no known cost' : `${n} sessions have no known cost`;
  });
}
