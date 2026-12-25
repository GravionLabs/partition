import {
  ChangeDetectionStrategy,
  Component,
  computed,
  effect,
  inject,
  TemplateRef,
  viewChild,
} from '@angular/core';
import { Title } from '@angular/platform-browser';
import {
  HxNavigationState,
  HxWebLayout,
  type HxNavGroup,
  type HxTopbarActionConfig,
} from '@gravionlabs/helix-app/web';
import { Session } from './auth/session';
import { StateStore } from './data/state.store';
import { Follower } from './data/follower';
import { Gate } from './gate';
import { PageLoad } from './page-load';
import { PageTitle } from './page-title';
import { needsYou } from './room/needs';
import { injectNow, injectRepoFilter } from './room/page';

/**
 * The path by which the frame knows the entry of the control room. It is no route: the page is at
 * `/`, and the frame matches no entry against the empty path.
 */
const CONTROL_ROOM = 'control-room';

/** The frame: navigation, top bar, status bar. The pages render in its router outlet, once there is a state. */
@Component({
  selector: 'app-root',
  imports: [Gate, HxWebLayout, PageLoad],
  styles: `
    .person {
      max-width: 8rem;
      overflow: hidden;
      text-overflow: ellipsis;
      white-space: nowrap;
    }
    /* The class of the top bar of helix-app/web does not center a button of ours. */
    .sign-out {
      display: inline-flex;
      align-items: center;
      justify-content: center;
      width: 2rem;
      height: 2rem;
      padding: 0;
      color: inherit;
      background: transparent;
      border: 0;
      border-radius: var(--h-border-radius-md);
      cursor: pointer;
    }
  `,
  changeDetection: ChangeDetectionStrategy.OnPush,
  template: `
    <ng-template #person>
      <span role="status">
        @if (store.connection() === 'lost') {
          Connection lost
        } @else if (store.stale()) {
          Not up to date
        }
      </span>
      <span class="person" [title]="session.name()">{{ session.name() }}</span>
      <button
        type="button"
        class="layout-topbar-action sign-out"
        aria-label="Sign out"
        title="Sign out"
        (click)="session.signOut()"
      >
        <i class="pi pi-sign-out" aria-hidden="true"></i>
      </button>
    </ng-template>
    @if (store.view() === 'ready') {
    <hx-web-layout
      appTitle="partition"
      brandIcon="favicon.svg"
      statusBarBrand="partition"
      [navGroups]="navGroups"
      [topbarActions]="topbarActions()"
    />
    } @else {
      <app-gate />
    }
    <!-- Always there: the code of the first page may fail before there is a state. -->
    <app-page-load />
  `,
})
export class App {
  protected readonly session = inject(Session);
  protected readonly store = inject(StateStore);
  private readonly person = viewChild.required<TemplateRef<unknown>>('person');
  protected readonly navGroups: HxNavGroup[] = [
    {
      items: [
        { label: 'Control room', icon: 'pi pi-home', path: CONTROL_ROOM, routerLink: '/' },
        { label: 'Board', icon: 'pi pi-objects-column', path: 'board', routerLink: '/board' },
        { label: 'Workers', icon: 'pi pi-server', path: 'workers', routerLink: '/workers' },
        { label: 'Dashboard', icon: 'pi pi-chart-line', path: 'dashboard', routerLink: '/dashboard' },
        { label: 'Settings', icon: 'pi pi-cog', path: 'settings', routerLink: '/settings' },
      ],
    },
  ];
  protected readonly topbarActions = computed<HxTopbarActionConfig[]>(() => [
    { action: 'darkMode' },
    { action: { id: 'person', template: this.person() } },
  ]);
  private readonly filter = injectRepoFilter();
  private readonly now = injectNow();
  /** The number of entries of "Needs you", as the control room shows it. */
  private readonly waiting = computed(() => {
    const state = this.store.state();
    return state && this.store.view() === 'ready'
      ? needsYou(state, this.filter.repo(), this.now()).length
      : 0;
  });

  constructor() {
    const title = inject(Title);
    const page = inject(PageTitle).page;
    effect(() => title.setTitle(this.waiting() ? `(${this.waiting()}) ${page()}` : page()));
    // The frame marks the entry whose `path` starts the path it has stored, which covers the pages
    // below an entry. The start page and an item, which belongs to the control room, have no such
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
