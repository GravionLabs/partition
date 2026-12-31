import { booleanAttribute, ChangeDetectionStrategy, Component, input } from '@angular/core';
import { marks } from './marks';

/** Names the colors and the hatching of the lines of the time grid. */
@Component({
  selector: 'app-activity-legend',
  changeDetection: ChangeDetectionStrategy.OnPush,
  styles: [marks, `
    ul {
      display: flex;
      flex-wrap: wrap;
      gap: var(--h-space-1) var(--h-space-4);
      margin: 0;
      padding: 0;
      list-style: none;
      font-size: var(--h-font-size-sm);
    }
    li {
      display: flex;
      align-items: center;
      gap: var(--h-space-1);
    }
    /* A column of the grid in small: the mark at its place in it. */
    .swatch {
      display: flex;
      flex-direction: column;
      justify-content: flex-end;
      width: 0.75rem;
      height: 0.75rem;
    }
    .swatch > .bar {
      height: 100%;
    }
  `],
  template: `
    <ul class="legend" aria-label="Legend">
      <li><span class="swatch" aria-hidden="true"><span class="bar"></span></span>Merged</li>
      @if (idle()) {
        <li><span class="swatch idle" aria-hidden="true"></span>Idle (hatched)</li>
      }
      <li><span class="swatch" aria-hidden="true"><span class="strip red"></span></span>Red base</li>
      <li>
        <span class="swatch" aria-hidden="true"><span class="strip person"></span></span>Needs a person
      </li>
    </ul>
  `,
})
export class ActivityLegend {
  /** Whether the lines hatch an idle time: those of a repository do not. */
  readonly idle = input(false, { transform: booleanAttribute });
}
