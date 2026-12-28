import { ChangeDetectionStrategy, Component, computed, input } from '@angular/core';
import type { Tone, Way } from './figures';

/**
 * The change of a figure against the period before, or of today against the period. Its color is that of the arrow and of the
 * first word, which says the same without it (docs/STYLEGUIDE.md).
 */
@Component({
  selector: 'app-change-line',
  changeDetection: ChangeDetectionStrategy.OnPush,
  styles: `
    .better {
      color: var(--h-tag-success-color);
    }
    .worse {
      color: var(--h-tag-danger-color);
    }
  `,
  template: `
    <span [class]="tone() ?? ''"
      >@if (way()) {<i [class]="'pi pi-arrow-' + way()" aria-hidden="true"></i>&ngsp;}{{ parts()[0] }}</span
    >{{ parts()[1] }}
  `,
})
export class ChangeLine {
  readonly change = input.required<string>();
  readonly way = input<Way>();
  readonly tone = input<Tone>();
  /** The word that has the color, and the rest of the sentence. */
  protected readonly parts = computed(() => {
    const change = this.change();
    const end = this.tone() ? change.indexOf(':') : change.length;
    return [change.slice(0, end), change.slice(end)];
  });
}
