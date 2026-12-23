import { ChangeDetectionStrategy, Component, computed, inject } from '@angular/core';
import { HelixPageHeader } from '@gravionlabs/helix-shell';
import { DashboardStore } from '../data/dashboard.store';
import { KeepFocus } from './keep-focus';
import { injectNow, injectRepoFilter } from './page';
import { RepoFilter } from './repo-filter';
import { Workers } from './workers';

/** The workers side by side, with the sessions in their slots. */
@Component({
  selector: 'app-workers-page',
  imports: [HelixPageHeader, KeepFocus, RepoFilter, Workers],
  changeDetection: ChangeDetectionStrategy.OnPush,
  styles: `
    :host {
      display: block;
      min-width: 0;
    }
  `,
  template: `
    <helix-page-header title="Workers" subtitle="Who does the work?" />
    @if (store.state(); as state) {
      <app-repo-filter [repo]="filter.repo()" [repos]="filter.repos()" />
      <div appKeepFocus>
        <app-workers
          class="wide"
          [workers]="state.workers"
          [now]="now()"
          [sessions]="sessions()"
          [repo]="filter.repo()"
          [repos]="filter.named()"
        />
      </div>
    }
  `,
})
export class WorkersPage {
  protected readonly store = inject(DashboardStore);
  protected readonly filter = injectRepoFilter();
  protected readonly now = injectNow();
  protected readonly sessions = computed(() => this.store.state()?.leases ?? []);
}
