import { InjectionToken } from '@angular/core';

/** What the sign-in takes from the window, so a test can script it. */
export interface Browser {
  /** The address of the page. */
  href(): string;
  /** Leaves the app for another address. */
  assign(url: string): void;
}

export const BROWSER = new InjectionToken<Browser>('browser', {
  providedIn: 'root',
  factory: () => ({
    href: () => window.location.href,
    assign: (url) => window.location.assign(url),
  }),
});
