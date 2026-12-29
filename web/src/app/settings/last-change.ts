import { ChangeDetectionStrategy, Component, input } from '@angular/core';
import type { ReadSetting } from '../data/read';
import { Ago } from '../room/ago';

/** Who changed a setting last and when, as one line. */
@Component({
  selector: 'app-last-change',
  imports: [Ago],
  changeDetection: ChangeDetectionStrategy.OnPush,
  styles: `
    :host {
      display: block;
      margin-block: var(--h-space-2);
      color: var(--h-text-muted-color);
    }
  `,
  template: `
    @if (setting().at; as at) {
      Changed by {{ setting().by }}, <app-ago [at]="at" [now]="now()" />
    } @else {
      Never changed
    }
  `,
})
export class LastChange {
  readonly setting = input.required<ReadSetting>();
  /** The time it is now, in milliseconds. */
  readonly now = input.required<number>();
}
