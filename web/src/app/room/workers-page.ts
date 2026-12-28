import { ChangeDetectionStrategy, Component, inject } from '@angular/core';
import { HxPageHeader } from '@gravionlabs/helix-ui';
import { StateStore } from '../data/state.store';
import { KeepFocus } from './keep-focus';
import { injectNow, injectRepoFilter } from './page';
import { RepoFilter } from './repo-filter';
import { UpdatePanel } from './update-panel';
import { WorkerCards } from './worker-cards';

/** The workers side by side, each with its health, slots and work. */
@Component({
  selector: 'app-workers-page',
  imports: [HxPageHeader, KeepFocus, RepoFilter, UpdatePanel, WorkerCards],
  changeDetection: ChangeDetectionStrategy.OnPush,
  styles: `
    :host {
      display: block;
      min-width: 0;
    }
  `,
  template: `
    <hx-page-header title="Workers" subtitle="Who does the work?">
      <div hxPageActions class="page-actions">
        @if (store.state()) {
          <app-repo-filter [repo]="filter.repo()" [repos]="filter.repos()" />
        }
      </div>
    </hx-page-header>
    @if (store.state(); as state) {
      <div appKeepFocus>
        <app-update-panel [versions]="state" [now]="now()" />
        <app-worker-cards
          [workers]="state.workers"
          [versions]="state"
          [now]="now()"
          [sessions]="state.leases"
          [tasks]="state.tasks ?? []"
          [repo]="filter.repo()"
          [repos]="filter.named()"
        />
      </div>
    }
  `,
})
export class WorkersPage {
  protected readonly store = inject(StateStore);
  protected readonly filter = injectRepoFilter();
  protected readonly now = injectNow();
}
