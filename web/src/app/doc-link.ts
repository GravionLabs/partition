import { NgTemplateOutlet } from '@angular/common';
import { ChangeDetectionStrategy, Component, computed, inject, input } from '@angular/core';
import { Docs } from './data/docs';

/**
 * A document of partition named in a text: a link to its page, and the name alone when the links
 * are off. The test of site/ reads `name` and `section` from the sources, so write both as text.
 */
@Component({
  selector: 'app-doc-link',
  imports: [NgTemplateOutlet],
  changeDetection: ChangeDetectionStrategy.OnPush,
  styles: `
    a {
      color: var(--h-primary-color);
      text-decoration: underline;
    }
  `,
  template: `
    <ng-template #words>
      @if (label()) {
        {{ label() }}
      } @else {
        <code>{{ name() }}</code>
      }
    </ng-template>
    @if (href(); as href) {
      <a [href]="href" target="_blank" rel="noopener"><ng-container [ngTemplateOutlet]="words" /></a>
    } @else {
      <ng-container [ngTemplateOutlet]="words" />
    }
  `,
})
export class DocLink {
  /** The file of the document, as `docs/worker.md`. */
  readonly name = input.required<string>();
  readonly section = input('');
  /** The words of the link; without them the name of the file. */
  readonly label = input('');

  private readonly docs = inject(Docs);
  protected readonly href = computed(() =>
    this.docs.url(this.name().replace(/^docs\/|\.md$/g, ''), this.section()),
  );
}
