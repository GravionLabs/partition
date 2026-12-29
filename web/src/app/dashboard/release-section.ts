import { ChangeDetectionStrategy, Component, computed, input } from '@angular/core';
import { RouterLink } from '@angular/router';
import { HxTag } from '@gravionlabs/helix-ui';
import type { ReadReportRelease } from '../data/read';
import { outcome } from '../releases/releases';
import { Ago } from '../room/ago';
import { number } from '../room/format';
import { span } from '../room/time';
import { FigureSection } from './figure-section';
import type { Figure } from './quality';

/** How many releases the dashboard lists; the table of all releases has the others. */
const shown = 3;

/** The figures of the releases that ended in the period, and the last ones of these releases. */
@Component({
  selector: 'app-release-section',
  imports: [Ago, FigureSection, HxTag, RouterLink],
  changeDetection: ChangeDetectionStrategy.OnPush,
  styles: `
    :host {
      display: block;
      min-width: 0;
      margin-bottom: var(--h-space-6);
    }
    h2 {
      font-size: var(--h-font-size-lg);
    }
    app-figure-section {
      margin-bottom: var(--h-space-4);
    }
    ul {
      margin: 0;
      padding: 0;
      list-style: none;
    }
    li {
      display: flex;
      flex-wrap: wrap;
      align-items: center;
      gap: var(--h-space-1) var(--h-space-3);
      margin-bottom: var(--h-space-2);
      font-size: var(--h-font-size-sm);
      overflow-wrap: anywhere;
    }
    a {
      color: var(--h-primary-color);
    }
    .all {
      margin: 0;
    }
  `,
  template: `
    @if (releases().ended.length) {
      <app-figure-section
        heading="Releases"
        [figures]="releases().figures"
        [details]="details()"
      />
      <ul aria-label="The releases that ended last, the newest first">
        @for (release of newest(); track release.repo + '#' + release.number) {
          @let how = outcomeOf(release.step);
          <li>
            <hx-tag [severity]="how.severity" [icon]="how.icon" [value]="how.value" />
            @if (release.url) {
              <a [href]="release.url" target="_blank" rel="noopener noreferrer">{{
                name(release)
              }}</a>
            } @else {
              <a
                routerLink="/releases"
                [queryParams]="{ repo: release.repo }"
                queryParamsHandling="replace"
                >{{ name(release) }}</a
              >
            }
            <span>
              after {{ duration(release) }}, ended <app-ago [at]="release.ended_at" [now]="now()" />
            </span>
          </li>
        }
      </ul>
    } @else {
      <h2>Releases</h2>
      <p>No release ended in these {{ count(days()) }} days.</p>
    }
    <p class="all">
      <a
        routerLink="/releases/all"
        [queryParams]="allParams()"
        queryParamsHandling="replace"
        >All {{ count(releases().ended.length) }}
        {{ releases().ended.length === 1 ? 'release' : 'releases' }}</a
      >
    </p>
  `,
})
export class ReleaseSection {
  readonly releases = input.required<{ figures: Figure[]; ended: ReadReportRelease[] }>();
  readonly days = input.required<number>();
  readonly details = input.required<boolean>();
  readonly now = input.required<number>();
  /** The repository of the dashboard, `''` for all. */
  readonly repo = input.required<string>();
  /** The releases that ended last; as sent they are in the order of their start. */
  protected readonly newest = computed(() =>
    [...this.releases().ended]
      .sort((a, b) => Date.parse(b.ended_at) - Date.parse(a.ended_at) || b.number - a.number)
      .slice(0, shown),
  );
  protected readonly allParams = computed(() => ({
    days: this.days(),
    ...(this.repo() && { repo: this.repo() }),
  }));
  protected readonly outcomeOf = outcome;
  protected readonly count = number;
  protected readonly duration = (r: ReadReportRelease) => span(0, r.duration_seconds * 1000);
  protected readonly name = (r: ReadReportRelease) =>
    `${r.repo} release ${r.number}` + (r.version ? ` · ${r.version}` : '');
}
