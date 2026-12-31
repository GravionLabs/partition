import { ChangeDetectionStrategy, Component, computed, inject, input } from '@angular/core';
import { Docs } from './data/docs';
import { handoverSentences } from './room/reason';

/**
 * "What can I do?" of a handover: the section of its code in the guide for handed-over items, and
 * the top of the guide without a code the app knows. Nothing when the links are off.
 */
@Component({
  selector: 'app-handover-help',
  changeDetection: ChangeDetectionStrategy.OnPush,
  styles: `
    :host {
      display: block;
      font-size: var(--h-font-size-sm);
    }
    a {
      display: inline-block;
      padding: 0.25rem 0;
      color: var(--h-primary-color);
      text-decoration: underline;
    }
    a:focus-visible {
      outline: 2px solid var(--h-primary-color);
      outline-offset: 2px;
    }
  `,
  template: `
    @if (href(); as href) {
      <a [href]="href" target="_blank" rel="noopener" [attr.aria-label]="label() || null"
        >What can I do?</a
      >
    }
  `,
})
export class HandoverHelp {
  readonly code = input<string>();
  /** The name of the link where "What can I do?" alone does not say of what; it begins with it. */
  readonly label = input('');

  private readonly docs = inject(Docs);
  protected readonly href = computed(() => {
    const code = this.code();
    return this.docs.url(
      'handover',
      code && Object.hasOwn(handoverSentences, code) ? code : '',
    );
  });
}
