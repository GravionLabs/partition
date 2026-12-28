import { ChangeDetectionStrategy, Component, computed, input } from '@angular/core';
import { changedLines } from './line-diff';

/** What changed between two texts, line by line; a sign and a word say it beside the color. */
@Component({
  selector: 'app-prompt-diff',
  changeDetection: ChangeDetectionStrategy.OnPush,
  styles: `
    ol {
      margin: 0;
      padding: 0;
      list-style: none;
      max-height: 20rem;
      overflow: auto;
      font-family: var(--h-font-family-mono, monospace);
      font-size: var(--h-font-size-sm);
      white-space: pre-wrap;
      overflow-wrap: anywhere;
    }
    .added {
      background: color-mix(in srgb, var(--h-green-500) 20%, transparent);
    }
    .removed {
      background: color-mix(in srgb, var(--h-red-500) 20%, transparent);
    }
    .spoken {
      position: absolute;
      width: 1px;
      height: 1px;
      overflow: hidden;
      clip-path: inset(50%);
    }
    .skipped {
      color: var(--h-text-muted-color);
    }
  `,
  template: `
    <ol [attr.aria-label]="label()">
      @for (line of lines(); track $index) {
        @if (line) {
          <li [class]="line.kind">
            <span aria-hidden="true">{{ signs[line.kind] }} </span><span class="spoken"
              >{{ words[line.kind] }} </span
            >{{ line.text }}
          </li>
        } @else {
          <li class="skipped">…</li>
        }
      }
    </ol>
  `,
})
export class PromptDiff {
  readonly before = input.required<string>();
  readonly after = input.required<string>();
  readonly label = input('What changed');
  protected readonly lines = computed(() => changedLines(this.before(), this.after()));
  protected readonly signs = { same: ' ', added: '+', removed: '-' };
  protected readonly words = { same: '', added: 'Added:', removed: 'Removed:' };
}
