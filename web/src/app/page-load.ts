import { ChangeDetectionStrategy, Component, inject, signal } from '@angular/core';
import { takeUntilDestroyed } from '@angular/core/rxjs-interop';
import {
  GuardsCheckEnd,
  NavigationCancel,
  NavigationEnd,
  NavigationError,
  NavigationSkipped,
  NavigationStart,
  Router,
} from '@angular/router';
import { HxButton, HxMessage, HxProgressSpinner } from '@gravionlabs/helix-ui';
import { BROWSER } from './auth/browser';

/**
 * What the app shows while the code of a page is loaded, and when that failed.
 * The code is loaded between the guards and the end of a navigation; a guard that
 * asks the user something is not loading.
 */
@Component({
  selector: 'app-page-load',
  imports: [HxButton, HxMessage, HxProgressSpinner],
  changeDetection: ChangeDetectionStrategy.OnPush,
  styles: `
    :host {
      position: fixed;
      z-index: 1000;
      left: 1rem;
      right: 1rem;
      bottom: 3rem;
      max-width: 32rem;
      margin: 0 auto;
    }
    hx-progress-spinner {
      width: 2rem;
      height: 2rem;
    }
    .box {
      display: flex;
      flex-direction: column;
      align-items: center;
      gap: var(--h-space-4);
      padding: var(--h-space-4);
      background: var(--h-content-background);
      color: var(--h-text-color);
      border: 1px solid var(--h-content-border-color);
      border-radius: var(--h-border-radius-md);
    }
  `,
  template: `
    @if (failed(); as url) {
      <div class="box">
        <hx-message severity="error">
          The page could not be loaded. Check the connection, then reload the page. When this stays,
          ask whether the dispatcher runs on <code>server</code>.
        </hx-message>
        <button hx-button type="button" (click)="reload(url)">Reload the page</button>
      </div>
    } @else if (loading()) {
      <div class="box" role="status">
        <hx-progress-spinner ariaLabel="Loading the page" />
        <span>Loading the page …</span>
      </div>
    }
  `,
})
export class PageLoad {
  private readonly browser = inject(BROWSER);
  protected readonly loading = signal(false);
  /** The address of the page that could not be loaded. */
  protected readonly failed = signal<string | null>(null);

  constructor() {
    const router = inject(Router);
    router.events.pipe(takeUntilDestroyed()).subscribe((event) => {
      if (event instanceof GuardsCheckEnd) {
        this.loading.set(event.shouldActivate);
      } else if (event instanceof NavigationError) {
        this.loading.set(false);
        this.failed.set(event.url);
      } else if (
        event instanceof NavigationStart ||
        event instanceof NavigationSkipped ||
        event instanceof NavigationCancel ||
        event instanceof NavigationEnd
      ) {
        this.loading.set(false);
        // A navigation that was cancelled leaves the answer to the one that follows.
        if (!(event instanceof NavigationCancel)) {
          this.failed.set(null);
        }
      }
    });
  }

  /** Loads the app anew, at the page that failed: its code may be of an earlier release. */
  protected reload(url: string): void {
    this.browser.assign(url);
  }
}
