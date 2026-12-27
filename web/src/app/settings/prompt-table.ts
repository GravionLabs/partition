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
      overflow-x: auto;
      overflow-wrap: normal;
    }
    h3 {
      margin: var(--h-space-4) 0 var(--h-space-2);
      font-size: var(--h-font-size-lg);
    }
    .when {
      font-weight: normal;
      font-size: var(--h-font-size-sm);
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
                {{ p.part?.yields ? 'The text of ' + p.part?.replaces : sources[p.source] }}
                @if (p.default_changed) {
                  (the built-in text changed since)
                }
              </td>
              <td>
                @if (p.at) {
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
