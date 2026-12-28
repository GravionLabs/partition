import { DestroyRef, inject, Injectable } from '@angular/core';

/**
 * What the pages keep unsaved outside of their fields. A field may be gone, or be empty again, while
 * its page still holds what was typed there, so whoever is about to reload the page asks here too.
 */
@Injectable({ providedIn: 'root' })
export class Drafts {
  private readonly kept = new Set<() => boolean>();

  /** Asks `unsaved` from now on; call the result to stop. */
  add(unsaved: () => boolean): () => void {
    this.kept.add(unsaved);
    return () => this.kept.delete(unsaved);
  }

  /** Whether a page holds something unsaved now. */
  any(): boolean {
    return [...this.kept].some((unsaved) => unsaved());
  }
}

/** Says for as long as the caller lives whether it holds a draft. Call it in an injection context. */
export function injectDraft(unsaved: () => boolean): void {
  inject(DestroyRef).onDestroy(inject(Drafts).add(unsaved));
}
