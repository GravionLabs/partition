import { DOCUMENT, NgTemplateOutlet } from "@angular/common";
import {
  ChangeDetectionStrategy,
  Component,
  computed,
  DestroyRef,
  inject,
  signal,
} from "@angular/core";
import { toSignal } from "@angular/core/rxjs-interop";
import { ActivatedRoute, Router, RouterLink } from "@angular/router";
import { map } from "rxjs";
import { HxPageHeader } from "@gravionlabs/helix-ui";
import { injectFlows } from "../data/flows";
import { StateStore } from "../data/state.store";
import { number } from "./format";
import { Ago } from "./ago";
import { GitHubLink } from "./github-link";
import { KeepFocus } from "./keep-focus";
import { PriorityMark } from "./priority-mark";
import { injectNow, injectRepoFilter } from "./page";
import { RepoFilter } from "./repo-filter";
import { board, type Grouping, lanes, stepLists } from "./view";

/** Below this width the board is one list per step. */
export const narrowBelow = "(width < 640px)";

/**
 * The open items by step, in the order of the flows. In the lanes Running and
 * Waiting, or grouped by repository or user as `?group=` of the address says;
 * on a narrow screen one list per step.
 */
@Component({
  selector: "app-board",
  imports: [
    Ago,
    GitHubLink,
    HxPageHeader,
    KeepFocus,
    NgTemplateOutlet,
    PriorityMark,
    RepoFilter,
    RouterLink,
  ],
  changeDetection: ChangeDetectionStrategy.OnPush,
  styles: `
    :host {
      display: block;
      min-width: 0;
    }
    .group {
      display: flex;
      flex-wrap: wrap;
      align-items: center;
      gap: var(--h-space-2);
      margin-bottom: var(--h-space-4);
    }
    select {
      max-width: 100%;
      min-height: 2.5rem;
      font: inherit;
      color: var(--h-text-color);
      background: var(--h-content-background);
      border: 1px solid var(--h-content-border-color);
      border-radius: var(--h-border-radius-md);
    }
    /*
     * One grid for every lane, so a step keeps its column. Many columns scroll
     * inside the board, not the page.
     */
    .board {
      display: grid;
      grid-template-columns: repeat(var(--columns), minmax(13rem, 1fr));
      gap: var(--h-space-3);
      overflow-x: auto;
      padding-bottom: var(--h-space-2);
    }
    .lane {
      grid-column: 1 / -1;
      display: grid;
      grid-template-columns: subgrid;
      row-gap: var(--h-space-2);
    }
    h2,
    h3 {
      margin: 0;
      font-size: var(--h-font-size-lg);
      overflow-wrap: anywhere;
    }
    h3 {
      font-size: var(--h-font-size-md);
    }
    h2 span,
    h3 span {
      font-weight: 400;
      color: var(--h-text-muted-color);
    }
    .step span {
      display: block;
      font-size: var(--h-font-size-sm);
    }
    .lane-name {
      grid-column: 1 / -1;
      padding-top: var(--h-space-2);
      border-top: 2px solid var(--h-content-border-color);
    }
    /* In view while the board scrolls sideways. */
    .lane-name > div {
      position: sticky;
      left: 0;
      width: max-content;
      max-width: 100%;
    }
    .lane-name h2 span {
      margin-left: var(--h-space-2);
    }
    p > a {
      display: inline;
      padding: 0;
      font-size: inherit;
      color: var(--h-primary-color);
      text-decoration: underline;
    }
    p.empty {
      margin: var(--h-space-1) 0 0;
      color: var(--h-text-muted-color);
    }
    .cell {
      min-width: 0;
      padding: 0 var(--h-space-3) var(--h-space-2);
      border: 1px solid var(--h-content-border-color);
      border-radius: var(--h-border-radius-md);
    }
    /* A cell without a card: a line that keeps its place, however high the lane is. */
    .cell.empty {
      align-self: start;
      height: 0;
      padding: 0;
      border-width: 1px 0 0;
      border-style: dashed;
      border-radius: 0;
    }
    .list {
      margin-top: var(--h-space-4);
    }
    .list ul {
      margin-top: var(--h-space-1);
      border-top: 1px solid var(--h-content-border-color);
    }
    section.group-list {
      margin-top: var(--h-space-6);
    }
    ul {
      list-style: none;
      margin: 0;
      padding: 0;
    }
    li + li {
      border-top: 1px solid var(--h-content-border-color);
    }
    li {
      display: flex;
      align-items: flex-start;
    }
    li > a {
      flex: 1;
      min-width: 0;
    }
    app-github-link {
      padding-top: 0.375rem;
    }
    a {
      display: block;
      padding: 0.625rem 0.25rem;
      color: inherit;
      font-size: var(--h-font-size-sm);
      text-decoration: none;
      overflow-wrap: anywhere;
    }
    a:hover .title {
      text-decoration: underline;
    }
    a:focus-visible {
      outline: 2px solid var(--h-primary-color);
      outline-offset: -2px;
    }
    .number {
      color: var(--h-primary-color);
      font-weight: 600;
      font-variant-numeric: tabular-nums;
    }
    .repo,
    .line {
      display: block;
      color: var(--h-text-muted-color);
    }
    .since {
      display: block;
    }
  `,
  template: `
    <hx-page-header title="Board" subtitle="Where is every item?" />
    @if (view(); as view) {
      <app-repo-filter [repo]="filter.repo()" [repos]="filter.repos()" />
      <div class="group">
        <label for="group">Group by</label>
        <select id="group" (change)="groupBy($any($event.target).value)">
          <option value="" [selected]="!group()">Running and waiting</option>
          <option value="repo" [selected]="group() === 'repo'">Repository</option>
          <option value="user" [selected]="group() === 'user'">User</option>
        </select>
      </div>
      <p>
        <a routerLink="/items" [queryParams]="{ step: 'merged' }" queryParamsHandling="merge"
          >Merged items: {{ number(view.merged) }}</a
        >
        @if (view.inactive) {
          · Closed or taken back: {{ number(view.inactive) }}
        }
      </p>
      @if (view.columns.length) {
        <div appKeepFocus>
          @if (!narrow()) {
            <div class="board" [style.--columns]="view.columns.length">
              @for (column of view.columns; track column.step) {
                <h2 class="step">
                  {{ column.step }}
                  <span
                    >{{ number(column.running.length) }} running,
                    {{ number(column.waiting.length) }} waiting</span
                  >
                </h2>
              }
              @for (lane of lanes(); track lane.name) {
                <section class="lane" [attr.aria-label]="lane.name">
                  <div class="lane-name">
                    <div>
                      <h2>
                        {{ lane.name }} <span>{{ number(lane.count) }}</span>
                      </h2>
                      @if (!lane.count) {
                        <p class="empty">{{ lane.empty }}</p>
                      }
                    </div>
                  </div>
                  @for (cell of lane.cells; track cell.step) {
                    <div class="cell" [class.empty]="!cell.cards.length">
                      @if (cell.cards.length) {
                        <ng-container
                          [ngTemplateOutlet]="list"
                          [ngTemplateOutletContext]="{
                            cell,
                            label: cell.step + ', ' + lane.name,
                          }"
                        />
                      }
                    </div>
                  }
                </section>
              }
            </div>
          } @else if (group()) {
            @for (lane of lanes(); track lane.name) {
              <section class="group-list" [attr.aria-label]="lane.name">
                <h2>{{ lane.name }}</h2>
                @for (cell of lane.cells; track cell.step) {
                  @if (cell.cards.length) {
                    <div class="list">
                      <h3 class="step">
                        {{ cell.step }}
                        <span
                          >{{ number(cell.running) }} running,
                          {{ number(cell.waiting) }} waiting</span
                        >
                      </h3>
                      <ng-container
                        [ngTemplateOutlet]="list"
                        [ngTemplateOutletContext]="{
                          cell,
                          label: cell.step + ', ' + lane.name,
                        }"
                      />
                    </div>
                  }
                }
              </section>
            }
          } @else {
            @for (cell of steps(); track cell.step) {
              <section class="list">
                <h2 class="step">
                  {{ cell.step }}
                  <span
                    >{{ number(cell.running) }} running,
                    {{ number(cell.waiting) }} waiting</span
                  >
                </h2>
                <ng-container
                  [ngTemplateOutlet]="list"
                  [ngTemplateOutletContext]="{ cell, label: cell.step }"
                />
              </section>
            }
          }
        </div>
      } @else {
        <p>No open item.</p>
      }
    }
    <ng-template #list let-cell="cell" let-label="label">
      <ul [attr.aria-label]="label">
        @for (card of cell.cards; track card.row.id) {
          <li>
            <a
              [routerLink]="card.row.route"
              queryParamsHandling="preserve"
              [attr.data-key]="card.row.key"
            >
              <span class="number">#{{ card.row.number }}</span
              >&ngsp;
              <span class="title">{{ card.row.title || "No title" }}</span>
              @if (filter.named() && group() !== "repo") {
                <span class="repo">{{ card.row.repo }}</span>
              }
              <span class="line">
                {{ card.row.line }}
                @if (card.row.since) {
                  <span class="since"
                    >{{ card.since }}
                    <app-ago [at]="card.row.since" [now]="now()"
                  /></span>
                }
              </span>
              @if (card.row.priority) {
                <app-priority-mark
                  [priority]="card.row.priority"
                  [raisedBy]="card.row.raisedBy"
                />
              }
            </a>
            <app-github-link [repo]="card.row.repo" [number]="card.row.number" />
          </li>
        }
      </ul>
    </ng-template>
  `,
})
export class Board {
  protected readonly number = number;
  private readonly store = inject(StateStore);
  private readonly router = inject(Router);
  private readonly flows = injectFlows();
  protected readonly filter = injectRepoFilter();
  protected readonly now = injectNow();
  /** As the address says; another word there is no grouping. */
  protected readonly group = toSignal(
    inject(ActivatedRoute).queryParamMap.pipe(
      map((query): Grouping => {
        const by = query.get("group");
        return by === "repo" || by === "user" ? by : "";
      }),
    ),
    { initialValue: "" as Grouping },
  );
  protected readonly narrow = signal(false);
  protected readonly view = computed(() => {
    const state = this.store.state();
    return state && board(state, this.filter.repo(), this.flows());
  });
  protected readonly lanes = computed(() =>
    lanes(this.view()?.columns ?? [], this.group()),
  );
  protected readonly steps = computed(() =>
    stepLists(this.view()?.columns ?? []),
  );

  constructor() {
    const media = inject(DOCUMENT).defaultView!.matchMedia(narrowBelow);
    const resize = () => this.narrow.set(media.matches);
    resize();
    media.addEventListener("change", resize);
    inject(DestroyRef).onDestroy(() =>
      media.removeEventListener("change", resize),
    );
  }

  protected groupBy(group: Grouping): void {
    void this.router.navigate([], {
      queryParams: { group: group || null },
      queryParamsHandling: "merge",
    });
  }
}
