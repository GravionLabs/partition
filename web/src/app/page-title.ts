import { computed, inject, Injectable, signal } from '@angular/core';
import { Title } from '@angular/platform-browser';
import { RouterStateSnapshot, TitleStrategy } from '@angular/router';
import type { HxMenuItem } from '@gravionlabs/helix-ui';

/**
 * Keeps the title of the current page. The app writes it into the title of the
 * tab, with the number of what waits for a person before it. Also keeps what a page
 * adds to the breadcrumb of the top bar (trail.ts).
 */
@Injectable({ providedIn: 'root' })
export class PageTitle extends TitleStrategy {
  private readonly route = signal(inject(Title).getTitle() || 'partition');
  /** The name a page gives itself from what it shows, else empty. It goes before that of the route. */
  readonly named = signal('');
  readonly page = computed(() => this.named() || this.route());
  /** What a page shows below its entry of the navigation, as the end of the breadcrumb; else empty. */
  readonly thing = signal('');
  /** The whole breadcrumb after home of a page that knows the way to it, else null. */
  readonly trail = signal<HxMenuItem[] | null>(null);

  override updateTitle(snapshot: RouterStateSnapshot): void {
    this.route.set(this.buildTitle(snapshot) ?? 'partition');
  }
}
