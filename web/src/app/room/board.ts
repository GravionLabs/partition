import {
  ChangeDetectionStrategy,
  Component,
  computed,
  inject,
} from "@angular/core";
import { RouterLink } from "@angular/router";
import { HxPageHeader } from "@gravionlabs/helix-ui";
import { StateStore } from "../data/state.store";
import { number } from "./format";
import { Ago } from "./ago";
import { GitHubLink } from "./github-link";
import { KeepFocus } from "./keep-focus";
import { PriorityMark } from "./priority-mark";
import { injectNow, injectRepoFilter } from "./page";
import { RepoFilter } from "./repo-filter";
import { board } from "./view";

/** The open items by step, the running ones above the waiting ones, high before low there. */
@Component({
  selector: "app-board",
  imports: [
    Ago,
    GitHubLink,
    HxPageHeader,
    KeepFocus,
    PriorityMark,
    RepoFilter,
    RouterLink,
  ],
  changeDetection: ChangeDetectionStrategy.OnPush,
  styles: `
    /* At least as high as the page, so the columns reach its end. */
    :host {
      display: flex;
      flex-direction: column;
      box-sizing: border-box;
      min-width: 0;
      min-height: 100%;
    }
    /*
     * One grid for both lanes, so a step keeps its column. Many columns scroll
     * inside the board, not the page.
     */
    .board {
      flex: 1 0 auto;
      display: grid;
      grid-template-columns: repeat(var(--columns), minmax(13rem, 1fr));
      grid-template-rows: auto auto 1fr;
      gap: 0.75rem;
      overflow-x: auto;
      padding-bottom: 0.5rem;
    }
    .lane {
      grid-column: 1 / -1;
      display: grid;
      grid-template-columns: subgrid;
      grid-template-rows: auto 1fr;
      row-gap: 0.5rem;
    }
    h2 {
      margin: 0;
      font-size: 1.125rem;
      overflow-wrap: anywhere;
    }
    h2 span {
      font-weight: 400;
      opacity: 0.8;
    }
    .step span {
      display: block;
      font-size: 0.875rem;
    }
    .lane-name {
      grid-column: 1 / -1;
      padding-top: 0.5rem;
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
      margin-left: 0.5rem;
    }
    p > a {
      display: inline;
      padding: 0;
      font-size: inherit;
      color: var(--h-primary-color);
      text-decoration: underline;
    }
    p.empty {
      margin: 0.25rem 0 0;
      opacity: 0.8;
    }
    .cell {
      min-width: 0;
      padding: 0 0.75rem 0.5rem;
      border: 1px solid var(--h-content-border-color);
      border-radius: var(--h-border-radius-md);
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
      font-size: 0.875rem;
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
      opacity: 0.8;
    }
    .since {
      display: block;
    }
  `,
  template: `
    <hx-page-header title="Board" subtitle="Where is every item?" />
    @if (view(); as view) {
      <app-repo-filter [repo]="filter.repo()" [repos]="filter.repos()" />
      <p>
        <a routerLink="/items" [queryParams]="{ step: 'merged' }" queryParamsHandling="merge"
          >Merged items: {{ number(view.merged) }}</a
        >
        @if (view.inactive) {
          · Closed or taken back: {{ number(view.inactive) }}
        }
      </p>
      @if (view.columns.length) {
        <div class="board" appKeepFocus [style.--columns]="view.columns.length">
          @for (column of view.columns; track column.step) {
            <h2 class="step">
              {{ column.step }}:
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
              @for (column of lane.columns; track column.step) {
                <div class="cell">
                  <ul [attr.aria-label]="column.step + ', ' + lane.name">
                    @for (card of column.cards; track card.id) {
                      <li>
                        <a
                          [routerLink]="card.route"
                          queryParamsHandling="preserve"
                          [attr.data-key]="card.key"
                        >
                          <span class="number">#{{ card.number }}</span
                          >&ngsp;
                          <span class="title">{{
                            card.title || "No title"
                          }}</span>
                          @if (filter.named()) {
                            <span class="repo">{{ card.repo }}</span>
                          }
                          <span class="line">
                            {{ card.line }}
                            @if (card.since) {
                              <span class="since"
                                >{{ lane.since }}
                                <app-ago [at]="card.since" [now]="now()"
                              /></span>
                            }
                          </span>
                          @if (card.priority) {
                            <app-priority-mark
                              [priority]="card.priority"
                              [raisedBy]="card.raisedBy"
                            />
                          }
                        </a>
                        <app-github-link
                          [repo]="card.repo"
                          [number]="card.number"
                        />
                      </li>
                    }
                  </ul>
                </div>
              }
            </section>
          }
        </div>
      } @else {
        <p>No open item.</p>
      }
    }
  `,
})
export class Board {
  protected readonly number = number;
  private readonly store = inject(StateStore);
  protected readonly filter = injectRepoFilter();
  protected readonly now = injectNow();
  protected readonly view = computed(() => {
    const state = this.store.state();
    return state && board(state, this.filter.repo());
  });
  protected readonly lanes = computed(() => {
    const columns = this.view()?.columns ?? [];
    return (
      [
        ["Running", "running", "Started", "Nothing is running."],
        ["Waiting", "waiting", "Queued", "Nothing is waiting."],
      ] as const
    ).map(([name, of, since, empty]) => ({
      name,
      since,
      empty,
      count: columns.reduce((sum, c) => sum + c[of].length, 0),
      columns: columns.map((c) => ({ step: c.step, cards: c[of] })),
    }));
  });
}
