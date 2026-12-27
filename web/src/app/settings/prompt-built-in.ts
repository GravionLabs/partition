import { ChangeDetectionStrategy, Component, computed, input } from '@angular/core';
import { HxMessage } from '@gravionlabs/helix-ui';
import type { ReadPrompt } from '../data/read-prompts';
import { PromptDiff } from './prompt-diff';

/** A stored text against the built-in one, and whether that changed since it was stored. */
@Component({
  selector: 'app-prompt-built-in',
  imports: [HxMessage, PromptDiff],
  changeDetection: ChangeDetectionStrategy.OnPush,
  styles: `
    h4 {
      margin: var(--h-space-4) 0 var(--h-space-2);
      font-size: var(--h-font-size-md);
    }
    hx-message {
      display: block;
      margin-bottom: var(--h-space-2);
    }
  `,
  template: `
    @if (stored(); as text) {
      <h4>Compared with the built-in text</h4>
      @if (prompt().default_changed) {
        <hx-message severity="warn">
          The built-in text changed after this text was stored. Look whether the stored one still
          fits.
        </hx-message>
      } @else if (prompt().default_changed === undefined) {
        <p>
          This text was stored by a version that did not record the built-in one, so it is not known
          whether that changed since.
        </p>
      }
      @if (text === prompt().default) {
        <p>The stored text is the built-in one.</p>
      } @else {
        <app-prompt-diff
          label="Stored text against the built-in one"
          [before]="prompt().default ?? ''"
          [after]="text"
        />
      }
    }
  `,
})
export class PromptBuiltIn {
  readonly prompt = input.required<ReadPrompt>();
  protected readonly stored = computed(() =>
    this.prompt().source === 'stored' ? this.prompt().texts[0]?.text : undefined,
  );
}
