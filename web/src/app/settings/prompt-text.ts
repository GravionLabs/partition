import { ChangeDetectionStrategy, Component, computed, input, output } from '@angular/core';
import { HxButton, HxForm } from '@gravionlabs/helix-ui';
import type { ReadPrompt } from '../data/read-prompts';
import { PromptEditor } from './prompt-editor';
import { lacking } from './prompt-names';
import { current, heldBy, sources } from './prompt-texts';

/**
 * The text of a prompt in force, in an editor that changes it for who may. Of several texts of the
 * configuration the first is in the editor, and the others stand below to be read.
 */
@Component({
  selector: 'app-prompt-text',
  imports: [HxButton, HxForm, PromptEditor],
  changeDetection: ChangeDetectionStrategy.OnPush,
  styles: `
    :host,
    form {
      display: flex;
      flex: 1 0 auto;
      flex-direction: column;
      gap: var(--h-space-2);
      min-width: 0;
    }
    h4,
    p {
      margin: 0;
    }
    h4 {
      font-size: var(--h-font-size-sm);
    }
    p {
      color: var(--h-text-muted-color);
    }
    /* It takes the height that is left, and its text scrolls within it. */
    app-prompt-editor {
      flex: 1 0 14rem;
      height: 14rem;
    }
    .lacks {
      color: var(--h-tag-warn-color);
    }
    .refused {
      color: var(--h-tag-danger-color);
    }
    p:empty {
      display: none;
    }
    /* The danger red of the theme has too little contrast as text on a light page. */
    .actions {
      --h-button-outlined-danger-color: var(--h-tag-danger-color);
      display: flex;
      flex-wrap: wrap;
      gap: var(--h-space-2);
    }
  `,
  template: `
    <form
      hxForm
      novalidate
      [attr.aria-label]="'Text of ' + prompt().role"
      (submit)="$event.preventDefault(); mayChange() && save.emit()"
    >
      <h4>{{ title() }}</h4>
      <!-- An editor of its own for each prompt: undo never brings the text of another one. -->
      @for (role of [prompt().role]; track role) {
        <app-prompt-editor
          class="own"
          [label]="'Prompt of ' + role"
          [placeholders]="prompt().placeholders"
          [readOnly]="!mayChange()"
          [invalid]="!!refused()"
          [describedby]="mayChange() ? 'prompt-needs' : ''"
          [text]="text()"
          (textChange)="edited.emit($event)"
        />
      }
      @if (mayChange()) {
        <div id="prompt-needs">
          <p>{{ needs() }}</p>
          <p class="lacks" role="status">{{ lacks() }}</p>
        </div>
        <p class="refused" role="alert">{{ refused() }}</p>
        <div class="actions">
          <button hx-button type="submit" [loading]="sending()">Save prompt</button>
          @if (prompt().source === 'stored') {
            <button
              hx-button
              variant="outlined"
              severity="danger"
              type="button"
              (click)="remove.emit()"
            >
              Remove stored prompt
            </button>
          }
        </div>
      }
    </form>
    @if (others().length) {
      <p>The configuration has several texts in force. A stored text is used instead of all.</p>
      @for (t of others(); track $index) {
        <h4>{{ heldBy(t) }}</h4>
        <app-prompt-editor
          [label]="heldBy(t)"
          [placeholders]="prompt().placeholders"
          [readOnly]="true"
          [text]="t.text"
        />
      }
    }
  `,
})
export class PromptText {
  readonly prompt = input.required<ReadPrompt>();
  /** What the editor holds: what was typed, else the text in force. */
  readonly text = input.required<string>();
  readonly mayChange = input.required<boolean>();
  /** Why the dispatcher refused the text. */
  readonly refused = input('');
  readonly sending = input(false);
  readonly edited = output<string>();
  readonly save = output<void>();
  readonly remove = output<void>();

  protected readonly heldBy = heldBy;
  protected readonly others = computed(() => this.prompt().texts.slice(1));
  protected readonly title = computed(() => {
    const p = this.prompt();
    const held = p.texts.length ? heldBy(p.texts[0]) : sources[p.source];
    return this.text() === current(p) ? held : `${held}, changed here and not saved`;
  });
  /** What a stored text needs, or it is refused. */
  protected readonly needs = computed(() => {
    const { placeholders, fields } = this.prompt();
    const holds = `It must hold ${placeholders.join(', ') || 'no placeholder'}`;
    return fields?.length
      ? `${holds} and name these fields of the result in quotes or backticks: ${fields.join(', ')}.`
      : `${holds}.`;
  });
  protected readonly lacks = computed(() => {
    const { placeholders, fields } = this.prompt();
    const missing = lacking(this.text(), placeholders, fields);
    return [
      missing.placeholders.length ? `The text lacks ${missing.placeholders.join(', ')}.` : '',
      missing.fields.length
        ? `The text does not name the fields ${missing.fields.join(', ')}.`
        : '',
    ]
      .filter(Boolean)
      .join(' ');
  });
}
