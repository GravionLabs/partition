import { NgTemplateOutlet } from "@angular/common";
import {
  afterRenderEffect,
  ChangeDetectionStrategy,
  Component,
  computed,
  ElementRef,
  inject,
  signal,
} from "@angular/core";
import { toSignal } from "@angular/core/rxjs-interop";
import { ActivatedRoute, Router } from "@angular/router";
import { HxButton, HxPageHeader, HxTag } from "@gravionlabs/helix-ui";
import { map } from "rxjs";
import { type Days, periods, ranges } from "../dashboard/figures";
import type { ReadTask, ReadWritten } from "../data/read";
import { StateStore } from "../data/state.store";
import { Ago } from "../room/ago";
import { FilterSelect } from "../room/filter-select";
import { number } from "../room/format";
import { KeepFocus } from "../room/keep-focus";
import { injectNow, injectRepoFilter } from "../room/page";
import { Prose } from "../room/reason";
import { RepoFilter } from "../room/repo-filter";
import { DismissTask, mayDismiss } from "./dismiss";
import { Me } from "../data/me";
import {
  kindSentences,
  pageTasks,
  sameTask,
  showCommand,
  whySettled,
} from "./tasks";

/**
 * The tasks, which are sessions that deliver no issue: those that run or wait, and those that ended
 * in the period of the address. `/tasks/:owner/:name/:number` opens one of them.
 */
@Component({
  selector: "app-tasks-page",
  imports: [
    Ago,
    DismissTask,
    FilterSelect,
    HxButton,
    HxPageHeader,
    HxTag,
    KeepFocus,
    NgTemplateOutlet,
    Prose,
    RepoFilter,
  ],
  changeDetection: ChangeDetectionStrategy.OnPush,
  styles: `
    :host {
      display: block;
      min-width: 0;
    }
    h2 {
      margin: var(--h-space-6) 0 var(--h-space-3);
      font-size: var(--h-font-size-lg);
    }
    ul {
      list-style: none;
      margin: 0;
      padding: 0;
    }
    li {
      padding: var(--h-space-3) var(--h-space-2);
      border-top: 1px solid var(--h-content-border-color);
      overflow-wrap: anywhere;
    }
    li.opened {
      outline: 2px solid var(--h-primary-color);
      outline-offset: -2px;
      border-radius: var(--h-border-radius-md);
    }
    li > * {
      margin: var(--h-space-1) 0 0;
    }
    .head {
      display: flex;
      flex-wrap: wrap;
      align-items: center;
      gap: var(--h-space-1) var(--h-space-2);
      margin: 0;
    }
    .muted {
      font-size: var(--h-font-size-sm);
      color: var(--h-text-muted-color);
    }
    a {
      color: var(--h-primary-color);
    }
    .command {
      display: flex;
      flex-wrap: wrap;
      align-items: center;
      gap: var(--h-space-2);
    }
    code {
      max-width: 100%;
      font-size: var(--h-font-size-sm);
    }
  `,
  template: `
    <hx-page-header title="Tasks" subtitle="What runs beside the deliveries?">
      <div hxPageActions class="page-actions">
        @if (store.state()) {
          <app-repo-filter [repo]="filter.repo()" [repos]="repos()" />
          <app-filter-select
            name="days"
            label="Period of ended tasks"
            [options]="periods"
            [value]="'' + days()"
            (picked)="period($event)"
          />
        }
      </div>
    </hx-page-header>
    @if (store.state()) {
      @if (missing()) {
        <p role="status">The state names no such task.</p>
      }
      <app-dismiss-task #dismissing />
      <div appKeepFocus>
        <h2>Running and waiting</h2>
        @if (tasks().open.length) {
          <ul aria-label="Running and waiting">
            @for (task of tasks().open; track task.repo + task.number) {
              <li
                [class.opened]="isOpened(task)"
                [attr.data-task]="task.number"
              >
                <ng-container
                  [ngTemplateOutlet]="head"
                  [ngTemplateOutletContext]="{ task }"
                />
                <p class="muted">
                  {{ task.repo }} ·
                  @if (task.lease; as lease) {
                    Worker {{ lease.user }} / {{ lease.worker }}
                  } @else {
                    No worker yet
                  }
                  ·
                  @if (task.requested_at) {
                    Requested <app-ago [at]="task.requested_at" [now]="now()" />
                  } @else {
                    Age unknown
                  }
                </p>
              </li>
            }
          </ul>
        } @else {
          <p>No task runs or waits.</p>
        }
        <h2>Ended</h2>
        @if (tasks().over.length) {
          <ul aria-label="Ended">
            @for (task of tasks().over; track task.repo + task.number) {
              <li
                [class.opened]="isOpened(task)"
                [attr.data-task]="task.number"
              >
                <ng-container
                  [ngTemplateOutlet]="head"
                  [ngTemplateOutletContext]="{ task }"
                />
                <p class="muted">
                  {{ task.repo }} ·
                  @if (task.ended_at) {
                    Ended <app-ago [at]="task.ended_at" [now]="now()" />
                  } @else {
                    No time recorded
                  }
                </p>
                @if (task.step === "failed") {
                  <p>
                    <app-prose
                      [text]="task.reason || 'No reason was recorded.'"
                    />
                  </p>
                }
                @if (why(task); as words) {
                  <p class="muted">{{ words }}</p>
                }
                @if (mayDismiss(task, me)) {
                  <p>
                    <button
                      hx-button
                      severity="secondary"
                      size="small"
                      type="button"
                      [attr.data-key]="key(task) + ' dismiss'"
                      [attr.aria-label]="
                        'Dismiss task ' + task.number + ' of ' + task.repo
                      "
                      [loading]="dismissing.sending() === key(task)"
                      (click)="dismissing.ask(task)"
                    >
                      Dismiss
                    </button>
                  </p>
                }
                @if (task.wrote?.length) {
                  <p>
                    Wrote
                    @for (
                      written of task.wrote;
                      track written.type + written.number
                    ) {
                      <a
                        [href]="link(task, written)"
                        target="_blank"
                        rel="noopener noreferrer"
                        [attr.data-key]="
                          key(task) + ' ' + written.type + written.number
                        "
                        >{{
                          written.type === "pull" ? "pull request" : "issue"
                        }}
                        #{{ written.number }}</a
                      >{{ $last ? "" : ", " }}
                    }
                  </p>
                } @else if (task.step === "done") {
                  <p class="muted">Nothing it wrote is recorded.</p>
                }
                <p class="command">
                  <code>{{ command(task) }}</code>
                  <button
                    hx-button
                    severity="secondary"
                    size="small"
                    type="button"
                    [attr.data-key]="key(task) + ' copy'"
                    [attr.aria-label]="
                      'Copy the command for task ' + task.number
                    "
                    (click)="copy(task)"
                  >
                    {{ copied() === key(task) ? "Copied" : "Copy" }}
                  </button>
                </p>
              </li>
            }
          </ul>
        } @else {
          <p>No task ended in these {{ number(days()) }} days.</p>
        }
      </div>
    }
    <ng-template #head let-task="task">
      <p class="head">
        <strong>Task {{ task.number }}: {{ task.kind }}</strong>
        @let tag = state(task);
        <hx-tag
          [severity]="tag.severity"
          [icon]="tag.icon"
          [value]="tag.value"
        />
      </p>
      @if (sentence(task.kind); as words) {
        <p class="muted">{{ words }}</p>
      }
    </ng-template>
  `,
})
export class TasksPage {
  protected readonly store = inject(StateStore);
  protected readonly filter = injectRepoFilter();
  protected readonly now = injectNow();
  protected readonly periods = periods.map((days) => ({
    value: String(days),
    label: `Last ${number(days)} days`,
  }));
  protected readonly number = number;
  protected readonly command = showCommand;
  protected readonly why = whySettled;
  protected readonly me = inject(Me);
  protected readonly mayDismiss = mayDismiss;
  private readonly route = inject(ActivatedRoute);
  private readonly router = inject(Router);
  private readonly element = inject<ElementRef<HTMLElement>>(ElementRef);
  protected readonly days = toSignal(
    this.route.queryParamMap.pipe(
      map((query): Days => (query.get("days") === "30" ? 30 : 7)),
    ),
    { initialValue: 7 as Days },
  );
  private readonly opened = toSignal(
    this.route.paramMap.pipe(
      map((params) => {
        const task = Number(params.get("number"));
        return task
          ? {
              repo: `${params.get("owner")}/${params.get("name")}`,
              number: task,
            }
          : null;
      }),
    ),
    { initialValue: null },
  );
  /** The repositories with a task, beside those of the state. */
  protected readonly repos = computed(() =>
    [
      ...new Set([
        ...this.filter.repos(),
        ...(this.store.state()?.tasks ?? []).map((t) => t.repo),
      ]),
    ].sort(),
  );
  protected readonly tasks = computed(() =>
    pageTasks(
      this.store.state()?.tasks ?? [],
      this.filter.repo(),
      Date.parse(ranges(this.now(), this.days()).current.since),
      (t) => this.isOpened(t),
    ),
  );
  protected readonly missing = computed(() => {
    const opened = this.opened();
    return (
      !!opened &&
      !(this.store.state()?.tasks ?? []).some((t) => this.isOpened(t))
    );
  });
  protected readonly copied = signal("");

  constructor() {
    // The opened task may stand far down the list: it is brought into view once, when it is there.
    let scrolled = "";
    afterRenderEffect(() => {
      const opened = this.opened();
      this.tasks();
      const row = this.element.nativeElement.querySelector("li.opened");
      const name = opened ? `${opened.repo}#${opened.number}` : "";
      if (row && name !== scrolled) {
        scrolled = name;
        row.scrollIntoView?.({ block: "center" });
      }
    });
  }

  protected isOpened(task: ReadTask): boolean {
    const opened = this.opened();
    return !!opened && sameTask(task, opened.repo, opened.number);
  }

  protected key(task: ReadTask): string {
    return `${task.repo}#task-${task.number}`;
  }

  protected sentence(kind: string): string | undefined {
    return Object.hasOwn(kindSentences, kind) ? kindSentences[kind] : undefined;
  }

  /** The tag of its state (docs/STYLEGUIDE.md, "Work"). */
  protected state(task: ReadTask) {
    switch (task.step) {
      case "done":
        return {
          severity: "success",
          icon: "pi pi-check",
          value: "Done",
        } as const;
      case "failed":
        return {
          severity: "danger",
          icon: "pi pi-times-circle",
          value: "Failed",
        } as const;
      case "dropped":
        return {
          severity: "secondary",
          icon: "pi pi-stop-circle",
          value: "Dropped",
        } as const;
      default:
        return task.lease
          ? ({
              severity: "info",
              icon: "pi pi-play",
              value: "Running",
            } as const)
          : ({
              severity: "secondary",
              icon: "pi pi-clock",
              value: "Waiting",
            } as const);
    }
  }

  protected link(task: ReadTask, written: ReadWritten): string {
    const part = written.type === "pull" ? "pull" : "issues";
    return `https://github.com/${task.repo}/${part}/${written.number}`;
  }

  protected copy(task: ReadTask): void {
    // A browser may offer no clipboard or refuse: the command stays there to select.
    void navigator.clipboard?.writeText(showCommand(task)).then(
      () => this.copied.set(this.key(task)),
      () => this.copied.set(""),
    );
  }

  protected period(days: string): void {
    void this.router.navigate([], {
      queryParams: { days: days === "30" ? 30 : null },
      queryParamsHandling: "merge",
    });
  }
}
