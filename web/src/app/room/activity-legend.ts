import { booleanAttribute, ChangeDetectionStrategy, Component, input } from '@angular/core';

/** Names the colors and the hatching of the lines of the time grid. */
@Component({
  selector: 'app-activity-legend',
  changeDetection: ChangeDetectionStrategy.OnPush,
  styles: `
    ul {
      display: flex;
      flex-wrap: wrap;
      gap: var(--h-space-1) var(--h-space-4);
      margin: 0;
      padding: 0;
      list-style: none;
      font-size: 0.875rem;
    }
    li {
      display: flex;
      align-items: center;
      gap: var(--h-space-1);
    }
    .swatch {
      width: 0.75rem;
      height: 0.75rem;
      forced-color-adjust: none;
    }
    .merged {
      background: var(--h-text-color);
    }
    .hatched {
      background: repeating-linear-gradient(
        45deg,
        transparent 0 2px,
        var(--h-text-muted-color) 2px 3px,
        transparent 3px 5px
      );
      border: 1px solid var(--h-content-border-color);
    }
    .red {
      background: var(--h-badge-danger-background);
    }
    .person {
      background: var(--h-badge-warn-background);
    }
  `,
  template: `
    <ul aria-label="Legend">
      <li><span class="swatch merged" aria-hidden="true"></span>Merged</li>
      @if (idle()) {
        <li><span class="swatch hatched" aria-hidden="true"></span>Idle (hatched)</li>
      }
      <li><span class="swatch red" aria-hidden="true"></span>Red base</li>
      <li><span class="swatch person" aria-hidden="true"></span>Needs a person</li>
    </ul>
  `,
})
export class ActivityLegend {
  /** Whether the lines hatch an idle time: those of a repository do not. */
  readonly idle = input(false, { transform: booleanAttribute });
}
