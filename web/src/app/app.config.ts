import { ApplicationConfig, provideBrowserGlobalErrorListeners } from '@angular/core';
import { provideRouter } from '@angular/router';
import { provideHxTheme } from '@gravionlabs/helix-ui';
import { routes } from './app.routes';

export const appConfig: ApplicationConfig = {
  providers: [
    provideBrowserGlobalErrorListeners(),
    // Paths, not hashes: the dispatcher answers a reloaded path with the app.
    provideRouter(routes),
    // Light or dark as the system says, until the user chooses.
    provideHxTheme({ storageKey: 'partition-theme' }),
  ],
};
