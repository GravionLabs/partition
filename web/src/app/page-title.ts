import { computed, inject, Injectable, signal } from '@angular/core';
import { Title } from '@angular/platform-browser';
import { RouterStateSnapshot, TitleStrategy } from '@angular/router';

/**
 * Keeps the title of the current page. The app writes it into the title of the
 * tab, with the number of what waits for a person before it.
 */
@Injectable({ providedIn: 'root' })
export class PageTitle extends TitleStrategy {
  private readonly route = signal(inject(Title).getTitle() || 'partition');
  /** The name a page gives itself from what it shows, else empty. It goes before that of the route. */
  readonly named = signal('');
  readonly page = computed(() => this.named() || this.route());

  override updateTitle(snapshot: RouterStateSnapshot): void {
    this.route.set(this.buildTitle(snapshot) ?? 'partition');
  }
}
