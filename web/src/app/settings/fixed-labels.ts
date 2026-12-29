import { ChangeDetectionStrategy, Component } from '@angular/core';
import { HxTable } from '@gravionlabs/helix-ui';
import { fixedLabels } from './labels';

/** The labels with a fixed name and what each is for, read-only. */
@Component({
  selector: 'app-fixed-labels',
  imports: [HxTable],
  changeDetection: ChangeDetectionStrategy.OnPush,
  styles: `
    :host {
      display: block;
      min-width: 0;
      overflow-wrap: anywhere;
      container-type: inline-size;
    }
    h3 {
      margin: var(--h-space-4) 0 var(--h-space-1);
      font-size: var(--h-font-size-sm);
    }
    table {
      width: 100%;
    }
    th[scope='row'] {
      text-align: start;
      white-space: nowrap;
    }
    /* In a narrow view a label is a block. */
    @container (max-width: 40rem) {
      table,
      tbody,
      tr,
      td,
      th[scope='row'] {
        display: block;
        text-align: start;
        white-space: normal;
      }
      thead {
        display: none;
      }
      th[scope='row'] {
        border-block-end: none;
      }
    }
  `,
  template: `
    <h3>Labels with a fixed name</h3>
    <p>
      Whatever the accept label is, an issue also needs the ready mark for its current text (<code
        >partition issue ready</code
      >).
    </p>
    <table hx-table size="small" aria-label="Labels with a fixed name">
      <thead>
        <tr>
          <th scope="col">Label</th>
          <th scope="col">What it does</th>
        </tr>
      </thead>
      <tbody>
        @for (label of labels; track label.name) {
          <tr>
            <th scope="row">
              <code>{{ label.name }}</code>
            </th>
            <td>{{ label.use }}</td>
          </tr>
        }
      </tbody>
    </table>
  `,
})
export class FixedLabels {
  protected readonly labels = fixedLabels;
}
