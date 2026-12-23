import { inject, InjectionToken, signal } from '@angular/core';

export const foldsKey = 'partition.control-room.closed';

/** Where the choice is kept; undefined where the browser gives no storage. */
export const FOLDS_STORAGE = new InjectionToken<Pick<Storage, 'getItem' | 'setItem'> | undefined>(
  'FOLDS_STORAGE',
  {
    providedIn: 'root',
    factory: () => {
      try {
        return window.localStorage;
      } catch {
        return undefined;
      }
    },
  },
);

/** Which lists are closed, kept in this browser; call it in an injection context. */
export function injectFolds() {
  const storage = inject(FOLDS_STORAGE);
  const names = signal(read(storage));
  return {
    closed: (name: string) => names().includes(name),
    toggle: (name: string) => {
      names.update((all) =>
        all.includes(name) ? all.filter((n) => n !== name) : [...all, name],
      );
      try {
        storage?.setItem(foldsKey, JSON.stringify(names()));
      } catch {
        // A full or blocked storage: the choice holds until the page is left.
      }
    },
  };
}

function read(storage: Pick<Storage, 'getItem'> | undefined): string[] {
  try {
    const value: unknown = JSON.parse(storage?.getItem(foldsKey) ?? '[]');
    return Array.isArray(value) ? value.filter((n) => typeof n === 'string') : [];
  } catch {
    return [];
  }
}
