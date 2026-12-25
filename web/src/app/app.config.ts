import { ApplicationConfig, provideBrowserGlobalErrorListeners } from '@angular/core';
import { provideRouter, TitleStrategy, withRouterConfig } from '@angular/router';
import { provideHxLayoutState } from '@gravionlabs/helix-app';
import { provideHxTheme } from '@gravionlabs/helix-ui';
import { routes } from './app.routes';
import { provideSignIn } from './auth/sign-in';
import { PageTitle } from './page-title';
import { themeOptions } from './theme';

export const appConfig: ApplicationConfig = {
  providers: [
    provideBrowserGlobalErrorListeners(),
    // Paths, not hashes: the dispatcher answers a reloaded path with the app.
    // A link keeps the query, so the repository filter holds on every page.
    provideRouter(routes, withRouterConfig({ defaultQueryParamsHandling: 'preserve' })),
    // The app adds the number of what waits for a person to the title of the tab.
    { provide: TitleStrategy, useExisting: PageTitle },
    provideSignIn(),
    // Light or dark as the system says, until the user chooses.
    // The brand color is in theme.ts.
    provideHxTheme(themeOptions),
    // The collapsed navigation is read before the first render, so it does not open and close.
    provideHxLayoutState(),
  ],
};
