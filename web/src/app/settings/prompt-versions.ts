import { ChangeDetectionStrategy, Component, input, output, signal } from '@angular/core';
import { HxButton } from '@gravionlabs/helix-ui';
import type { ReadPrompt, ReadPromptVersion } from '../data/read-prompts';
import { Ago } from '../room/ago';
import { PromptBuiltIn } from './prompt-built-in';
import { PromptDiff } from './prompt-diff';
import { before, current, unstored } from './prompt-texts';

/** The stored text against the built-in one, and every version with what it changed. */
@Component({
  selector: 'app-prompt-versions',
  imports: [Ago, HxButton, PromptBuiltIn, PromptDiff],
  changeDetection: ChangeDetectionStrategy.OnPush,
  styles: `
    :host {
      display: block;
    }
    h4 {
      margin: var(--h-space-4) 0 var(--h-space-2);
      font-size: var(--h-font-size-sm);
    }
    ol {
      margin: 0;
      padding: 0;
      list-style: none;
    }
    li {
      margin-bottom: var(--h-space-4);
    }
    summary {
      margin: var(--h-space-1) 0;
    }
  `,
  template: `
    <app-prompt-built-in [prompt]="prompt()" />
    <h4>Stored versions</h4>
    <ol>
      @for (v of prompt().versions; track v.version; let i = $index) {
        <li>
          <strong>Version {{ v.version }}</strong> by {{ v.by }},
          <app-ago [at]="v.at" [now]="now()" />
          @if (v.text === null) {
            : removed the stored text
          }
          <details (toggle)="toggled(v.version, $any($event.target).open)">
            <summary>What changed</summary>
            @if (opened().has(v.version)) {
              <app-prompt-diff
                [label]="'What version ' + v.version + ' changed'"
                [before]="before(prompt(), i)"
                [after]="v.text ?? unstored(prompt())"
              />
            }
          </details>
          @if (mayChange() && v.text !== null && v.text !== current(prompt())) {
            <button
              hx-button
              severity="secondary"
              size="small"
              type="button"
              (click)="restore.emit(v)"
            >
              Bring back version {{ v.version }}
            </button>
          }
        </li>
      } @empty {
        <li>Nobody stored a text for {{ prompt().role }}.</li>
      }
    </ol>
  `,
})
export class PromptVersions {
  readonly prompt = input.required<ReadPrompt>();
  readonly mayChange = input.required<boolean>();
  readonly now = input.required<number>();
  readonly restore = output<ReadPromptVersion>();

  protected readonly before = before;
  protected readonly current = current;
  protected readonly unstored = unstored;
  /** The versions whose change is shown: each is an editor, so only those that are looked at. */
  protected readonly opened = signal<ReadonlySet<number>>(new Set());

  protected toggled(version: number, open: boolean): void {
    this.opened.update((all) => {
      const next = new Set(all);
      if (open) {
        next.add(version);
      } else {
        next.delete(version);
      }
      return next;
    });
  }
}
