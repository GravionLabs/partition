import { ChangeDetectionStrategy, Component, computed, input } from '@angular/core';
import type { ReadRefined } from '../data/read-open';
import { Ago } from '../room/ago';
import { injectNow } from '../room/page';
import { visible } from './handover';

/** The lines of a difference, with control and invisible characters written out. */
const lines = (changes: string | undefined) =>
  changes
    ? visible(changes)
        .split('\n')
        .map((text) => ({
          text,
          kind: text[0] === '+' ? 'added' : text[0] === '-' ? 'removed' : '',
        }))
    : [];

/**
 * What the last refinement changed of an issue, as the dispatcher worked it out. The lines are
 * shown as text; "+" and "-" say what was added and removed, and the color only repeats it.
 */
@Component({
  selector: 'app-refinement-changes',
  imports: [Ago],
  changeDetection: ChangeDetectionStrategy.OnPush,
  styles: `
    :host {
      display: block;
    }
    p {
      margin: var(--h-space-1) 0;
    }
    pre {
      max-height: 30vh;
      overflow: auto;
      margin: var(--h-space-2) 0;
      padding: var(--h-space-2);
      border: 1px solid var(--h-content-border-color);
      border-radius: var(--h-border-radius-md);
      white-space: pre-wrap;
      overflow-wrap: anywhere;
    }
    pre:focus-visible {
      outline: 2px solid var(--h-primary-color);
      outline-offset: 2px;
    }
    span {
      display: block;
      min-height: 1lh;
      /* Shows what turns the direction of the text as the characters it is written as. */
      unicode-bidi: isolate;
    }
    .added {
      background: color-mix(in srgb, var(--h-primary-color) 14%, transparent);
    }
    .removed {
      background: color-mix(in srgb, var(--h-text-muted-color) 18%, transparent);
    }
  `,
  template: `
    <p>
      <strong>Refined</strong>&ngsp;<app-ago [at]="refined().at" [now]="now()" />.
      @if (refined().split_from; as from) {
        This part was split from #{{ from }}.
      } @else if (!parts().length) {
        The refinement changed nothing of the title and text.
      }
    </p>
    @for (part of parts(); track part.name) {
      <p>Changes of the {{ part.name }}:</p>
      <pre
        tabindex="0"
        [attr.aria-label]="'Changes of the ' + part.name + ' of issue #' + number()"
      >
        @for (line of part.lines; track $index) {<span [class]="line.kind">{{ line.text }}</span>}
      </pre>
    }
  `,
})
export class RefinementChanges {
  readonly refined = input.required<ReadRefined>();
  readonly number = input.required<number>();

  protected readonly now = injectNow();
  protected readonly parts = computed(() => {
    const { title_changes, body_changes } = this.refined();
    return [
      { name: 'title', lines: lines(title_changes) },
      { name: 'text', lines: lines(body_changes) },
    ].filter((part) => part.lines.length);
  });
}
