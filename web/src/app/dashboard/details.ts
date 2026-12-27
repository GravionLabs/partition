import { inject, signal } from '@angular/core';
import { FOLDS_STORAGE } from '../room/folds';

export const detailsKey = 'partition.dashboard.details';

/**
 * Whether the cards of the dashboard show their details: off at first, kept in this browser; call it
 * in an injection context.
 */
export function injectDetails() {
  const storage = inject(FOLDS_STORAGE);
  let kept = false;
  try {
    kept = storage?.getItem(detailsKey) === 'true';
  } catch {
    // A blocked storage: off.
  }
  const on = signal(kept);
  return {
    on: on.asReadonly(),
    set: (value: boolean) => {
      on.set(value);
      try {
        storage?.setItem(detailsKey, String(value));
      } catch {
        // A full or blocked storage: the choice holds until the page is left.
      }
    },
  };
}
