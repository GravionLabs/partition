import { ChangeDetectionStrategy, Component } from '@angular/core';
import { DocLink } from '../doc-link';
import { fileKeys } from './worker-values';

/** The keys that are not offered in the settings, and where they are described. */
@Component({
  selector: 'app-worker-file-keys',
  imports: [DocLink],
  changeDetection: ChangeDetectionStrategy.OnPush,
  styles: `
    :host {
      display: block;
      overflow-wrap: anywhere;
    }
  `,
  template: `
    <p>
      These keys stay in <code>worker.yaml</code> on the machine of the worker:
      @for (key of keys; track key; let last = $last) {
        <code>{{ key }}</code>{{ last ? '.' : ', ' }}
      }
      The token has a file of its own. See the
      <app-doc-link
        name="docs/worker.md"
        section="configuration"
        label="documentation of worker.yaml"
      />.
    </p>
  `,
})
export class WorkerFileKeys {
  protected readonly keys = fileKeys;
}
