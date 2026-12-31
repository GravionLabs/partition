import { ChangeDetectionStrategy, Component, computed } from '@angular/core';
import { HxEmptyState, HxPageHeader, HxSkeleton } from '@gravionlabs/helix-ui';
import { ActivityDetails } from './activity-details';
import { ActivityLegend } from './activity-legend';
import { ActivityLines } from './activity-lines';
import { injectActivity, injectActivityView } from './activity-view';
import { injectNow, injectRepoFilter } from './page';
import { RepoFilter } from './repo-filter';

/**
 * Yesterday and today per repository (activity.ts): its merges, its red base and what needs a
 * person, and below the lines what happened in a chosen column.
 */
@Component({
  selector: 'app-activity-page',
  imports: [
    ActivityDetails,
    ActivityLegend,
    ActivityLines,
    HxEmptyState,
    HxPageHeader,
    HxSkeleton,
    RepoFilter,
  ],
  changeDetection: ChangeDetectionStrategy.OnPush,
  styles: `
    :host {
      display: block;
      min-width: 0;
      overflow-wrap: anywhere;
    }
    app-activity-legend {
      display: block;
      margin-top: var(--h-space-3);
    }
    .sr-only {
      position: absolute;
      width: 1px;
      height: 1px;
      overflow: hidden;
      clip-path: inset(50%);
      white-space: nowrap;
    }
  `,
  template: `
    <hx-page-header title="Activity by repository">
      <div hxPageActions class="page-actions">
        <app-repo-filter [repo]="filter.repo()" [repos]="repos()" />
      </div>
    </hx-page-header>
    @if (activity.failed()) {
      <p role="alert">The activity could not be read. It is asked for again every minute.</p>
    }
    @if (activity.value(); as read) {
      @if (view.rows().length) {
        <h2 class="sr-only">Lines per repository</h2>
        <app-activity-lines
          split
          label="Repositories in quarter hours"
          [rows]="view.rows()"
          [most]="view.grid().most"
          [narrow]="view.narrow()"
          [chosen]="view.chosen()"
          (picked)="view.chosen.set($event)"
        />
        <app-activity-legend />
        <app-activity-details
          [activity]="read"
          [column]="view.column()"
          [line]="view.chosen()?.repo ?? ''"
          [repo]="filter.repo()"
        />
      } @else {
        <hx-empty-state icon="pi pi-chart-bar" [title]="nothing()" />
      }
    } @else if (!activity.failed()) {
      <hx-skeleton height="12rem" />
      <span class="sr-only" role="status">Reading the activity …</span>
    }
  `,
})
export class ActivityPage {
  protected readonly filter = injectRepoFilter();
  protected readonly activity = injectActivity();
  protected readonly view = injectActivityView({
    activity: this.activity.value,
    now: injectNow(),
    repo: this.filter.repo,
    rowsOf: (grid) => grid.repos.flatMap((r) => r.lines.map((line) => ({ repo: r.repo, line }))),
  });
  /** Those of the state, and those the activity names besides. */
  protected readonly repos = computed(() => {
    const read = this.activity.value();
    const named = [...(read?.merges ?? []), ...(read?.spans ?? [])].flatMap((x) =>
      x.repo ? [x.repo] : [],
    );
    return [...new Set([...this.filter.repos(), ...named])].sort();
  });
  protected readonly nothing = computed(() => {
    const repo = this.filter.repo();
    return repo
      ? `${repo} had no merge and no trouble in this time.`
      : 'No repository had a merge or a trouble in this time.';
  });

}
