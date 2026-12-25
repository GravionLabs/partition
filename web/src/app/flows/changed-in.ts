import { ChangeDetectionStrategy, Component } from '@angular/core';

export const flowDocs = 'https://gravionlabs.github.io/partition/configuration';

/** Where flows are changed: the pages of the flows only show them. */
@Component({
  selector: 'app-changed-in',
  changeDetection: ChangeDetectionStrategy.OnPush,
  styles: `
    :host {
      display: block;
      margin-bottom: var(--h-space-4);
      color: var(--h-text-muted-color);
    }
    a {
      color: var(--h-primary-color);
      /* In a sentence, and near the color of its text. */
      text-decoration: underline;
    }
  `,
  template: `Flows are changed in <code>partition.yaml</code>, not here:
    <a [href]="docs" target="_blank" rel="noopener noreferrer">documentation of the file</a>.`,
})
export class ChangedIn {
  protected readonly docs = flowDocs;
}
