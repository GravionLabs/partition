import { ChangeDetectionStrategy, Component, input } from '@angular/core';
import { HxStatCard, HxTag } from '@gravionlabs/helix-ui';
import { FigureHelp } from '../room/figure-help';
import type { TargetCard } from './targets';

/** A card per target: the value, the target and in words whether it is met. */
@Component({
  selector: 'app-target-section',
  imports: [FigureHelp, HxStatCard, HxTag],
  changeDetection: ChangeDetectionStrategy.OnPush,
  styles: `
    :host {
      display: block;
      min-width: 0;
      margin-bottom: var(--h-space-4);
    }
    h2 {
      margin-block: 0 var(--h-space-3);
      font-size: var(--h-font-size-lg);
    }
    .cards {
      display: grid;
      gap: var(--h-space-4);
      grid-template-columns: repeat(auto-fit, minmax(min(14rem, 100%), 1fr));
    }
    hx-stat-card:focus {
      outline: 2px solid var(--h-primary-color);
      outline-offset: 2px;
    }
    /* The result and what it is held against stand beside each other where there is room. */
    .verdict {
      display: flex;
      flex-wrap: wrap;
      align-items: center;
      gap: var(--h-space-1) var(--h-space-3);
      margin-top: var(--h-space-2);
    }
    p {
      margin: 0;
      font-size: var(--h-font-size-sm);
    }
  `,
  template: `
    <h2>Targets</h2>
    <div class="cards">
      @for (card of targets(); track card.label) {
        <hx-stat-card [id]="card.id" tabindex="-1" [label]="card.label" [value]="card.value">
          <app-figure-help inCard [name]="card.label" />
          <div class="verdict">
            <p><hx-tag [severity]="card.severity" [icon]="card.icon" [value]="card.result" /></p>
            <p class="bound">{{ card.target }}</p>
            @if (card.releases) {
              <p class="releases">{{ card.releases }}</p>
            }
          </div>
        </hx-stat-card>
      }
    </div>
  `,
})
export class TargetSection {
  readonly targets = input.required<TargetCard[]>();
}
