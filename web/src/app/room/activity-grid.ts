import { DOCUMENT } from '@angular/common';
import {
  ChangeDetectionStrategy,
  Component,
  computed,
  DestroyRef,
  inject,
  input,
  signal,
} from '@angular/core';
import { RouterLink } from '@angular/router';
import { HxButton, HxSkeleton } from '@gravionlabs/helix-ui';
import type { ReadActivity, ReadSpan } from '../data/read-activity';
import { activityGrid, columnMs, happened, type Column } from './activity';
import { ActivityLines, type Chosen, type Row } from './activity-lines';
import { narrowBelow } from './board';
import { FOLDS_STORAGE } from './folds';
import { day, exact, timeOfDay } from './time';

/** Where the browser keeps whether the rows per repository are shown. */
export const unfoldedKey = 'partition.control-room.repositories';

const none: ReadActivity = { version: 1, since: '', until: '', read_at: '', merges: [], spans: [] };

/** The route of the page of an item. */
const itemRoute = (repo: string, number: number) => ['/items', ...repo.split('/'), String(number)];

/**
 * Yesterday and today at a glance (activity.ts): when something was merged, when the instance was
 * idle and when new trouble began; unfolded the same per repository, and below the grid what
 * happened in a chosen column.
 */
@Component({
  selector: 'app-activity-grid',
  imports: [ActivityLines, HxButton, HxSkeleton, RouterLink],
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
    .legend {
      display: flex;
      flex-wrap: wrap;
      gap: var(--h-space-1) var(--h-space-4);
      margin: 0;
      padding: 0;
      list-style: none;
      font-size: 0.875rem;
    }
    .legend li {
      display: flex;
      align-items: center;
      gap: var(--h-space-1);
    }
    .swatch {
      width: 0.75rem;
      height: 0.75rem;
      forced-color-adjust: none;
    }
    .merged {
      background: var(--h-text-color);
    }
    .hatched {
      background: repeating-linear-gradient(
        45deg,
        transparent 0 2px,
        var(--h-text-muted-color) 2px 3px,
        transparent 3px 5px
      );
      border: 1px solid var(--h-content-border-color);
    }
    .red {
      background: var(--h-badge-danger-background);
    }
    .person {
      background: var(--h-badge-warn-background);
    }
    .details {
      margin-top: var(--h-space-3);
      overflow-wrap: anywhere;
    }
    h3 {
      margin: 0 0 var(--h-space-1);
      font-size: var(--h-font-size-md);
    }
    .details ul {
      margin: 0;
      padding-left: 1.25rem;
    }
    .details a {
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
              [rows]="rows()"
              [most]="grid().most"
              [narrow]="narrow()"
              [chosen]="chosen()"
              (picked)="choose($event)"
            />
            <div class="bottom">
              <ul class="legend" aria-label="Legend">
                <li><span class="swatch merged" aria-hidden="true"></span>Merged</li>
                <li><span class="swatch hatched" aria-hidden="true"></span>Idle (hatched)</li>
                <li><span class="swatch red" aria-hidden="true"></span>Red base</li>
                <li><span class="swatch person" aria-hidden="true"></span>Needs a person</li>
              </ul>
              <button
                hx-button
                type="button"
                severity="secondary"
                size="small"
                aria-controls="time-grid-repos"
                [attr.aria-expanded]="unfolded()"
                (click)="unfold()"
              >
                {{ unfolded() ? 'Hide repositories' : 'Show repositories' }}
              </button>
            </div>
            <div id="time-grid-repos" [hidden]="!unfolded()">
              @if (unfolded()) {
                @if (repoRows().length) {
                  <app-activity-lines
                    split
                    label="Repositories in quarter hours"
                    [rows]="repoRows()"
                    [most]="grid().most"
                    [narrow]="narrow()"
                    [chosen]="chosen()"
                    (picked)="choose($event)"
                  />
                } @else {
                  <p>No repository had a merge or a trouble in this time.</p>
                }
              }
            </div>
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

  private readonly storage = inject(FOLDS_STORAGE);
  protected readonly unfolded = signal(this.stored());
  protected readonly narrow = signal(false);
  protected readonly chosen = signal<Chosen | null>(null);
  protected readonly route = itemRoute;

  /** The column of now: within it the grid stays as it is. */
  private readonly quarter = computed(() => Math.floor(this.now() / columnMs) * columnMs);
  protected readonly grid = computed(() =>
    activityGrid(this.activity() ?? none, this.quarter(), this.repo(), this.narrow()),
  );
  protected readonly rows = computed<Row[]>(() =>
    this.grid().lines.map((line) => ({ repo: '', line })),
  );
  protected readonly repoRows = computed<Row[]>(() =>
    this.grid().repos.flatMap((r) => r.lines.map((line) => ({ repo: r.repo, line }))),
  );

  /** The chosen column, none when it left the grid, as with a new day. */
  private readonly column = computed<Column | undefined>(() => {
    const at = this.chosen();
    if (!at) {
      return undefined;
    }
    const rows = at.repo ? (this.unfolded() ? this.repoRows() : []) : this.rows();
    return rows
      .filter((r) => r.repo === at.repo)
      .flatMap((r) => r.line.columns)
      .find((c) => c.from === at.from);
  });

  protected readonly details = computed(() => {
    const activity = this.activity();
    const column = this.column();
    if (!activity || !column) {
      return null;
    }
    const repo = this.chosen()!.repo;
    const found = happened(activity, repo || this.repo(), column);
    const when = `${day(column.from)}, ${timeOfDay(column.from)} to ${timeOfDay(column.to)}`;
    return { ...found, title: repo ? `${repo}, ${when}` : when };
  });

  constructor() {
    const media = inject(DOCUMENT).defaultView!.matchMedia(narrowBelow);
    const resize = () => this.narrow.set(media.matches);
    resize();
    media.addEventListener('change', resize);
    inject(DestroyRef).onDestroy(() => media.removeEventListener('change', resize));
  }

  protected since(span: ReadSpan): string {
    return exact(Date.parse(span.from));
  }

  protected choose(chosen: Chosen): void {
    this.chosen.set(chosen);
  }

  protected unfold(): void {
    const open = !this.unfolded();
    this.unfolded.set(open);
    try {
      this.storage?.setItem(unfoldedKey, String(open));
    } catch {
      // Not kept: the choice holds until the page goes.
    }
  }

  private stored(): boolean {
    try {
      return this.storage?.getItem(unfoldedKey) === 'true';
    } catch {
      return false;
    }
  }
}
