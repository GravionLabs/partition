import {
  afterEveryRender,
  ChangeDetectionStrategy,
  Component,
  computed,
  effect,
  ElementRef,
  inject,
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
import { PageLoad } from './page-load';
import { Palette } from './palette/palette';
import { pages } from './palette/pages';
import { PageTitle } from './page-title';
import { needsYou } from './room/needs';
import { injectNow, injectRepoFilter } from './room/page';
import { relative } from './room/time';

/**
 * The path by which the frame knows the entry of the control room. It is no route: the page is at
 * `/`, and the frame matches no entry against the empty path.
 */
const CONTROL_ROOM = 'control-room';

/** The frame: navigation, top bar, status bar. The pages render in its router outlet, once there is a state. */
@Component({
  selector: 'app-root',
  imports: [Account, Gate, HxKbd, HxPopover, HxStatusItem, HxWebLayout, PageLoad, Palette],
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
    /* The filter of the navigation finds nothing but its own entries: the search of the app, in the
       top bar, takes its place. */
    :host ::ng-deep .helix-nav-rail-search {
      display: none;
    }
    .search {
      position: relative;
      display: inline-flex;
      align-items: center;
      justify-content: center;
      gap: var(--h-space-2);
      min-width: 2rem;
      height: 2rem;
      padding: 0 var(--h-space-2);
      color: inherit;
      font: inherit;
      background: transparent;
      border: 1px solid var(--h-content-border-color);
      border-radius: var(--h-border-radius-md);
      cursor: pointer;
    }
    @media (width < 600px) {
      .search hx-kbd {
        display: none;
      }
      /* Out of sight, but still the name of the button. */
      .search span {
        position: absolute;
        width: 1px;
        height: 1px;
        overflow: hidden;
        clip-path: inset(50%);
        white-space: nowrap;
      }
    }
    /* One line does not hold the state, the version and a warning on a narrow window: two do. */
    @media (width < 600px) {
      :host ::ng-deep .layout-wrapper {
        --helix-status-bar-height: 3rem;
      }
      :host ::ng-deep .hx-status-bar,
      :host ::ng-deep .hx-status-bar .hx-status-end {
        flex-wrap: wrap;
        align-content: center;
      }
    }
    /* A page names itself once, in its header: the top bar does not repeat it. A page without a
       header of its own, such as the settings, keeps the name there. */
    :host:has(hx-page-header:not(.layout-topbar-title)) ::ng-deep .layout-topbar-title {
      display: none;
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
    <ng-template #search>
      <button
        type="button"
        class="search"
        aria-haspopup="dialog"
        [attr.aria-keyshortcuts]="searchShortcut.aria"
        (click)="palette()?.open()"
      >
        <i class="pi pi-search" aria-hidden="true"></i>
        <span>Search</span>
        <hx-kbd size="sm" [keys]="searchShortcut.keys" aria-hidden="true" />
      </button>
    </ng-template>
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
            <hx-status-item tone="error" [title]="red.detail">
              <i class="pi pi-times-circle" aria-hidden="true"></i>&nbsp;{{ red.words }}
            </hx-status-item>
          }
          @if (differing(); as differing) {
            <hx-status-item tone="warn" [title]="differing.detail">
              <i class="pi pi-exclamation-triangle" aria-hidden="true"></i>&nbsp;{{
                differing.words
              }}
            </hx-status-item>
          }
        </ng-container>
      </hx-web-layout>
      <app-palette />
    } @else {
      <app-gate />
    }
    <!-- Always there: the code of the first page may fail before there is a state. -->
    <app-page-load />
  `,
})
export class App {
  protected readonly session = inject(Session);
  protected readonly me = inject(Me);
  private readonly docs = inject(Docs);
  private readonly window = inject(DOCUMENT).defaultView;
  protected readonly store = inject(StateStore);
  private readonly person = viewChild.required<TemplateRef<unknown>>('person');
  private readonly search = viewChild.required<TemplateRef<unknown>>('search');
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
  protected readonly redBases = computed(() => {
    const red = this.store.state()?.red_bases ?? [];
    if (!red.length) {
      return null;
    }
    return {
      words: red.length === 1 ? `The base of ${red[0].repo} is red` : `${red.length} bases are red`,
      detail: red.map((b) => `${b.repo}: ${b.branch}`).join(', '),
    };
  });
  /** The warning about workers that run another version than the dispatcher; none without one. */
  protected readonly differing = computed(() => {
    const workers = this.store.state()?.workers ?? [];
    const found = workers.filter((w) => w.version_differs);
    if (!found.length) {
      return null;
    }
    // Two users may give a worker the same name.
    const names = found.map((w) =>
      workers.some((o) => o !== w && o.name === w.name) ? `${w.user}/${w.name}` : w.name,
    );
    return {
      words: `${names.join(', ')} ${found.length === 1 ? 'runs' : 'run'} another version`,
      detail: found.map((w, i) => `${names[i]}: ${w.version ?? 'unknown'}`).join(', '),
    };
  });
  /**
   * The pages of the app, and "Help" with the checklist of the first steps and, unless the links
   * into the documentation are off, the documentation.
   */
  protected readonly navGroups = computed<HxNavGroup[]>(() => {
    const help = this.docs.url();
    return [
      {
        items: [
          ...pages.map(({ label, icon, url }) => ({
            label,
            icon,
            path: url === '/' ? CONTROL_ROOM : url.slice(1),
            routerLink: url,
          })),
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
      },
    ];
  });
  protected readonly topbarActions = computed<HxTopbarActionConfig[]>(() => [
    { action: { id: 'search', template: this.search() } },
    { action: 'darkMode' },
    { action: { id: 'person', template: this.person() } },
  ]);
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
    const host = inject<ElementRef<HTMLElement>>(ElementRef).nativeElement;
    afterEveryRender(() => {
      const button = host.querySelector('hx-dark-mode-action button');
      button?.setAttribute('aria-label', 'Toggle dark mode');
      button?.setAttribute('title', 'Toggle dark mode');
    });
    const title = inject(Title);
    const page = inject(PageTitle).page;
    effect(() => title.setTitle(this.waiting() ? `(${this.waiting()}) ${page()}` : page()));
    // The frame marks the entry whose `path` starts the path it has stored, which covers the pages
    // below an entry. The start page and the page of an item, which belongs to the control room,
    // are marked as that: `/items` alone is the entry of the list. They have no such
    // start: they are stored as the control room. An effect runs after the frame stored the URL.
    const navigation = inject(HxNavigationState);
    effect(() => {
      const path = navigation.activePath();
      if (path !== null && /^\/?($|[?#;]|items\/)/.test(path)) {
        navigation.setActivePath(CONTROL_ROOM);
      }
    });
    void inject(Follower).start();
  }
}
