import { DOCUMENT } from '@angular/common';
import { DestroyRef, effect, inject, signal, untracked, type Signal } from '@angular/core';

/** What is asked for: `key` names it, `read` gets it. */
export interface Ask<T> {
  key: string;
  read: (signal: AbortSignal) => Promise<T>;
}

export interface Polled<T> {
  /** The last answer for what is asked now; it stays when a later read fails. */
  value: Signal<T | null>;
  /** Whether the last read failed. */
  failed: Signal<boolean>;
}

/**
 * Reads what `ask` names: at once, when the signals `ask` reads change, every `every` ms while the
 * page is visible and when it becomes visible again. A newer read ends the one that is out, and
 * what was read for another key is not shown. Call it in an injection context.
 */
export function injectPolled<T>(every: number, ask: () => Ask<T>): Polled<T> {
  const document = inject(DOCUMENT);
  const value = signal<T | null>(null);
  const failed = signal(false);
  /** The request that is out. */
  let request = new AbortController();
  let shown = '';

  async function run({ key, read }: Ask<T>): Promise<void> {
    request.abort();
    const current = (request = new AbortController());
    if (key !== shown) {
      shown = key;
      value.set(null);
      failed.set(false);
    }
    try {
      const answer = await read(current.signal);
      if (!current.signal.aborted) {
        value.set(answer);
        failed.set(false);
      }
    } catch {
      // An ended session shows with the next state.
      if (!current.signal.aborted) {
        failed.set(true);
      }
    }
  }

  effect(() => {
    const next = ask();
    untracked(() => void run(next));
  });
  const visible = () => {
    if (document.visibilityState === 'visible') {
      void run(untracked(ask));
    }
  };
  const poll = setInterval(visible, every);
  document.addEventListener('visibilitychange', visible);
  inject(DestroyRef).onDestroy(() => {
    clearInterval(poll);
    document.removeEventListener('visibilitychange', visible);
    request.abort();
  });

  return { value: value.asReadonly(), failed: failed.asReadonly() };
}
