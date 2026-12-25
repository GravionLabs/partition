import {
  ChangeDetectionStrategy,
  Component,
  computed,
  inject,
  TemplateRef,
  viewChild,
} from '@angular/core';
import { HxWebLayout, type HxNavGroup, type HxTopbarActionConfig } from '@gravionlabs/helix-app/web';
import { Session } from './auth/session';
import { StateStore } from './data/state.store';
import { Follower } from './data/follower';
import { Gate } from './gate';

/** The frame: navigation, top bar, status bar. The pages render in its router outlet, once there is a state. */
@Component({
  selector: 'app-root',
  imports: [Gate, HxWebLayout],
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
  `,
})
export class App {
  protected readonly session = inject(Session);
  protected readonly store = inject(StateStore);
  private readonly person = viewChild.required<TemplateRef<unknown>>('person');
  protected readonly navGroups: HxNavGroup[] = [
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
  protected readonly topbarActions = computed<HxTopbarActionConfig[]>(() => [
    { action: 'darkMode' },
    { action: { id: 'person', template: this.person() } },
  ]);

  constructor() {
    void inject(Follower).start();
  }
}
