import {
  ChangeDetectionStrategy,
  Component,
  computed,
  inject,
  TemplateRef,
  viewChild,
} from '@angular/core';
import {
  HelixAppLayout,
  type HelixNavGroup,
  type HelixTopbarActionConfig,
  LayoutStore,
} from '@gravionlabs/helix-shell';
import { Session } from './auth/session';
import { DashboardStore } from './data/dashboard.store';
import { Follower } from './data/follower';
import { Gate } from './gate';

/** The frame: navigation, top bar, status bar. The pages render in its router outlet, once there is a state. */
@Component({
  selector: 'app-root',
  imports: [Gate, HelixAppLayout],
  styles: `
    .person {
      max-width: 8rem;
      overflow: hidden;
      text-overflow: ellipsis;
      white-space: nowrap;
    }
    /* The class of helix-shell styles its own template only. */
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
  // The dark mode button is our own: the one of helix-shell has static style attributes,
  // which the content security policy of internal/web blocks.
  template: `
    <ng-template #darkMode>
      <button
        type="button"
        class="layout-topbar-action"
        aria-label="Dark mode"
        [attr.aria-pressed]="store.isDarkTheme()"
        (click)="store.toggleDarkMode()"
      >
        <i class="pi" [class]="store.isDarkTheme() ? 'pi-moon' : 'pi-sun'" aria-hidden="true"></i>
      </button>
    </ng-template>
    <ng-template #person>
      <span role="status">
        @if (dashboard.connection() === 'lost') {
          Connection lost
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
    @if (dashboard.view() === 'ready') {
    <helix-app-layout
      appTitle="partition"
      brandIcon="favicon.svg"
      statusBarBrand="partition"
      [navGroups]="navGroups"
      [topbarActions]="topbarActions()"
    />
    } @else {
      <app-gate />
    }
  `,
})
export class App {
  protected readonly store = inject(LayoutStore);
  protected readonly session = inject(Session);
  protected readonly dashboard = inject(DashboardStore);
  private readonly darkMode = viewChild.required<TemplateRef<unknown>>('darkMode');
  private readonly person = viewChild.required<TemplateRef<unknown>>('person');
  protected readonly navGroups: HelixNavGroup[] = [
    {
      items: [
        { label: 'Control room', icon: 'pi pi-home', routerLink: '/' },
        { label: 'Board', icon: 'pi pi-objects-column', routerLink: '/board' },
        { label: 'Workers', icon: 'pi pi-server', routerLink: '/workers' },
        { label: 'Dashboard', icon: 'pi pi-chart-line', routerLink: '/dashboard' },
        { label: 'Settings', icon: 'pi pi-cog', routerLink: '/settings' },
      ],
    },
  ];
  protected readonly topbarActions = computed<HelixTopbarActionConfig[]>(() => [
    { action: { id: 'darkMode', template: this.darkMode() } },
    { action: { id: 'person', template: this.person() } },
  ]);

  constructor() {
    void inject(Follower).start();
  }
}
