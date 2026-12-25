import { InjectionToken } from '@angular/core';

/** The notifications of the browser; undefined where it has none. */
export const NOTIFICATION = new InjectionToken<typeof Notification | undefined>('NOTIFICATION', {
  providedIn: 'root',
  factory: () => (typeof Notification === 'undefined' ? undefined : Notification),
});

/** Where the choice is kept; undefined where the browser gives no storage. */
export const NOTIFY_STORAGE = new InjectionToken<
  Pick<Storage, 'getItem' | 'setItem'> | undefined
>('NOTIFY_STORAGE', {
  providedIn: 'root',
  factory: () => {
    try {
      return window.localStorage;
    } catch {
      return undefined;
    }
  },
});
