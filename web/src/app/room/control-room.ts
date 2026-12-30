import { NgTemplateOutlet } from "@angular/common";
import {
  afterRenderEffect,
  ChangeDetectionStrategy,
  Component,
  computed,
  ElementRef,
  inject,
} from "@angular/core";
import { HxPageHeader } from "@gravionlabs/helix-ui";
import { Notifications } from "../notify/notifications";
import { NotifyProblemMessage } from "../notify/notify-problem";
import { NotifySwitch } from "../notify/notify-switch";
import { StateStore } from "../data/state.store";
import { Me } from "../data/me";
import { Checklist } from "./checklist";
import { GiveBack } from "../item/give-back";
import { DismissTask } from "../tasks/dismiss";
import { DayCost } from "./day-cost";
import { number } from "./format";
import { activityPeriod } from "./activity";
import { ActivityGrid } from "./activity-grid";
import { Ago } from "./ago";
import { blockedList } from "./blocked";
import { injectFolds } from "./folds";
import { KeepFocus } from "./keep-focus";
import { kindReasons } from "./kind-words";
import { needsYou } from "./needs";
import { injectNow, injectRepoFilter } from "./page";
import { RepoFilter } from "./repo-filter";
import { Rows } from "./rows";
import { readEvery, Today } from "./today";
import { Api } from "../data/api";
import { injectPolled } from "../data/poll";
import type { ReadActivity } from "../data/read-activity";
import { idleRows, room } from "./view";
import { Workers } from "./workers";

/**
 * The start page: yesterday and today (activity-grid.ts), what needs a person (needs.ts), what runs, what is next, what is blocked, the workers, the cost and
 * today. Without an item it is the checklist of the first steps below what needs a person.
 */
@Component({
  selector: "app-control-room",
  imports: [
    ActivityGrid,
    Ago,
    Checklist,
    DayCost,
    DismissTask,
    GiveBack,
    HxPageHeader,
    KeepFocus,
    NgTemplateOutlet,
    NotifyProblemMessage,
    NotifySwitch,
    RepoFilter,
    Rows,
    Today,
    Workers,
  ],
  changeDetection: ChangeDetectionStrategy.OnPush,
  styles: `
    :host {
      display: block;
      container-type: inline-size;
    }
    .columns {
      display: grid;
      grid-template-columns: minmax(0, 1fr);
      gap: 1.5rem;
    }
    @container (width >= 56rem) {
      .columns {
        grid-template-columns: minmax(0, 1fr) 16rem;
      }
      /* The workers stay in view while the lists scroll; more than fit scroll by themselves. */
      aside {
        position: sticky;
        top: var(--helix-layout-gap, 1rem);
        align-self: start;
        max-height: calc(
          100dvh - var(--helix-topbar-height, 3rem) - var(
              --helix-status-bar-height,
              28px
            ) -
            2 * var(--helix-layout-gap, 1rem) - 1rem
        );
        overflow-y: auto;
      }
    }
    .lists {
      container-type: inline-size;
      min-width: 0;
    }
    h2 {
      margin: 1.5rem 0 0.5rem;
      font-size: 1.125rem;
    }
    h2 span {
      margin-left: 0.5rem;
      font-weight: 400;
      color: var(--h-text-muted-color);
    }
    h2 button {
      display: flex;
      flex-wrap: wrap;
      align-items: baseline;
      /* The padding of the hover background takes no place from the words. */
      width: calc(100% + 2 * var(--h-space-1));
      margin-inline: calc(-1 * var(--h-space-1));
      padding: 0 var(--h-space-1);
      border: 0;
      border-radius: var(--h-border-radius-md);
      background: none;
      color: inherit;
      font: inherit;
      text-align: start;
      cursor: pointer;
    }
    h2 button:hover {
      background: var(--h-content-hover-background);
    }
    /* On the background of a hovered button the muted color loses contrast. */
    h2 button:hover span {
      color: var(--h-text-color);
    }
    h2 button:focus-visible {
      outline: 2px solid var(--h-primary-color);
      outline-offset: 2px;
    }
    h2 i {
      margin-right: 0.5rem;
    }
    h2 .what {
      margin-left: var(--h-space-4);
      font-size: 0.875rem;
    }
    [aria-expanded="false"] i {
      transform: rotate(-90deg);
    }
    section:first-child h2,
    .needs h2,
    aside h2 {
      margin-top: 0;
    }
    .idle {
      margin-bottom: 1.5rem;
    }
    /* The only colored area, in the colors of a warning of Helix, which follow the theme. */
    .needs {
      padding: 0.75rem 1rem;
      border: 1px solid var(--h-message-warn-border-color);
      border-radius: var(--h-border-radius-md);
      background: var(--h-message-warn-background);
      color: var(--h-text-color);
      --h-content-border-color: var(--h-message-warn-border-color);
      /* Text on a tint is the text color: the muted one is below 4.5:1 here in dark. */
      --h-text-muted-color: var(--h-text-color);
    }
  `,
  template: `
    <hx-page-header title="Control room" subtitle="What needs a person?">
      <div hxPageActions class="page-actions">
        <!-- Before the filter: Tab goes on from the filter into the lists. -->
        <app-notify-switch />
        @if (!checklist() && store.state()) {
          <app-repo-filter [repo]="filter.repo()" [repos]="filter.repos()" />
        }
      </div>
    </hx-page-header>
    <app-notify-problem />
    <ng-template #idling>
      @if (store.state()?.idle; as idle) {
        <section class="idle" aria-labelledby="idle">
          <h2 id="idle">Idle <span>since <app-ago [at]="idle.since" [now]="now()" /></span></h2>
          <p>
            Nothing runs: released issues wait for a person or for a blocker. These hold them up,
            the most first.
          </p>
          <app-rows
            [rows]="holders()"
            label="Idle"
            empty="No item to name."
            [now]="now()"
            [repos]="filter.named()"
          />
        </section>
      }
    </ng-template>
    <ng-template #needing>
    <section class="needs" aria-labelledby="needs">
      <h2 id="needs">
        <button
          type="button"
          aria-controls="needs-list"
          [attr.aria-expanded]="!folds.closed('needs')"
          (click)="folds.toggle('needs')"
        >
          <i class="pi pi-chevron-down" aria-hidden="true"></i>
          Needs you <span>{{ number(needs().length) }}</span>
          @if (needsWords(); as words) {
            &ngsp;<span class="what">{{ words }}</span>
          }
        </button>
      </h2>
      <div id="needs-list" [hidden]="folds.closed('needs')">
        <app-rows
          [rows]="needs()"
          label="Needs you"
          empty="Nothing needs you."
          [now]="now()"
          [repos]="filter.named()"
          [sending]="giving.sending()"
          (giveBack)="giving.ask($event)"
          [dismissing]="dismissing.sending('row')"
          (dismiss)="dismissing.ask($event)"
          solving
        />
      </div>
      <app-give-back #giving />
    </section>
    </ng-template>
    @if (checklist()) {
      <div appKeepFocus>
        <ng-container [ngTemplateOutlet]="idling" />
        @if (needs().length) {
          <ng-container [ngTemplateOutlet]="needing" />
        }
      </div>
      <p>No item yet. These steps lead to the first delivery.</p>
      <app-checklist />
    } @else if (store.state(); as state) {
      @if (lists(); as lists) {
        <app-activity-grid
          [activity]="activity.value()"
          [failed]="activity.failed()"
          [now]="now()"
          [repo]="filter.repo()"
        />
        <div class="columns">
          <div class="lists" appKeepFocus>
            <ng-container [ngTemplateOutlet]="idling" />
            <ng-container [ngTemplateOutlet]="needing" />
            <section aria-labelledby="running">
              <h2 id="running">
                <button
                  type="button"
                  aria-controls="running-list"
                  [attr.aria-expanded]="!folds.closed('running')"
                  (click)="folds.toggle('running')"
                >
                  <i class="pi pi-chevron-down" aria-hidden="true"></i>
                  Running <span>{{ number(lists.running.length) }}</span>
                </button>
              </h2>
              <div id="running-list" [hidden]="folds.closed('running')">
                <app-rows
                  lines
                  [rows]="lists.running"
                  label="Running"
                  empty="Nothing is running."
                  [now]="now()"
                  [repos]="filter.named()"
                />
              </div>
            </section>
            <section aria-labelledby="next">
              <h2 id="next">
                <button
                  type="button"
                  aria-controls="next-list"
                  [attr.aria-expanded]="!folds.closed('next')"
                  (click)="folds.toggle('next')"
                >
                  <i class="pi pi-chevron-down" aria-hidden="true"></i>
                  Next <span>{{ number(lists.next.length) }}</span>
                </button>
              </h2>
              <div id="next-list" [hidden]="folds.closed('next')">
                <app-rows
                  lines
                  [rows]="lists.next"
                  label="Next"
                  empty="Nothing is next."
                  [now]="now()"
                  [repos]="filter.named()"
                />
                @if (unread().length) {
                  <p>
                    Not read yet, so what waits there is unknown:
                    {{ unread().join(", ") }}.
                  </p>
                }
              </div>
            </section>
            <section aria-labelledby="blocked">
              <h2 id="blocked">
                <button
                  type="button"
                  aria-controls="blocked-list"
                  [attr.aria-expanded]="!folds.closed('blocked')"
                  (click)="folds.toggle('blocked')"
                >
                  <i class="pi pi-chevron-down" aria-hidden="true"></i>
                  Blocked <span>{{ number(blocked().count) }}</span>
                </button>
              </h2>
              <div id="blocked-list" [hidden]="folds.closed('blocked')">
                <app-rows
                  lines
                  [rows]="blocked().rows"
                  label="Blocked"
                  empty="Nothing is blocked."
                  [now]="now()"
                  [repos]="blockedRepos()"
                />
              </div>
            </section>
          </div>
          <aside>
            <section aria-labelledby="workers">
              <h2 id="workers">
                Workers <span>{{ number(state.workers.length) }}</span>
              </h2>
              <app-workers [workers]="state.workers" [now]="now()" />
            </section>
            @if (state.cost_limit; as limit) {
              <app-day-cost [limit]="limit" />
            }
            <app-today
              [repo]="filter.repo()"
              [now]="now()"
              [limitZone]="state.cost_limit?.time_zone"
            />
          </aside>
        </div>
      }
    }
    <app-dismiss-task #dismissing />
  `,
})
export class ControlRoom {
  protected readonly number = number;
  protected readonly store = inject(StateStore);
  protected readonly filter = injectRepoFilter();
  protected readonly now = injectNow();
  protected readonly folds = injectFolds();
  private readonly api = inject(Api);
  /** Yesterday and today for the time grid, read as the figures of today are. */
  protected readonly activity = injectPolled<ReadActivity>(readEvery, () => {
    const query = new URLSearchParams(activityPeriod(Date.now())).toString();
    return {
      key: query,
      read: async (signal) => {
        const response = await this.api.get(`/v1/activity?${query}`, signal);
        if (!response.ok) {
          throw new Error(`activity: ${response.status}`);
        }
        return (await response.json()) as ReadActivity;
      },
    };
  });
  /** No item yet, in any repository: the steps to the first one are shown. */
  protected readonly checklist = computed(() => this.store.state()?.items.length === 0);
  protected readonly needs = computed(() => {
    const state = this.store.state();
    // The checklist has no repository filter: it shows what needs a person in any.
    const repo = this.checklist() ? "" : this.filter.repo();
    return state ? needsYou(state, repo, this.now()) : [];
  });
  /** What the heading of "Needs you" says, folded or open. */
  protected readonly needsWords = computed(() =>
    kindReasons(this.needs(), this.now())
      .map((r) => r.text)
      .join(" · "),
  );
  protected readonly holders = computed(() => {
    const state = this.store.state();
    return state ? idleRows(state, this.filter.repo()) : [];
  });
  protected readonly lists = computed(() => {
    const state = this.store.state();
    return state && room(state, this.filter.repo());
  });
  protected readonly blocked = computed(() => {
    const state = this.store.state();
    return state ? blockedList(state, this.filter.repo()) : { rows: [], count: 0 };
  });
  /** A blocker may be in a repository the page shows nothing else of; its row names it. */
  protected readonly blockedRepos = computed(() => {
    const shown = [this.filter.repo(), ...this.blocked().rows.map((r) => r.repo)].filter(Boolean);
    return this.filter.named() || new Set(shown).size > 1;
  });
  protected readonly unread = computed(() =>
    (this.store.state()?.unread_repos ?? []).filter(
      (r) => !this.filter.repo() || r === this.filter.repo(),
    ),
  );

  constructor() {
    // A click on a notification: the focus goes to its row, which scrolls to it. A row
    // that is gone is not there to take it, and the page stays as it is.
    const notifications = inject(Notifications);
    const host: HTMLElement = inject(ElementRef).nativeElement;
    afterRenderEffect(() => {
      const key = notifications.target();
      if (key === null || !this.store.state()) {
        return;
      }
      this.needs();
      [...host.querySelectorAll<HTMLElement>('.needs [data-key]')]
        .find((row) => row.getAttribute('data-key') === key)
        ?.focus();
      notifications.target.set(null);
    });
    // Roles may have changed since another page read them.
    inject(Me).outdate();
  }
}
