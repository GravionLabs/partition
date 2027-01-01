import { ChangeDetectionStrategy, Component, computed, inject } from '@angular/core';
import { PRIMARY_OUTLET, Router, type UrlTree } from '@angular/router';
import { HxBreadcrumb, type HxMenuItem } from '@gravionlabs/helix-ui';
import { PageTitle } from './page-title';
import { pages } from './palette/pages';

/**
 * The breadcrumb of the top bar: home, the entry of the navigation, then the thing the page shows.
 * The last entry is the page itself; a link before it keeps the query of the address, such as the
 * repository filter.
 */
@Component({
  selector: 'app-trail',
  imports: [HxBreadcrumb],
  changeDetection: ChangeDetectionStrategy.OnPush,
  styles: `
    :host,
    :host ::ng-deep .hx-breadcrumb,
    :host ::ng-deep nav {
      display: block;
      min-width: 0;
      max-width: 100%;
      padding: 0;
    }
    /* One line: a long name is shortened, home and the separators are not. */
    :host ::ng-deep .hx-breadcrumb-list {
      flex-wrap: nowrap;
      min-width: 0;
    }
    :host ::ng-deep .hx-breadcrumb-item {
      min-width: 0;
    }
    :host ::ng-deep .hx-breadcrumb-item:first-child,
    :host ::ng-deep .hx-breadcrumb-separator {
      flex-shrink: 0;
    }
    :host ::ng-deep .hx-breadcrumb-link {
      max-width: 100%;
    }
    :host ::ng-deep .hx-breadcrumb-link > span:not(.hx-breadcrumb-icon) {
      overflow: hidden;
      text-overflow: ellipsis;
      white-space: nowrap;
    }
  `,
  template: `<hx-breadcrumb [home]="home()" [model]="trail()" />`,
})
export class Trail {
  private readonly router = inject(Router);
  private readonly title = inject(PageTitle);
  private readonly address = computed(() => this.router.lastSuccessfulNavigation()?.finalUrl);

  protected readonly home = computed<HxMenuItem>(() => ({
    icon: 'pi pi-home',
    routerLink: this.link('/'),
  }));

  protected readonly trail = computed<HxMenuItem[]>(() => {
    const set = this.title.trail();
    if (set) {
      return set;
    }
    const segments =
      this.address()?.root.children[PRIMARY_OUTLET]?.segments.map((s) => s.path) ?? [];
    const [first = '', second] = segments;
    // "Help" opens it: no page of the navigation has it.
    if (first === 'first-steps') {
      return [{ label: 'First steps' }];
    }
    // The page of a repository: the way back goes over the list of the repositories.
    if (first === 'settings' && second === 'repositories' && segments.length === 5) {
      return [
        { label: 'Settings', routerLink: this.link('/settings') },
        { label: 'Repositories', routerLink: this.link('/settings/repositories') },
        { label: `${segments[2]}/${segments[3]}` },
      ];
    }
    // A page of the control room, whose path is not below that of the entry.
    if (first === 'activity') {
      return [
        { label: pages[0].label, routerLink: this.link('/') },
        { label: 'Activity by repository' },
      ];
    }
    const entry = pages.find((page) => page.url === `/${first}`) ?? pages[0];
    const thing =
      first === 'flows'
        ? second
        : first === 'tasks' && segments.length === 4
          ? `#${segments[3]}`
          : first === 'releases' && second === 'all'
            ? 'All releases'
            : first === 'dashboard' && second === 'setting-figures'
              ? 'Compare figures'
              : this.title.thing();
    return thing
      ? [{ label: entry.label, routerLink: this.link(entry.url) }, { label: thing }]
      : [{ label: entry.label }];
  });

  /** A link to `path` with the query of the address. */
  private link(path: string): string {
    const tree: UrlTree = this.router.createUrlTree([path], {
      queryParams: this.address()?.queryParams,
    });
    // hx-breadcrumb hands this to routerLink, which also takes a UrlTree; it passes no queryParams.
    return tree as unknown as string;
  }
}
