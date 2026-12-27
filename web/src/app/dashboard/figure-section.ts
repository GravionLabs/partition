import { ChangeDetectionStrategy, Component, input } from '@angular/core';
import { RouterLink } from '@angular/router';
import { HxStatCard } from '@gravionlabs/helix-ui';
import { FigureHelp } from '../room/figure-help';
import { ChangeLine } from './change-line';
import type { Figure } from './quality';

/** A heading with a card per figure. */
@Component({
  selector: 'app-figure-section',
  imports: [ChangeLine, FigureHelp, HxStatCard, RouterLink],
  changeDetection: ChangeDetectionStrategy.OnPush,
  styles: `
    :host {
      display: block;
      margin-bottom: var(--h-space-4);
    }
    h2 {
      margin-block: 0 var(--h-space-3);
      font-size: var(--h-font-size-lg);
    }
    .cards {
      display: grid;
      gap: var(--h-space-4);
      grid-template-columns: repeat(auto-fit, minmax(min(13rem, 100%), 1fr));
    }
    p,
    ul {
      margin: var(--h-space-2) 0 0;
      font-size: var(--h-font-size-sm);
      overflow-wrap: anywhere;
    }
    ul {
      padding-left: var(--h-space-5);
    }
    a {
      color: var(--h-primary-color);
    }
    .counts,
    .bound {
      color: var(--h-text-muted-color);
    }
  `,
  template: `
    <h2>{{ heading() }}</h2>
    <div class="cards">
      @for (figure of figures(); track figure.label) {
        <hx-stat-card [label]="figure.label" [value]="figure.value">
          <app-figure-help inCard [name]="figure.label" />
          <p class="change">
            <app-change-line [change]="figure.change" [way]="figure.way" [tone]="figure.tone" />
          </p>
          @if (figure.lowerBound) {
            <p class="bound">Lower bound.</p>
          }
          @if (details()) {
            <p class="counts">{{ figure.counts }}</p>
            @if (figure.reasons; as reasons) {
              <p>Most frequent reasons:</p>
              <ul>
                @for (reason of reasons; track $index) {
                  <li>{{ reason }}</li>
                }
              </ul>
            }
            @if (figure.byRule; as rules) {
              <p>By rule:</p>
              <ul>
                @for (reason of rules; track $index) {
                  <li>{{ reason }}</li>
                }
              </ul>
            }
            @if (figure.bases; as bases) {
              <p>Repositories with the most time:</p>
              <ul>
                @for (base of bases; track $index) {
                  <li>{{ base }}</li>
                }
              </ul>
            }
            @if (figure.moreBases) {
              <p>{{ figure.moreBases }}</p>
            }
            @if (figure.kinds?.length) {
              <p>By kind:</p>
              <ul class="kinds">
                @for (kind of figure.kinds; track kind.kind) {
                  <li>{{ kind.kind }}: {{ kind.value }}</li>
                }
              </ul>
            }
            @if (figure.unkinded) {
              <p class="unkinded">{{ figure.unkinded }}</p>
            }
          }
          @if (figure.link; as link) {
            <p>
              <a
                routerLink="/items"
                [queryParams]="link.params"
                queryParamsHandling="replace"
                [attr.aria-label]="link.name"
                >{{ link.text }}</a
              >
            </p>
          }
        </hx-stat-card>
      }
    </div>
  `,
})
export class FigureSection {
  readonly heading = input.required<string>();
  readonly figures = input.required<Figure[]>();
  /** Whether the cards say what a figure counts, its reasons and its parts. */
  readonly details = input.required<boolean>();
}
