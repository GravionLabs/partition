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

/** The closed lists, one for the app: a click on a notification opens one from outside its page. */
const CLOSED = new InjectionToken('CLOSED_LISTS', {
  providedIn: 'root',
  factory: () => signal(read(inject(FOLDS_STORAGE))),
});

/** Which lists are closed, kept in this browser; call it in an injection context. */
export function injectFolds() {
  const storage = inject(FOLDS_STORAGE);
  const names = inject(CLOSED);
  const keep = () => {
    try {
      storage?.setItem(foldsKey, JSON.stringify(names()));
    } catch {
      // A full or blocked storage: the choice holds until the page is left.
    }
  };
  return {
    closed: (name: string) => names().includes(name),
    toggle: (name: string) => {
      names.update((all) =>
        all.includes(name) ? all.filter((n) => n !== name) : [...all, name],
      );
      keep();
    },
    open: (name: string) => {
      if (names().includes(name)) {
        names.update((all) => all.filter((n) => n !== name));
        keep();
      }
    },
  };
}

function read(storage: Pick<Storage, 'getItem'> | undefined): string[] {
  try {
    const value: unknown = JSON.parse(storage?.getItem(foldsKey) ?? '[]');
    const names = Array.isArray(value) ? value.filter((n) => typeof n === 'string') : [];
    // The list Waiting is now the two lists Next and Blocked.
    return names.flatMap((n) => (n === 'waiting' ? ['next', 'blocked'] : [n]));
  } catch {
    return [];
  }
}
