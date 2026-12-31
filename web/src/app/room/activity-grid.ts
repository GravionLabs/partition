import { ChangeDetectionStrategy, Component, input } from '@angular/core';
import { RouterLink } from '@angular/router';
import { HxSkeleton } from '@gravionlabs/helix-ui';
import type { ReadActivity } from '../data/read-activity';
import { ActivityDetails } from './activity-details';
import { ActivityLegend } from './activity-legend';
import { ActivityLines } from './activity-lines';
import { injectActivityView } from './activity-view';

/**
 * Yesterday and today at a glance (activity.ts): when something was merged, when the instance was
 * idle and when new trouble began; below the grid what happened in a chosen column, and a link to
 * the page with the lines per repository.
 */
@Component({
  selector: 'app-activity-grid',
  imports: [ActivityDetails, ActivityLegend, ActivityLines, HxSkeleton, RouterLink],
  changeDetection: ChangeDetectionStrategy.OnPush,
  styles: `
    :host {
      display: block;
      margin-bottom: var(--h-space-6);
    }
    .frame {
      position: relative;
    }
    .reading > .body {
      visibility: hidden;
    }
    .reading hx-skeleton {
      position: absolute;
      inset: 0;
    }
    .bottom {
      display: flex;
      flex-wrap: wrap;
      align-items: center;
      justify-content: space-between;
      gap: var(--h-space-2);
    }
    .bottom a {
      color: var(--h-primary-color);
      text-decoration: underline;
    }
    .sr-only {
      position: absolute;
      width: 1px;
      height: 1px;
      overflow: hidden;
      clip-path: inset(50%);
      white-space: nowrap;
    }
    .failure {
      margin: 0 0 var(--h-space-2);
    }
  `,
  template: `
    <section aria-labelledby="time-grid">
      <h2 id="time-grid" class="sr-only">Time grid</h2>
      @if (failed()) {
        <p class="failure" role="status">The time grid could not be read.</p>
      }
      @if (activity() || !failed()) {
        <div class="frame" [class.reading]="!activity()">
          <div class="body">
            <app-activity-lines
              label="Yesterday and today in quarter hours"
              [rows]="view.rows()"
              [most]="view.grid().most"
              [narrow]="view.narrow()"
              [chosen]="view.chosen()"
              (picked)="view.chosen.set($event)"
            />
            <div class="bottom">
              <app-activity-legend idle />
              <a routerLink="/activity" queryParamsHandling="preserve">Activity by repository</a>
            </div>
            <app-activity-details
              [activity]="activity()"
              [column]="view.column()"
              [repo]="repo()"
            />
          </div>
          @if (!activity()) {
            <hx-skeleton height="100%" />
            <span class="sr-only" role="status">Reading the time grid …</span>
          }
        </div>
      }
    </section>
  `,
})
export class ActivityGrid {
  /** The answer of GET /v1/activity, null until it is read. */
  readonly activity = input.required<ReadActivity | null>();
  readonly failed = input.required<boolean>();
  /** The time of the dispatcher. */
  readonly now = input.required<number>();
  /** The repository of the filter, "" for every one. */
  readonly repo = input.required<string>();

  protected readonly view = injectActivityView({
    activity: this.activity,
    now: this.now,
    repo: this.repo,
    rowsOf: (grid) => grid.lines.map((line) => ({ repo: '', line })),
  });
}
