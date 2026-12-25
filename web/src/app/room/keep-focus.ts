import { DOCUMENT } from '@angular/common';
import { afterEveryRender, DestroyRef, Directive, ElementRef, inject } from '@angular/core';

const controls = (row: Element) => [...row.querySelectorAll<HTMLElement>('a[href], button, summary')];

/**
 * Keeps the focus on an item while the lists change: a row that is moved in the
 * page, or leaves its list for another, loses the focus by itself. The row is
 * named by its data-key; in a row of several controls, such as a choice, the
 * focus goes back to the same one. The page does not scroll for it.
 */
@Directive({ selector: '[appKeepFocus]' })
export class KeepFocus {
  private readonly document = inject(DOCUMENT);
  private key: string | null = null;
  /** Which control of the row, -1 for the row itself. */
  private at = -1;

  constructor() {
    const host: HTMLElement = inject(ElementRef).nativeElement;
    // Only the person takes the focus away: to another element, or with the pointer.
    const follow = (event: Event) => {
      const row = (event.target as Element).closest?.('[data-key]');
      this.key = row && host.contains(row) ? row.getAttribute('data-key') : null;
      this.at = row ? controls(row).indexOf(event.target as HTMLElement) : -1;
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
      const row = [...host.querySelectorAll<HTMLElement>('[data-key]')].find(
        (r) => r.getAttribute('data-key') === this.key,
      );
      if (row) {
        (controls(row)[this.at] ?? row).focus({ preventScroll: true });
      }
    });
  }
}
