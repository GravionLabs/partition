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
import {
  HxButton,
  HxCard,
  HxEmptyState,
  HxList,
  HxListItem,
  HxListRow,
  HxListRowAction,
  HxPageHeader,
  HxTag,
} from "@gravionlabs/helix-ui";
import { injectFlows } from "../data/flows";
import { StateStore } from "../data/state.store";
import { number } from "./format";
import { Me } from "../data/me";
import { maySolve, Solve } from "../item/solve";
import { Ago } from "./ago";
import { FilterSelect } from "./filter-select";
import { githubName } from "./github-link";
import { KeepFocus } from "./keep-focus";
import { PriorityMark } from "./priority-mark";
import { injectNow, injectRepoFilter } from "./page";
import { RepoFilter } from "./repo-filter";
import { board, countWords, type Grouping, lanes, workTags, type WorkState } from "./board-view";
import { Prose } from "./reason";
import { issue } from "./view";

/** Below this width the board is one list per step. */
export const narrowBelow = "(width < 640px)";

/**
 * The open items by step, in the order of the flows: a column per step, or with
 * a lane per repository or user as `?group=` of the address says; on a narrow
 * screen one list per step.
 */
@Component({
  selector: "app-board",
  imports: [
    Ago,
    FilterSelect,
    HxButton,
    HxCard,
    HxEmptyState,
    HxList,
    HxListItem,
    HxListRow,
    HxListRowAction,
    HxPageHeader,
    HxTag,
    KeepFocus,
    NgTemplateOutlet,
    PriorityMark,
    Prose,
    RepoFilter,
    RouterLink,
    Solve,
  ],
  changeDetection: ChangeDetectionStrategy.OnPush,
  styles: `
    :host {
      display: block;
      min-width: 0;
    }
    /*
     * One grid for the headings and every lane, so a step keeps its column. Many columns scroll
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
    .cell {
      min-width: 0;
    }
    /* A column is narrow: less room around the rows than a card leaves by itself. */
    hx-card.cell {
      --h-card-body-padding: var(--h-space-1);
    }
    /* A cell without a card: a line that keeps its place, however high the lane is. */
    .cell.empty {
      align-self: start;
      height: 0;
      border-top: 1px dashed var(--h-content-border-color);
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
      align-items: flex-start;
    }
    a.hx-list-row {
      --h-list-row-padding-x: var(--h-space-1);
    }
    .github {
      margin-top: var(--h-space-2);
    }
    /* A title wraps and is not cut off. */
    .hx-list-row-label {
      white-space: normal;
      overflow-wrap: anywhere;
    }
    /* On the background of a hovered row the muted color loses contrast. */
    a:hover :is(.repo, .line) {
      color: inherit;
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
    /* The state of the card and, beside it, its priority. */
    .tags {
      display: flex;
      flex-wrap: wrap;
      align-items: center;
      gap: var(--h-space-2);
      margin-bottom: var(--h-space-1);
    }
  `,
  template: `
    <hx-page-header title="Board" subtitle="Where is every item?">
      <div hxPageActions class="page-actions">
        @if (view()) {
          <app-repo-filter [repo]="filter.repo()" [repos]="filter.repos()" />
          <app-filter-select
            name="group"
            label="Group by"
            [options]="groupings"
            [value]="group()"
            (picked)="groupBy($event)"
          />
        }
      </div>
    </hx-page-header>
    @if (view(); as view) {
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
                  <span>{{ countWords(column.cards) }}</span>
                </h2>
              }
              @if (group()) {
                @for (lane of lanes(); track lane.name) {
                  <section class="lane" [attr.aria-label]="lane.name">
                    <div class="lane-name">
                      <div>
                        <h2>
                          {{ lane.name }} <span>{{ number(lane.count) }}</span>
                        </h2>
                      </div>
                    </div>
                    @for (cell of lane.cells; track cell.step) {
                      @if (cell.cards.length) {
                        <hx-card class="cell">
                          <ng-container
                            [ngTemplateOutlet]="list"
                            [ngTemplateOutletContext]="{
                              cell,
                              label: cell.step + ', ' + lane.name,
                            }"
                          />
                        </hx-card>
                      } @else {
                        <div class="cell empty"></div>
                      }
                    }
                  </section>
                }
              } @else {
                @for (cell of view.columns; track cell.step) {
                  <hx-card class="cell">
                    <ng-container
                      [ngTemplateOutlet]="list"
                      [ngTemplateOutletContext]="{ cell, label: cell.step }"
                    />
                  </hx-card>
                }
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
                        <span>{{ countWords(cell.cards) }}</span>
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
            @for (cell of view.columns; track cell.step) {
              <section class="list">
                <h2 class="step">
                  {{ cell.step }}
                  <span>{{ countWords(cell.cards) }}</span>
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
        <hx-empty-state icon="pi pi-inbox" title="No open item." />
      }
    }
    <ng-template #list let-cell="cell" let-label="label">
      <hx-list [attr.aria-label]="label">
      <ul>
        @for (card of cell.cards; track card.row.id) {
          <li hxListItem>
            <a
              hx-list-row
              [routerLink]="card.row.route"
              queryParamsHandling="preserve"
              [attr.data-key]="card.row.key"
            >
              <span class="hx-list-row-label">
                <span class="tags">
                  <hx-tag
                    class="state"
                    [severity]="tag(card.state).severity"
                    [icon]="tag(card.state).icon"
                    [value]="tag(card.state).value"
                  />&ngsp;
                  @if (card.row.priority) {
                    <app-priority-mark
                      [priority]="card.row.priority"
                      [raisedBy]="card.row.raisedBy"
                    />
                  }
                </span>&ngsp;
                <span class="number">#{{ card.row.number }}</span
                >&ngsp;
                <span class="title">{{ card.row.title || "No title" }}</span>
                @if (filter.named() && group() !== "repo") {
                  <span class="repo">{{ card.row.repo }}</span>
                }
                <span class="line">
                  &ngsp;<app-prose [text]="card.row.line" />&ngsp;
                  @if (card.row.since) {
                    <span class="since"
                      >{{ card.since }}
                      <app-ago [at]="card.row.since" [now]="now()"
                    /></span>
                  }
                </span>
              </span>
            </a>
            <a
              class="github"
              hx-button
              variant="text"
              severity="secondary"
              size="small"
              hxListRowAction
              iconOnly
              target="_blank"
              rel="noopener noreferrer"
              [href]="issue(card.row.repo, card.row.number)"
              [title]="githubName(card.row.repo, card.row.number)"
              [attr.aria-label]="githubName(card.row.repo, card.row.number)"
              [attr.data-key]="card.row.key + ' github'"
              ><i class="pi pi-external-link" aria-hidden="true"></i
            ></a>
            @if (card.row.handedOver && maySolve(card.row.handedOver, me)) {
              <button
                hx-button
                class="try"
                severity="secondary"
                size="small"
                type="button"
                [attr.aria-label]="'Try to solve: ' + card.row.repo + ' #' + card.row.number"
                [attr.data-key]="card.row.key + ' solve'"
                [loading]="trier.sending() === card.row.key"
                (click)="trier.ask(card.row.handedOver)"
              >
                Try to solve
              </button>
            }
          </li>
        }
      </ul>
      </hx-list>
    </ng-template>
    <app-solve #trier />
  `,
})
export class Board {
  protected readonly me = inject(Me);
  protected readonly maySolve = maySolve;
  protected readonly number = number;
  protected readonly issue = issue;
  protected readonly countWords = countWords;
  protected readonly tag = (state: WorkState) => workTags[state];
  protected readonly githubName = githubName;
  private readonly store = inject(StateStore);
  private readonly router = inject(Router);
  private readonly flows = injectFlows();
  protected readonly filter = injectRepoFilter();
  protected readonly now = injectNow();
  /** As the address says; another word there is no grouping. */
  protected readonly groupings = [
    { value: "", label: "None" },
    { value: "repo", label: "Repository" },
    { value: "user", label: "User" },
  ];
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

  constructor() {
    const media = inject(DOCUMENT).defaultView!.matchMedia(narrowBelow);
    const resize = () => this.narrow.set(media.matches);
    resize();
    media.addEventListener("change", resize);
    inject(DestroyRef).onDestroy(() =>
      media.removeEventListener("change", resize),
    );
  }

  protected groupBy(group: string): void {
    void this.router.navigate([], {
      queryParams: { group: group || null },
      queryParamsHandling: "merge",
    });
  }
}
