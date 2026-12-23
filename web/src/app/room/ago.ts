import { ChangeDetectionStrategy, Component, computed, input } from '@angular/core';
import { exact, relative } from './time';

/** A relative time; the exact one shows on hover and is read by screen readers. */
@Component({
  selector: 'app-ago',
  changeDetection: ChangeDetectionStrategy.OnPush,
  styles: `
    .read {
      position: absolute;
      width: 1px;
      height: 1px;
      overflow: hidden;
      clip-path: inset(50%);
      white-space: nowrap;
    }
  `,
  template: `<time [attr.datetime]="at()" [title]="full()">
    <span aria-hidden="true">{{ short() }}</span>
    <span class="read">{{ short() }}, {{ full() }}</span>
  </time>`,
})
export class Ago {
  readonly at = input.required<string>();
  /** The time it is now, in milliseconds. */
  readonly now = input.required<number>();
  protected readonly short = computed(() => relative(Date.parse(this.at()), this.now()));
  protected readonly full = computed(() => exact(Date.parse(this.at())));
}
