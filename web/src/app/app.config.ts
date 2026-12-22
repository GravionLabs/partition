import { ApplicationConfig, provideBrowserGlobalErrorListeners } from '@angular/core';
import { provideRouter } from '@angular/router';
import { provideHxTheme } from '@gravionlabs/helix-ui';
import { routes } from './app.routes';
import { provideSignIn } from './auth/sign-in';
import { themeOptions } from './theme';

export const appConfig: ApplicationConfig = {
  providers: [
    provideBrowserGlobalErrorListeners(),
    // Paths, not hashes: the dispatcher answers a reloaded path with the app.
    provideRouter(routes),
    provideSignIn(),
    // Light or dark as the system says, until the user chooses.
    // The brand color is in theme.ts.
    provideHxTheme(themeOptions),
  ],
};
