import {
  afterNextRender,
  ChangeDetectionStrategy,
  Component,
  DestroyRef,
  ElementRef,
  inject,
  input,
  signal,
} from '@angular/core';
import { EditorView } from '@codemirror/view';
import { HxDiffView } from '@gravionlabs/helix-code';
import { HxButton } from '@gravionlabs/helix-ui';
import { markdownOnly, markdownPath } from './prompt-markdown';

/**
 * What changed between two texts: side by side, or in one column where there is little room.
 *
 * hx-diff-view takes no nonce. CodeMirror keeps its styles in one element of the document, which
 * the editor of the text made with the nonce (prompt-editor.ts), so an editor has to be there first.
 */
@Component({
  selector: 'app-prompt-diff',
  imports: [HxButton, HxDiffView],
  providers: [markdownOnly],
  changeDetection: ChangeDetectionStrategy.OnPush,
  styles: `
    :host {
      display: block;
      min-width: 0;
    }
    /* The green of Helix behind an added word is too light in the dark theme: 4.48 to 1. */
    :host-context(.app-dark) {
      --hx-diff-added-mark: color-mix(in srgb, var(--h-green-400) 28%, transparent);
    }
    /* Helix has no input to wrap the lines of a difference; CodeMirror reads this from the style. */
    :host hx-diff-view ::ng-deep .cm-content {
      flex-shrink: 1;
      min-width: 0;
      white-space: break-spaces;
      word-break: break-word;
      overflow-wrap: anywhere;
    }
    /* What Helix folds is a button without a place for Tab. It stands as a mark, and the button below
       opens it for everybody. */
    :host hx-diff-view ::ng-deep .cm-collapsedLines {
      visibility: hidden;
      pointer-events: none;
    }
    :host hx-diff-view ::ng-deep .cm-collapsedLines::before {
      visibility: visible;
      content: '…';
    }
    button {
      margin-top: var(--h-space-1);
    }
  `,
  template: `
    <hx-diff-view
      layout="auto"
      [path]="path"
      [aria-label]="label()"
      [original]="before()"
      [modified]="after()"
      [collapseUnchanged]="!all()"
    />
    <button
      hx-button
      variant="text"
      severity="secondary"
      size="small"
      type="button"
      (click)="all.set(!all())"
    >
      {{ all() ? 'Show only what changed' : 'Show the whole text' }}
    </button>
  `,
})
export class PromptDiff {
  readonly before = input.required<string>();
  readonly after = input.required<string>();
  readonly label = input('What changed');
  /** Whether the lines that did not change are shown too. */
  protected readonly all = signal(false);
  protected readonly path = markdownPath;

  constructor() {
    const host = inject<ElementRef<HTMLElement>>(ElementRef).nativeElement;
    const destroyed = inject(DestroyRef);
    afterNextRender(() => {
      if (typeof ResizeObserver === 'undefined') {
        return;
      }
      // CodeMirror passes over a new width within 75 ms of a change, such as that by the scrollbar
      // of a dialog that opens, and its line numbers would stand beside other lines.
      let later: ReturnType<typeof setTimeout> | undefined;
      const observer = new ResizeObserver(() => {
        clearTimeout(later);
        later = setTimeout(() => {
          for (const editor of host.querySelectorAll<HTMLElement>('.cm-editor')) {
            EditorView.findFromDOM(editor)?.requestMeasure();
          }
        }, 100);
      });
      observer.observe(host);
      destroyed.onDestroy(() => {
        observer.disconnect();
        clearTimeout(later);
      });
    });
  }
}
