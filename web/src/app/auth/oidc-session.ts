import { inject, Injectable, signal } from '@angular/core';
import { Router } from '@angular/router';
import { OidcSecurityService } from 'angular-auth-oidc-client';
import { firstValueFrom, timeout, TimeoutError } from 'rxjs';
import { BROWSER } from './browser';
import { Renewal, Session, Start } from './session';

/** Where the address the person asked for waits while they sign in. */
export const returnKey = 'partition-return';

/** How long the provider has for a step of the sign-in, in milliseconds. */
export const signInWithin = 15_000;

/** The sign-in with the identity provider: code flow with PKCE, renewed with the refresh token. */
@Injectable()
export class OidcSession extends Session {
  private readonly oidc = inject(OidcSecurityService);
  private readonly router = inject(Router);
  private readonly browser = inject(BROWSER);
  private readonly person = signal('');
  private renewing: Promise<Renewal> | null = null;

  readonly name = this.person.asReadonly();

  async start(): Promise<Start> {
    // Read at once: the router may rewrite the address while we wait.
    const url = new URL(this.browser.href());
    const query = url.searchParams;
    // The answer to the silent attempt of a person without a session at the provider.
    if (query.has('error') && query.has('state')) {
      // Back at the address asked for, so the sign-in starts from there.
      await this.router.navigateByUrl(this.takeReturn(), { replaceUrl: true });
      return 'signedOut';
    }
    if (query.has('code') && query.has('state')) {
      // The endpoints of the provider are in memory only, so this load reads them again.
      if (!(await this.discover())) {
        return 'unreachable';
      }
      const result = await this.exchange(url.href);
      if (!result) {
        // The code stays in the address, so the next try takes it again.
        return 'unreachable';
      }
      const target = result.isAuthenticated ? this.takeReturn() : '/';
      // Also takes the code out of the address.
      await this.router.navigateByUrl(target, { replaceUrl: true });
      if (!result.isAuthenticated) {
        return 'signedOut';
      }
      const claims = (result.userData ?? {}) as { name?: string; preferred_username?: string };
      this.person.set(claims.name || claims.preferred_username || '');
      return 'signedIn';
    }
    // A reload has no token any more; the session of the provider brings one without a form.
    return (await this.authorize('none', url)) ? 'redirecting' : 'unreachable';
  }

  signIn(): Promise<boolean> {
    return this.authorize(undefined, new URL(this.browser.href()));
  }

  signOut(): void {
    window.sessionStorage.removeItem(returnKey);
    this.oidc
      .logoff(undefined, { urlHandler: (url: string) => this.browser.assign(url) })
      .subscribe();
  }

  async token(): Promise<string | null> {
    return (await firstValueFrom(this.oidc.getAccessToken())) || null;
  }

  renew(): Promise<Renewal> {
    this.renewing ??= this.refresh().finally(() => (this.renewing = null));
    return this.renewing;
  }

  private async refresh(): Promise<Renewal> {
    try {
      const result = await firstValueFrom(this.oidc.forceRefreshSession());
      if (result?.isAuthenticated) {
        return 'renewed';
      }
    } catch {
      // Told apart below.
    }
    // The library drops the tokens when the provider refuses them, not when it is away.
    return (await firstValueFrom(this.oidc.getRefreshToken())) ? 'unavailable' : 'ended';
  }

  /** Reads the configuration and the endpoints of the provider; false when that fails. */
  private async discover(): Promise<boolean> {
    try {
      await firstValueFrom(
        this.oidc.preloadAuthWellKnownDocument().pipe(timeout(signInWithin)),
      );
      return true;
    } catch {
      return false;
    }
  }

  /** Takes the code of the address for the tokens; null when the provider gives no answer in time. */
  private async exchange(href: string) {
    try {
      return await firstValueFrom(this.oidc.checkAuth(href).pipe(timeout(signInWithin)));
    } catch (error) {
      if (error instanceof TimeoutError) {
        return null;
      }
      throw error;
    }
  }

  private takeReturn(): string {
    const path = window.sessionStorage.getItem(returnKey) ?? '/';
    window.sessionStorage.removeItem(returnKey);
    // A path of this app only.
    return /^\/(?![/\\])/.test(path) ? path : '/';
  }

  /** Leaves for the identity provider; false when it cannot be reached. */
  private async authorize(prompt: 'none' | undefined, from: URL): Promise<boolean> {
    if (!(await this.discover())) {
      return false;
    }
    window.sessionStorage.setItem(returnKey, from.pathname + from.search + from.hash);
    this.oidc.authorize(undefined, {
      customParams: prompt ? { prompt } : undefined,
      urlHandler: (url: string) => this.browser.assign(url),
    });
    return true;
  }
}
