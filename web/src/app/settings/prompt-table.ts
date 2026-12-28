import { ChangeDetectionStrategy, Component, input, output } from '@angular/core';
import { HxButton, HxTable } from '@gravionlabs/helix-ui';
import type { ReadPrompt } from '../data/read-prompts';
import { Ago } from '../room/ago';

/** Where the text in force is from. */
export const sources: Record<ReadPrompt['source'], string> = {
  default: 'Default',
  file: 'File of the configuration',
  stored: 'Stored text',
};

/** Prompts by name, with what is in force and who changed it last; a name opens its prompt. */
@Component({
  selector: 'app-prompt-table',
  imports: [Ago, HxButton, HxTable],
  changeDetection: ChangeDetectionStrategy.OnPush,
  styles: `
    :host {
      display: block;
      min-width: 0;
      /* A name or a word is not broken apart while there are columns. */
      overflow-wrap: normal;
      container-type: inline-size;
    }
    table {
      width: 100%;
    }
    h3 {
      margin: var(--h-space-4) 0 var(--h-space-2);
      font-size: var(--h-font-size-md);
    }
    .when {
      font-weight: normal;
      font-size: var(--h-font-size-sm);
      color: var(--h-text-muted-color);
    }
    .label {
      display: none;
      margin-inline-end: var(--h-space-2);
      color: var(--h-text-muted-color);
    }
    /* In a narrow view a prompt is a block, and each cell says what it is. */
    @container (max-width: 40rem) {
      table,
      tbody,
      tr,
      td,
      th[scope='row'] {
        display: block;
        text-align: start;
        overflow-wrap: anywhere;
      }
      thead,
      td:empty {
        display: none;
      }
      .label {
        display: inline;
      }
    }
  `,
  template: `
    @if (prompts().length) {
      <h3>{{ heading() }}</h3>
      <table hx-table size="small" [attr.aria-label]="heading()">
        <thead>
          <tr>
            <th scope="col">Name</th>
            <th scope="col">In force</th>
            <th scope="col">Last change</th>
          </tr>
        </thead>
        <tbody>
          @for (p of prompts(); track p.role) {
            <tr>
              <th scope="row">
                <button
                  hx-button
                  severity="secondary"
                  size="small"
                  type="button"
                  [attr.aria-pressed]="p.role === selected()"
                  (click)="picked.emit(p.role)"
                >
                  {{ p.role }}
                </button>
                @if (p.part; as part) {
                  <div class="when">{{ part.roles.join(', ') }}: {{ part.when }}</div>
                }
              </th>
              <td>
                <span class="label">In force</span>
                {{ p.part?.yields ? 'The text of ' + p.part?.replaces : sources[p.source] }}
                @if (p.default_changed) {
                  (the built-in text changed since)
                }
              </td>
              <td>
                @if (p.at) {
                  <span class="label">Last change</span>
                  {{ p.by }}, <app-ago [at]="p.at" [now]="now()" />
                }
              </td>
            </tr>
          }
        </tbody>
      </table>
    }
  `,
})
export class PromptTable {
  readonly heading = input.required<string>();
  readonly prompts = input.required<ReadPrompt[]>();
  readonly selected = input.required<string>();
  readonly now = input.required<number>();
  readonly picked = output<string>();
  protected readonly sources = sources;
}
