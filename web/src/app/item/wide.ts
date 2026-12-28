import { DestroyRef, inject, signal, type Signal } from "@angular/core";

/** From this width on the page draws the diagram; below, the bar. */
export const wideFrom = "(min-width: 48rem)";

/** From this width on the page can show the timeline beside the diagram. */
export const roomyFrom = "(min-width: 64rem)";

/** Whether the window is at least as wide as `from`; call it in an injection context. */
export function injectWide(from = wideFrom): Signal<boolean> {
  const query = globalThis.matchMedia?.(from);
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
