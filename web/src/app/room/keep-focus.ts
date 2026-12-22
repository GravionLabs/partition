import { DOCUMENT } from '@angular/common';
import { afterEveryRender, DestroyRef, Directive, ElementRef, inject } from '@angular/core';

/**
 * Keeps the focus on an item while the lists change: a row that is moved in the
 * page, or leaves its list for another, loses the focus by itself. The row is
 * named by its data-key. The page does not scroll for it.
 */
@Directive({ selector: '[appKeepFocus]' })
export class KeepFocus {
  private readonly document = inject(DOCUMENT);
  private key: string | null = null;

  constructor() {
    const host: HTMLElement = inject(ElementRef).nativeElement;
    // Only the person takes the focus away: to another element, or with the pointer.
    const follow = (event: Event) => {
      const row = (event.target as Element).closest?.('[data-key]');
      this.key = row && host.contains(row) ? row.getAttribute('data-key') : null;
    };
    this.document.addEventListener('focusin', follow);
    this.document.addEventListener('pointerdown', follow);
    inject(DestroyRef).onDestroy(() => {
      this.document.removeEventListener('focusin', follow);
      this.document.removeEventListener('pointerdown', follow);
    });
    afterEveryRender(() => {
      const active = this.document.activeElement;
      if (this.key === null || (active && active !== this.document.body)) {
        return;
      }
      [...host.querySelectorAll<HTMLElement>('[data-key]')]
        .find((row) => row.getAttribute('data-key') === this.key)
        ?.focus({ preventScroll: true });
    });
  }
}
