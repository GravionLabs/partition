import { ChangeDetectionStrategy, Component, input } from '@angular/core';
import { RouterLink } from '@angular/router';
import { HxTag } from '@gravionlabs/helix-ui';
import type { ReadReportRelease } from '../data/read';
import { outcome } from '../releases/releases';
import { Ago } from '../room/ago';
import { number } from '../room/format';
import { span } from '../room/time';
import { FigureSection } from './figure-section';
import type { Figure } from './quality';

/** The figures of the releases that ended in the period, and these releases. */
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
  `,
  template: `
    @if (releases().ended.length) {
      <app-figure-section
        heading="Releases"
        [figures]="releases().figures"
        [details]="details()"
      />
      <ul aria-label="Releases that ended in the period, the newest first">
        @for (release of releases().ended; track release.repo + '#' + release.number) {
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
  `,
})
export class ReleaseSection {
  readonly releases = input.required<{ figures: Figure[]; ended: ReadReportRelease[] }>();
  readonly days = input.required<number>();
  readonly details = input.required<boolean>();
  readonly now = input.required<number>();
  protected readonly outcomeOf = outcome;
  protected readonly count = number;
  protected readonly duration = (r: ReadReportRelease) => span(0, r.duration_seconds * 1000);
  protected readonly name = (r: ReadReportRelease) =>
    `${r.repo} release ${r.number}` + (r.version ? ` · ${r.version}` : '');
}
