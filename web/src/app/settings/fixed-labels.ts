import { ChangeDetectionStrategy, Component } from '@angular/core';
import { fixedLabels } from './labels';

/** The labels whose name no setting changes, with what each is for. */
@Component({
  selector: 'app-fixed-labels',
  changeDetection: ChangeDetectionStrategy.OnPush,
  styles: `
    h3 {
      margin: var(--h-space-4) 0 var(--h-space-1);
      font-size: var(--h-font-size-sm);
    }
    dt {
      margin-top: var(--h-space-2);
      font-weight: 600;
    }
    dd {
      margin: 0;
    }
  `,
  template: `
    <h3>Labels with a fixed name</h3>
    <p>
      Whatever the accept label is, an issue also needs the ready mark for its current text
      (<code>partition issue ready</code>).
    </p>
    <dl>
      @for (label of fixedLabels; track label.name) {
        <dt>
          <code>{{ label.name }}</code>
        </dt>
        <dd>{{ label.use }}</dd>
      }
    </dl>
  `,
})
export class FixedLabels {
  protected readonly fixedLabels = fixedLabels;
}
