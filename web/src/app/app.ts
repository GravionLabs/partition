import {
  afterEveryRender,
  afterNextRender,
  ChangeDetectionStrategy,
  Component,
  computed,
  effect,
  ElementRef,
  inject,
  Injector,
  TemplateRef,
  viewChild,
} from '@angular/core';
import { HxStatusItem } from '@gravionlabs/helix-app';
import { DOCUMENT } from '@angular/common';
import { HxKbd, HxPopover, hxShortcut } from '@gravionlabs/helix-ui';
import { Title } from '@angular/platform-browser';
import {
  HxNavigationState,
  HxWebLayout,
  type HxNavGroup,
  type HxStatusBarVersion,
  type HxTopbarActionConfig,
} from '@gravionlabs/helix-app/web';
import { Account } from './account';
import { Session } from './auth/session';
import { Docs } from './data/docs';
import { Me } from './data/me';
import { StateStore } from './data/state.store';
import { Follower } from './data/follower';
import { Gate } from './gate';
import { NewVersion } from './new-version';
import { PageLoad } from './page-load';
import { Palette } from './palette/palette';
import { pages } from './palette/pages';
import { PageTitle } from './page-title';
import { PauseAction } from './pause/pause-action';
import { Trail } from './trail';
import { VersionSlot } from './version-slot';
import { needsYou } from './room/needs';
import { injectNow, injectRepoFilter } from './room/page';
import { relative } from './room/time';
import { differingWarning, redBasesWarning, warningsWords } from './warnings';

/**
 * The path by which the frame knows the entry of the control room. It is no route: the page is at
 * `/`, and the frame matches no entry against the empty path.
 */
const CONTROL_ROOM = 'control-room';

/** The frame: navigation, top bar with the breadcrumb, status bar. The pages render in its router outlet, once there is a state. */
@Component({
  selector: 'app-root',
  imports: [
    Account,
    Gate,
    HxKbd,
    HxPopover,
    HxStatusItem,
    HxWebLayout,
    NewVersion,
    PageLoad,
    Palette,
    Trail,
    VersionSlot,
  ],
  host: { '[class.stale]': 'lost()' },
  styles: `
    /* While the connection is lost, what a page shows is old: the content panel says and frames it. */
    :host.stale ::ng-deep .layout-main {
      box-shadow: inset 0 0 0 2px var(--h-message-warn-outlined-border-color);
    }
    :host.stale ::ng-deep .layout-main::before {
      content: 'Old data: the connection is lost.';
      display: block;
      margin-bottom: var(--h-space-4);
      padding: var(--h-space-2) var(--h-space-4);
      border-radius: var(--h-border-radius-md);
      background: var(--h-message-warn-background);
      color: var(--h-text-color);
      font-weight: 600;
    }
    /* The search of the app takes the place of the filter of the navigation, which only finds its
       own entries. */
    :host ::ng-deep .helix-nav-rail-search {
      display: none;
    }
    .search {
      flex: 0 0 auto;
      display: flex;
      align-items: center;
      gap: var(--h-space-2);
      height: var(--helix-control-height, 32px);
      margin: var(--h-space-3) var(--h-space-2) 0;
      padding: 0 var(--h-space-2);
      color: var(--helix-nav-text-muted);
      font: inherit;
      text-align: left;
      background: var(--h-inputtext-background);
      border: 1px solid var(--h-inputtext-border-color);
      border-radius: var(--h-inputtext-border-radius);
      cursor: pointer;
    }
    .search:focus-visible {
      outline: 2px solid var(--h-primary-color);
      outline-offset: 2px;
    }
    .search span {
      flex: 1;
    }
    .search.collapsed {
      justify-content: center;
    }
    /* Out of sight, but still the name of the button. */
    .search.collapsed span {
      position: absolute;
      width: 1px;
      height: 1px;
      overflow: hidden;
      clip-path: inset(50%);
      white-space: nowrap;
    }
    .search.collapsed hx-kbd {
      display: none;
    }
    /* The warnings stand in a wide window; a narrow one has one line for the connection, the slots and
       the number of warnings, which opens the list of them. */
    .narrow {
      display: none;
    }
    .warnings-count {
      padding: 0 var(--h-space-2);
      color: inherit;
      font: inherit;
      background: transparent;
      border: 0;
      cursor: pointer;
    }
    .warnings-count:focus-visible {
      outline: 2px solid var(--h-primary-color);
    }
    .warnings-list {
      margin: 0;
      padding: var(--h-space-3);
      list-style: none;
    }
    @media (width < 600px) {
      .wide {
        display: none;
      }
      .narrow {
        display: inline-flex;
      }
      /* The brand, the environment and the version are not in that line. */
      :host ::ng-deep .hx-status-bar hx-status-item:has(strong),
      :host ::ng-deep .hx-status-bar hx-environment-badge,
      :host ::ng-deep .hx-status-bar hx-status-version {
        display: none;
      }
      :host ::ng-deep .hx-status-bar hx-status-item {
        min-width: 0;
        overflow: hidden;
        text-overflow: ellipsis;
        white-space: nowrap;
      }
    }
    /* The breadcrumb stands at the left of the top bar, in place of a title of the page. */
    :host ::ng-deep .layout-topbar-title {
      display: none;
    }
    :host ::ng-deep .layout-topbar-zone-start {
      flex: 1;
      margin-left: 0;
    }
    /* The filters and actions of a page, at the right of its header. */
    :host ::ng-deep .hx-page-header-actions:has(.page-actions) {
      min-width: 0;
      max-width: 100%;
    }
    :host ::ng-deep .page-actions {
      display: flex;
      flex-wrap: wrap;
      align-items: center;
      gap: var(--h-space-2) var(--h-space-6);
      min-width: 0;
      max-width: 100%;
    }
    @media (width < 640px) {
      :host ::ng-deep .hx-page-header-actions:has(.page-actions),
      :host ::ng-deep .page-actions {
        width: 100%;
      }
    }
    .announce {
      position: absolute;
      width: 1px;
      height: 1px;
      overflow: hidden;
      clip-path: inset(50%);
      white-space: nowrap;
    }
    /* The class of the top bar of helix-app/web is of a square of one icon: a name is wider. */
    .person {
      width: auto;
      max-width: 10rem;
      padding: 0 var(--h-space-2);
      color: inherit;
      background: transparent;
      border: 0;
      border-radius: var(--h-border-radius-md);
      cursor: pointer;
    }
    .person span {
      display: block;
      overflow: hidden;
      text-overflow: ellipsis;
      white-space: nowrap;
    }
  `,
  changeDetection: ChangeDetectionStrategy.OnPush,
  template: `
    <!-- Says the loss to screen readers once; the age in the status bar would repeat it. -->
    <span class="announce" role="status">
      @if (lost()) {
        Connection lost
      }
    </span>
    <ng-template #trail><app-trail /></ng-template>
    <ng-template #connection>{{ connectionWords() }}</ng-template>
    <ng-template #person>
      <span role="status">
        @if (!lost() && store.stale()) {
          Not up to date
        }
      </span>
      <button
        type="button"
        class="layout-topbar-action person"
        aria-haspopup="dialog"
        [attr.aria-expanded]="account.open()"
        [title]="session.name()"
        (click)="me.read(); account.toggle($event)"
      >
        <span>{{ session.name() }}</span>
      </button>
      <hx-popover #account ariaLabel="Your account">
        <app-account />
      </hx-popover>
    </ng-template>
    @if (store.view() === 'ready') {
      <hx-web-layout
        appTitle="partition"
        brandIcon="favicon.svg"
        statusBarBrand="partition"
        [navGroups]="navGroups()"
        [topbarActions]="topbarActions()"
        [statusBarNote]="connectionNote()"
        [statusBarTone]="lost() ? 'danger' : 'neutral'"
        [statusBarVersions]="versions()"
        (keydown.enter)="activate($event)"
      >
        <ng-container hxStatusBarEnd>
          <hx-status-item>{{ slots() }}</hx-status-item>
          @if (redBases(); as red) {
            <hx-status-item class="wide" tone="error" [title]="red.detail">
              <i class="pi pi-times-circle" aria-hidden="true"></i>&nbsp;{{ red.words }}
            </hx-status-item>
          }
          @if (differing(); as differing) {
            <hx-status-item class="wide" tone="warn" [title]="differing.detail">
              <i class="pi pi-exclamation-triangle" aria-hidden="true"></i>&nbsp;{{
                differing.words
              }}
            </hx-status-item>
          }
          @if (warnings().length) {
            <hx-status-item class="narrow" tone="warn">
              <button
                type="button"
                class="warnings-count"
                aria-haspopup="dialog"
                [attr.aria-expanded]="warningList.open()"
                [attr.aria-label]="warningsWords()"
                (click)="warningList.toggle($event)"
              >
                <i class="pi pi-exclamation-triangle" aria-hidden="true"></i>&nbsp;{{
                  warnings().length
                }}
              </button>
            </hx-status-item>
            <hx-popover #warningList ariaLabel="Warnings">
              <ul class="warnings-list">
                @for (warning of warnings(); track warning.words) {
                  <li>
                    <strong>{{ warning.words }}</strong>
                    <br />{{ warning.detail }}
                  </li>
                }
              </ul>
            </hx-popover>
          }
          <ng-container [appVersionSlot]="store.state()" />
        </ng-container>
      </hx-web-layout>
      <!-- The navigation of Helix has no place for it: it is moved to its top after a render. -->
      <button
        #navSearch
        type="button"
        class="search"
        [class.collapsed]="navigation.isCollapsed()"
        aria-haspopup="dialog"
        [attr.aria-keyshortcuts]="searchShortcut.aria"
        [title]="navigation.isCollapsed() ? 'Search' : ''"
        (click)="search()"
      >
        <i class="pi pi-search" aria-hidden="true"></i>
        <span>Search</span>
        <hx-kbd size="sm" [keys]="searchShortcut.keys" aria-hidden="true" />
      </button>
      <app-palette />
    } @else {
      <app-gate />
    }
    <!-- Always there: the code of the first page may fail before there is a state. -->
    <app-page-load />
    <app-new-version />
  `,
})
export class App {
  protected readonly session = inject(Session);
  protected readonly me = inject(Me);
  private readonly docs = inject(Docs);
  private readonly window = inject(DOCUMENT).defaultView;
  protected readonly store = inject(StateStore);
  private readonly person = viewChild.required<TemplateRef<unknown>>('person');
  private readonly trail = viewChild.required<TemplateRef<unknown>>('trail');
  private readonly navSearch = viewChild<ElementRef<HTMLButtonElement>>('navSearch');
  protected readonly navigation = inject(HxNavigationState);
  private readonly injector = inject(Injector);
  private readonly host = inject<ElementRef<HTMLElement>>(ElementRef).nativeElement;
  protected readonly palette = viewChild(Palette);
  protected readonly searchShortcut = hxShortcut('Mod+K');
  private readonly connectionNote = viewChild.required<TemplateRef<unknown>>('connection');
  private readonly now = injectNow();
  protected readonly lost = computed(() => this.store.connection() === 'lost');
  protected readonly connectionWords = computed(() => {
    switch (this.store.connection()) {
      case 'live':
        return 'Live';
      case 'connecting':
        return 'Reconnecting';
      case 'lost':
        return `Connection lost, state from ${relative(this.store.stateAt(), this.now())}`;
    }
  });
  /** The slots in use of all workers the state names. */
  protected readonly slots = computed(() => {
    const workers = this.store.state()?.workers ?? [];
    const sum = (of: (w: (typeof workers)[number]) => number) =>
      workers.reduce((total, w) => total + of(w), 0);
    return `${sum((w) => w.used)} of ${sum((w) => w.slots)} slots in use`;
  });
  protected readonly versions = computed<HxStatusBarVersion[]>(() => {
    const version = this.store.state()?.dispatcher_version;
    return version ? [{ label: 'dispatcher', value: version }] : [];
  });
  /** Which bases are red: one by its repository, more by their number; none without one. */
  protected readonly redBases = computed(() => redBasesWarning(this.store.state()?.red_bases ?? []));
  /** The warning about workers that run another version than the dispatcher; none without one. */
  protected readonly differing = computed(() => differingWarning(this.store.state()?.workers ?? []));
  /** The warnings of the bar, in the order it shows them: the red bases, then the workers of another version. */
  protected readonly warnings = computed(() =>
    [this.redBases(), this.differing()].flatMap((warning) => (warning ? [warning] : [])),
  );
  protected readonly warningsWords = computed(() => warningsWords(this.warnings().length));
  /**
   * The pages of the app in their sections, and "Help" with the checklist of the first steps and,
   * unless the links into the documentation are off, the documentation. A group without a section
   * cannot be closed: "Control room" on top, "Help" and "Settings" at the end.
   */
  protected readonly navGroups = computed<HxNavGroup[]>(() => {
    const help = this.docs.url();
    const groups: HxNavGroup[] = [];
    for (const { label, icon, url, section } of pages) {
      let group = groups.at(-1);
      if (!group || (group.section ?? '') !== section) {
        group = { ...(section ? { section } : {}), items: [] };
        groups.push(group);
      }
      group.items.push({
        label,
        icon,
        path: url === '/' ? CONTROL_ROOM : url.slice(1),
        routerLink: url,
      });
    }
    groups.splice(-1, 0, {
      items: [
        {
          label: 'Help',
          icon: 'pi pi-question-circle',
          path: 'help',
          items: [
            // It is no page of the app: the frame has no link for it, so a command opens it.
            ...(help
              ? [
                  {
                    label: 'Documentation',
                    icon: 'pi pi-book',
                    path: 'help/documentation',
                    command: () => void this.window?.open(help, '_blank', 'noopener'),
                  },
                ]
              : []),
            {
              label: 'First steps',
              icon: 'pi pi-flag',
              path: 'first-steps',
              routerLink: '/first-steps',
            },
          ],
        },
      ],
    });
    return groups;
  });
  private readonly pause = inject(PauseAction);
  /** An action of the whole app is in the top bar, such as **Pause**; one of a page is in its header. */
  protected readonly topbarActions = computed<HxTopbarActionConfig[]>(() => {
    const pause = this.pause.template();
    return [
      { action: { id: 'trail', template: this.trail() }, position: 'start' },
      ...(pause ? [{ action: { id: 'pause', template: pause } }] : []),
      { action: 'darkMode' },
      { action: { id: 'person', template: this.person() } },
    ];
  });
  /** Opens the palette from the navigation, which in a narrow window is a drawer over the page. */
  protected search(): void {
    if (this.navigation.mobileMenuActive()) {
      this.navigation.closeMobileMenu();
      // The palette gives the focus back to what had it, and the drawer is out of sight.
      this.host.querySelector<HTMLElement>('.layout-menu-button')?.focus();
    }
    // Once the page is no longer inert, its controls can be found.
    afterNextRender(() => this.palette()?.open(), { injector: this.injector });
  }
  /**
   * Enter on an entry of the navigation without a route, such as "Documentation": it has no `href`, so the
   * browser does not click it, and the frame handles Enter only for an entry with entries below.
   */
  protected activate(event: Event): void {
    const entry = event.target as HTMLElement;
    if (entry.matches('a.helix-nav-rail-link:not([href]):not([role="button"])')) {
      event.preventDefault();
      entry.click();
    }
  }
  private readonly filter = injectRepoFilter();
  /** The number of entries of "Needs you", as the control room shows it. */
  private readonly waiting = computed(() => {
    const state = this.store.state();
    return state && this.store.view() === 'ready'
      ? needsYou(state, this.filter.repo(), this.now()).length
      : 0;
  });

  constructor() {
    // The dark mode button of Helix 23 has an icon alone and no input for its name. It is drawn
    // anew when the width changes, so it is named after every render.
    const host = this.host;
    afterEveryRender(() => {
      const nav = host.querySelector('.helix-nav-rail-nav');
      const search = this.navSearch()?.nativeElement;
      if (nav && search && search.nextElementSibling !== nav) {
        nav.before(search);
      }
      const button = host.querySelector('hx-dark-mode-action button');
      button?.setAttribute('aria-label', 'Toggle dark mode');
      button?.setAttribute('title', 'Toggle dark mode');
    });
    const title = inject(Title);
    const page = inject(PageTitle).page;
    effect(() => title.setTitle(this.waiting() ? `(${this.waiting()}) ${page()}` : page()));
    // The frame marks the entry whose `path` starts the path it has stored, which covers the pages
    // below an entry. The start page, the activity by repository and the page of an item, which
    // belong to the control room, are marked as that: `/items` alone is the entry of the list.
    // They have no such start: they are stored as the control room. An effect runs after the frame
    // stored the URL.
    const navigation = this.navigation;
    effect(() => {
      const path = navigation.activePath();
      if (path !== null && /^\/?($|[?#;]|items\/|activity($|[?#;]))/.test(path)) {
        navigation.setActivePath(CONTROL_ROOM);
      }
    });
    void inject(Follower).start();
  }
}
