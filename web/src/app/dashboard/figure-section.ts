import { ChangeDetectionStrategy, Component, input } from '@angular/core';
import { HxStatCard } from '@gravionlabs/helix-ui';
import type { Figure } from './quality';

/** A heading with a card per figure. */
@Component({
  selector: 'app-figure-section',
  imports: [HxStatCard],
  changeDetection: ChangeDetectionStrategy.OnPush,
  styles: `
    :host {
      display: block;
      margin-bottom: 1.5rem;
    }
    h2 {
      font-size: 1.125rem;
    }
    .cards {
      display: grid;
      gap: 1rem;
      grid-template-columns: repeat(auto-fit, minmax(min(14rem, 100%), 1fr));
    }
    p,
    ul {
      margin: 0.75rem 0 0;
      font-size: 0.875rem;
      overflow-wrap: anywhere;
    }
    ul {
      padding-left: 1.25rem;
    }
    .counts {
      color: var(--h-text-muted-color);
    }
  `,
  template: `
    <h2>{{ heading() }}</h2>
    <div class="cards">
      @for (figure of figures(); track figure.label) {
        <hx-stat-card [label]="figure.label" [value]="figure.value">
          <p class="change">{{ figure.change }}</p>
          <p class="counts">{{ figure.counts }}</p>
          @if (figure.reasons; as reasons) {
            <p>Most frequent reasons:</p>
            <ul>
              @for (reason of reasons; track $index) {
                <li>{{ reason }}</li>
              }
            </ul>
          }
        </hx-stat-card>
      }
    </div>
  `,
})
export class FigureSection {
  readonly heading = input.required<string>();
  readonly figures = input.required<Figure[]>();
}
