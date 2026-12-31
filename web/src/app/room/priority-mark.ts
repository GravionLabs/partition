import { ChangeDetectionStrategy, Component, input } from '@angular/core';
import { HxTag } from '@gravionlabs/helix-ui';

/** Says in words that an issue is high or low, and which one raises it. */
@Component({
  selector: 'app-priority-mark',
  imports: [HxTag],
  changeDetection: ChangeDetectionStrategy.OnPush,
  styles: `
    :host {
      display: block;
      font-size: var(--h-font-size-sm);
      overflow-wrap: anywhere;
    }
  `,
  template: `
    <hx-tag
      [severity]="priority() === 'high' ? 'warn' : 'secondary'"
      [value]="priority() === 'high' ? 'High priority' : 'Low priority'"
    />
    @if (raisedBy(); as by) {
      <span> raised by {{ by }}</span>
    }
  `,
})
export class PriorityMark {
  readonly priority = input.required<'high' | 'low'>();
  readonly raisedBy = input<string>();
}
