import { ChangeDetectionStrategy, Component } from '@angular/core';
import { fileKeys, workerDocs } from './worker-values';

/** The keys that are not offered in the settings, and where they are described. */
@Component({
  selector: 'app-worker-file-keys',
  changeDetection: ChangeDetectionStrategy.OnPush,
  styles: `
    :host {
      display: block;
      overflow-wrap: anywhere;
    }
    a {
      text-decoration: underline;
    }
  `,
  template: `
    <p>
      These keys stay in <code>worker.yaml</code> on the machine of the worker:
      @for (key of keys; track key; let last = $last) {
        <code>{{ key }}</code>{{ last ? '.' : ', ' }}
      }
      The token has a file of its own. See the
      <a [href]="docs" target="_blank" rel="noopener">documentation of worker.yaml</a>.
    </p>
  `,
})
export class WorkerFileKeys {
  protected readonly keys = fileKeys;
  protected readonly docs = workerDocs;
}
