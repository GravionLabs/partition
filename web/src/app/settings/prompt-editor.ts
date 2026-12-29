import {
  ChangeDetectionStrategy,
  Component,
  computed,
  CSP_NONCE,
  inject,
  input,
  model,
} from '@angular/core';
import type { Extension } from '@codemirror/state';
import { Decoration, EditorView } from '@codemirror/view';
import { HxCodeEditor } from '@gravionlabs/helix-code';
import { markdownOnly, markdownPath } from './prompt-markdown';
import { placesOf } from './prompt-names';

const placeholder = Decoration.mark({ class: 'prompt-placeholder' });

const look = EditorView.theme({
  // The ring of Helix is a class CodeMirror sets later; this one is there with the focus.
  '.cm-scroller:focus-within': {
    outline: '2px solid var(--h-primary-color)',
    outlineOffset: '-2px',
  },
  '.prompt-placeholder': {
    borderRadius: 'var(--h-border-radius-sm)',
    outline: '1px solid var(--h-primary-color)',
    background: 'color-mix(in srgb, var(--h-primary-color) 12%, transparent)',
    fontWeight: '600',
  },
});

/** Marks the placeholders of a prompt, and no other name in braces. */
function marks(names: readonly string[]): Extension {
  return EditorView.decorations.compute(['doc'], (state) =>
    Decoration.set(
      placesOf(state.doc.toString(), names).map(({ from, to }) => placeholder.range(from, to)),
    ),
  );
}

/** The text of a prompt as Markdown with its placeholders marked, to read or to change. */
@Component({
  selector: 'app-prompt-editor',
  imports: [HxCodeEditor],
  providers: [markdownOnly],
  changeDetection: ChangeDetectionStrategy.OnPush,
  styles: `
    :host {
      display: block;
      min-width: 0;
    }
    hx-code-editor {
      box-sizing: border-box;
      height: 100%;
    }
  `,
  template: `
    <hx-code-editor
      lineWrapping
      [path]="path"
      [aria-label]="label()"
      [readOnly]="readOnly()"
      [invalid]="invalid()"
      [extensions]="extensions()"
      [(value)]="text"
    />
  `,
})
export class PromptEditor {
  readonly text = model.required<string>();
  readonly label = input.required<string>();
  /** The placeholders to mark, with their braces. */
  readonly placeholders = input.required<readonly string[]>();
  readonly readOnly = input(false);
  readonly invalid = input(false);
  /** The id of what describes the editor. */
  readonly describedby = input('');

  protected readonly path = markdownPath;
  private readonly nonce = inject(CSP_NONCE, { optional: true }) ?? '';
  /** Every read of the prompts brings a new list of the same names. */
  private readonly names = computed(() => this.placeholders(), {
    equal: (a, b) => a.join() === b.join(),
  });
  protected readonly extensions = computed((): Extension[] => {
    const id = this.describedby();
    return [
      // The styles of the editor are allowed by the nonce of the page alone (internal/web).
      EditorView.cspNonce.of(this.nonce),
      look,
      marks(this.names()),
      // It can be focused without the attribute too, but the accessibility check asks for one.
      EditorView.contentAttributes.of({ tabindex: '0', ...(id && { 'aria-describedby': id }) }),
    ];
  });
}
