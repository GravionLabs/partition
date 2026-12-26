import { ChangeDetectionStrategy, Component } from '@angular/core';
import { DocLink } from '../doc-link';

/** Where flows are changed: the pages of the flows only show them. */
@Component({
  selector: 'app-changed-in',
  imports: [DocLink],
  changeDetection: ChangeDetectionStrategy.OnPush,
  styles: `
    :host {
      display: block;
      margin-bottom: var(--h-space-4);
      color: var(--h-text-muted-color);
    }
  `,
  template: `Flows are changed in <code>partition.yaml</code>, not here:
    <app-doc-link name="docs/configuration.md" label="documentation of the file" />.`,
})
export class ChangedIn {}
