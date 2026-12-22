import type { Signal } from '@angular/core';

/** Where the sign-in stands when the app starts. */
export type Start = 'signedIn' | 'signedOut' | 'redirecting' | 'unreachable';

/** `ended`: only a new sign-in helps. `unavailable`: the provider did not answer. */
export type Renewal = 'renewed' | 'ended' | 'unavailable';

/** The sign-in of the person, as the rest of the app sees it. */
export abstract class Session {
  abstract readonly name: Signal<string>;
  abstract start(): Promise<Start>;
  /** Leaves for the sign-in; false when the provider cannot be reached. */
  abstract signIn(): Promise<boolean>;
  abstract signOut(): void;
  /** The access token; null without one. */
  abstract token(): Promise<string | null>;
  abstract renew(): Promise<Renewal>;
}
