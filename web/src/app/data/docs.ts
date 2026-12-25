import { computed, Injectable, signal } from '@angular/core';

/**
 * The documentation the app links into: the address of `docs_url` in GET /config.json
 * (web.docs_url, docs/configuration.md). Without one the links are off.
 */
@Injectable({ providedIn: 'root' })
export class Docs {
  private readonly address = signal('');
  private readonly base = computed(() => this.address().replace(/\/+$/, ''));

  set(address: string | undefined): void {
    this.address.set(address ?? '');
  }

  /**
   * The address of a page of the documentation, such as `worker`, and of a section of it; without
   * a page that of its start. `''` when the links are off.
   */
  url(page = '', section = ''): string {
    const base = this.base();
    if (!base) {
      return '';
    }
    return (page ? `${base}/${page}` : base) + (section ? `#${section}` : '');
  }
}
