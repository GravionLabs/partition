import { HttpClient, provideHttpClient, withFetch } from '@angular/common/http';
import { EnvironmentProviders, makeEnvironmentProviders } from '@angular/core';
import {
  AbstractSecurityStorage,
  LogLevel,
  OpenIdConfiguration,
  provideAuth,
  StsConfigHttpLoader,
  StsConfigLoader,
} from 'angular-auth-oidc-client';
import { map, tap } from 'rxjs';
import { Docs } from '../data/docs';
import { BROWSER, Browser } from './browser';
import { OidcSession } from './oidc-session';
import { Session } from './session';
import { TabStorage } from './tab-storage';

/** The answer of GET /config.json of the dispatcher. */
interface WebConfig {
  issuer: string;
  client_id: string;
  /** Not there when the links into the documentation are off. */
  docs_url?: string;
}

export function oidcConfig(web: WebConfig, origin: string): OpenIdConfiguration {
  return {
    authority: web.issuer,
    clientId: web.client_id,
    redirectUrl: `${origin}/`,
    postLogoutRedirectUri: `${origin}/`,
    responseType: 'code',
    scope: 'openid profile',
    useRefreshToken: true,
    silentRenew: true,
    renewTimeBeforeTokenExpiresInSeconds: 60,
    ignoreNonceAfterRefresh: true,
    // The name is in the ID token; no token goes to a user info endpoint.
    autoUserInfo: false,
    // The session navigates after a sign-in, not the library.
    triggerAuthorizationResultEvent: true,
    logLevel: LogLevel.None,
  };
}

export function provideSignIn(): EnvironmentProviders {
  return makeEnvironmentProviders([
    provideHttpClient(withFetch()),
    provideAuth({
      loader: {
        provide: StsConfigLoader,
        deps: [HttpClient, BROWSER, Docs],
        useFactory: (http: HttpClient, browser: Browser, docs: Docs) =>
          new StsConfigHttpLoader(
            http.get<WebConfig>('/config.json').pipe(
              tap((web) => docs.set(web.docs_url)),
              map((web) => oidcConfig(web, new URL(browser.href()).origin)),
            ),
          ),
      },
    }),
    { provide: AbstractSecurityStorage, useClass: TabStorage },
    { provide: Session, useClass: OidcSession },
  ]);
}
