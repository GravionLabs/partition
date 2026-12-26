import { DestroyRef, inject, signal, type Signal } from "@angular/core";

/** From this width on the page draws the diagram; below, the bar. */
export const wideFrom = "(min-width: 48rem)";

/** Whether the page is wide enough for the diagram; call it in an injection context. */
export function injectWide(): Signal<boolean> {
  const query = globalThis.matchMedia?.(wideFrom);
  const wide = signal(!!query?.matches);
  if (query) {
    const changed = () => wide.set(query.matches);
    query.addEventListener("change", changed);
    inject(DestroyRef).onDestroy(() =>
      query.removeEventListener("change", changed),
    );
  }
  return wide;
}
