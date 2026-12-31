import { ChangeDetectionStrategy, Component, computed, input } from '@angular/core';
import { RouterLink } from '@angular/router';
import type { ReadActivity, ReadSpan } from '../data/read-activity';
import { happened, type Column } from './activity';
import { day, exact, timeOfDay } from './time';

/** The route of the page of an item. */
const itemRoute = (repo: string, number: number) => ['/items', ...repo.split('/'), String(number)];

/** What happened in a chosen column of the time grid, with links to the items. */
@Component({
  selector: 'app-activity-details',
  imports: [RouterLink],
  changeDetection: ChangeDetectionStrategy.OnPush,
  styles: `
    :host {
      display: block;
    }
    .details {
      margin-top: var(--h-space-3);
      overflow-wrap: anywhere;
    }
    h3 {
      margin: 0 0 var(--h-space-1);
      font-size: var(--h-font-size-md);
    }
    ul {
      margin: 0;
      padding-left: 1.25rem;
    }
    a {
      text-decoration: underline;
    }
  `,
  template: `
    @if (details(); as d) {
      <div class="details" role="region" aria-labelledby="time-grid-chosen">
        <h3 id="time-grid-chosen">{{ d.title }}</h3>
        <ul>
          @for (m of d.merges; track m.repo + m.number + m.time) {
            <li>
              Merged
              <a [routerLink]="route(m.repo, m.number)" queryParamsHandling="preserve"
                >{{ m.repo }}#{{ m.number }} {{ m.title }}</a
              >
            </li>
          }
          @for (s of d.spans; track s.kind + s.repo + s.number + s.from) {
            <li>
              @switch (s.kind) {
                @case ('base_red') {
                  Red base of {{ s.repo }}
                }
                @case ('handover') {
                  Needs a person:
                  <a [routerLink]="route(s.repo!, s.number!)" queryParamsHandling="preserve"
                    >{{ s.repo }}#{{ s.number }} {{ s.title }}</a
                  >
                }
                @case ('release_waiting') {
                  Needs a person: release {{ s.number }} of {{ s.repo }} waits
                }
                @default {
                  Idle
                }
              }
              since {{ since(s) }}
            </li>
          }
        </ul>
        @if (!d.merges.length && !d.spans.length) {
          <p>Nothing happened.</p>
        }
      </div>
    }
  `,
})
export class ActivityDetails {
  /** The answer of GET /v1/activity, null until it is read. */
  readonly activity = input.required<ReadActivity | null>();
  readonly column = input.required<Column | undefined>();
  /** The repository of the line of the column, "" for the line of every one. */
  readonly line = input('');
  /** The repository of the filter, "" for every one. */
  readonly repo = input.required<string>();

  protected readonly route = itemRoute;
  protected readonly details = computed(() => {
    const activity = this.activity();
    const column = this.column();
    if (!activity || !column) {
      return null;
    }
    const line = this.line();
    const found = happened(activity, line || this.repo(), column);
    const when = `${day(column.from)}, ${timeOfDay(column.from)} to ${timeOfDay(column.to)}`;
    return { ...found, title: line ? `${line}, ${when}` : when };
  });

  protected since(span: ReadSpan): string {
    return exact(Date.parse(span.from));
  }
}
