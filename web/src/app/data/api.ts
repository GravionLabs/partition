import { inject, Injectable, InjectionToken } from '@angular/core';
import { BROWSER } from '../auth/browser';
import { Session } from '../auth/session';

export const FETCH = new InjectionToken<typeof fetch>('fetch', {
  providedIn: 'root',
  factory: () => (input, init) => window.fetch(input, init),
});

/** The session is over; only a new sign-in helps. */
export class SessionEnded extends Error {}

/** The only place that puts the access token on a request: one of the API of the own origin. */
@Injectable({ providedIn: 'root' })
export class Api {
  private readonly session = inject(Session);
  private readonly browser = inject(BROWSER);
  private readonly fetch = inject(FETCH);

  /** GET with the token. An ended token is renewed and the request sent once more. */
  async get(path: string, signal?: AbortSignal): Promise<Response> {
    const origin = new URL(this.browser.href()).origin;
    const url = new URL(path, origin);
    if (url.origin !== origin || !url.pathname.startsWith('/v1/')) {
      throw new Error(`not a path of the API: ${path}`);
    }
    const send = async (token: string) =>
      this.fetch(url.href, {
        headers: { Authorization: `Bearer ${token}` },
        // A redirect could take the token somewhere else.
        redirect: 'error',
        credentials: 'omit',
        cache: 'no-store',
        signal,
      });
    const token = await this.session.token();
    if (token) {
      const response = await send(token);
      if (response.status !== 401) {
        return response;
      }
    }
    switch (await this.session.renew()) {
      case 'ended':
        throw new SessionEnded();
      case 'unavailable':
        throw new Error('the token cannot be renewed');
    }
    const renewed = await this.session.token();
    if (!renewed) {
      throw new SessionEnded();
    }
    return send(renewed);
  }
}
