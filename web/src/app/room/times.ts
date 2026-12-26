import { ChangeDetectionStrategy, Component } from '@angular/core';
import { HxPanel } from '@gravionlabs/helix-ui';
import type { ReadTotals } from '../data/read';

/** The three times of a delivery, as both pages name them (docs/web-app.md). */
export const timeNames = {
  lead: 'Accepted to merged',
  wait: 'Waited for start',
  delivery: 'Start to merged',
} as const;

/** Whether the dispatcher splits the lead time; one of an older release does not. */
export function splits(figures: Pick<ReadTotals, 'median_waited_for_start_seconds'>): boolean {
  return figures.median_waited_for_start_seconds !== undefined;
}

/** What the three times count, closed until it is asked for. */
@Component({
  selector: 'app-times-explained',
  imports: [HxPanel],
  changeDetection: ChangeDetectionStrategy.OnPush,
  styles: `
    :host {
      display: block;
    }
    dt {
      font-weight: 600;
    }
    dd {
      margin: 0 0 0.5rem;
    }
    p {
      margin: 0;
    }
  `,
  template: `
    <hx-panel header="What the times count" toggleable [collapsed]="true">
      <dl>
        <dt>{{ names.lead }}</dt>
        <dd>From when partition accepted an issue to its merge.</dd>
        <dt>{{ names.wait }}</dt>
        <dd>From that acceptance to the start of the first session for the issue.</dd>
        <dt>{{ names.delivery }}</dt>
        <dd>From the start of that session to the merge.</dd>
      </dl>
      <p>
        Each is the median of the items partition merged; one merged without a session counts in the
        first only. Time behind a blocker is before the acceptance and in none of them. Medians do
        not add up: the last two need not make the first. The dashboard also names the 85th
        percentile: 85 of 100 such items took at most that long.
      </p>
    </hx-panel>
  `,
})
export class TimesExplained {
  protected readonly names = timeNames;
}
