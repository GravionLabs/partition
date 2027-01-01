import {
  ChangeDetectionStrategy,
  Component,
  effect,
  inject,
  input,
  untracked,
} from "@angular/core";
import { RouterLink } from "@angular/router";
import { HxButton, HxCard, HxEmptyState, HxTag } from "@gravionlabs/helix-ui";
import { isAdmin, Me } from "../data/me";
import type { ReadLease, ReadTask, ReadWorker } from "../data/read";
import type { ReadVersions } from "../data/read-instance";
import { StateStore } from "../data/state.store";
import { limitLine, slotCount } from "../settings/slots";
import { Ago } from "./ago";
import { bytes, number } from "./format";
import { GitHubLink } from "./github-link";
import { KeptRemoval, keptName } from "./kept-removal";
import { workerPage } from "./needs";
import { versionLine } from "./update-rules";
import { health, itemPage } from "./view";

type Slot = "used" | "free" | "held";

/**
 * The workers of the page of the workers: of each a card with its health, its slots, its sessions
 * and tasks, its version, what it refused and the link to its settings.
 */
@Component({
  selector: "app-worker-cards",
  imports: [
    Ago,
    GitHubLink,
    HxButton,
    HxCard,
    HxEmptyState,
    HxTag,
    KeptRemoval,
    RouterLink,
  ],
  changeDetection: ChangeDetectionStrategy.OnPush,
  styles: `
    .cards {
      display: grid;
      grid-template-columns: repeat(auto-fit, minmax(min(22rem, 100%), 1fr));
      gap: var(--h-space-4);
      list-style: none;
      margin: 0;
      padding: 0;
    }
    .worktrees {
      list-style: none;
      margin: var(--h-space-1) 0;
      padding: 0;
      font-size: var(--h-font-size-sm);
    }
    .worktrees li {
      display: flex;
      flex-wrap: wrap;
      align-items: center;
      gap: var(--h-space-1);
      margin: var(--h-space-1) 0;
    }
    li {
      min-width: 0;
      overflow-wrap: anywhere;
    }
    hx-card {
      height: 100%;
    }
    p {
      margin: var(--h-space-1) 0;
      font-size: var(--h-font-size-sm);
    }
    .muted {
      color: var(--h-text-muted-color);
    }
    .session {
      display: flex;
      align-items: center;
      gap: var(--h-space-1);
    }
    a {
      color: var(--h-primary-color);
    }
    a:focus-visible {
      outline: 2px solid var(--h-primary-color);
      outline-offset: 2px;
    }
    .slots {
      display: flex;
      gap: var(--h-space-1);
      margin: var(--h-space-2) 0;
    }
    .slots i {
      flex: 1;
      height: 0.75rem;
      border: 1px solid var(--h-primary-color);
      border-radius: 3px;
    }
    .slots .used {
      background: var(--h-primary-color);
    }
    /* What a limit holds back: no slot to take. */
    .slots .held {
      border: 1px dashed var(--h-text-muted-color);
    }
  `,
  template: `
    <app-kept-removal #removal />
    @if (workers().length) {
      <ul class="cards">
        @for (w of workers(); track w.user + "/" + w.name) {
          @let state = healthOf(w);
          @let work = workOf(w);
          <li>
            <hx-card [title]="w.name" [headingLevel]="2">
              <hx-tag
                [severity]="state.severity"
                [icon]="state.icon"
                [value]="state.value"
              />
              <p class="muted">
                User {{ w.user }} · Tags: {{ w.tags.join(", ") || "none" }}
              </p>
              <p class="muted">
                @if (w.last_seen) {
                  Last heartbeat <app-ago [at]="w.last_seen" [now]="now()" />
                } @else {
                  Never seen
                }
              </p>
              <p class="muted">
                Version {{ w.version || "unknown" }}
                @if (version(w, versions()); as line) {
                  · {{ line }}
                }
              </p>
              <div class="slots" aria-hidden="true">
                @for (slot of slots(w); track $index) {
                  <i [class]="slot"></i>
                }
              </div>
              <p>
                {{ number(w.used) }} of {{ count(w.slots) }} in use ·
                {{ number(w.free) }} free · {{ number(heldBack(w)) }} held back
              </p>
              @if (limit(w); as line) {
                <p>{{ line }}</p>
              }
              @if (w.kept_worktrees) {
                <p class="kept">
                  {{ number(w.kept_worktrees) }} kept
                  {{ w.kept_worktrees === 1 ? "worktree" : "worktrees" }},
                  {{ size(w.kept_bytes ?? 0) }} on disk
                </p>
              }
              @if (w.kept?.length) {
                <ul
                  class="worktrees"
                  [attr.aria-label]="'Kept worktrees of ' + w.name"
                >
                  @for (k of w.kept; track k.job + k.lease) {
                    <li>
                      @if (k.repo && !k.kind) {
                        <a [routerLink]="page(k)" queryParamsHandling="preserve"
                          >{{ k.repo }}#{{ k.number }}</a
                        >
                      } @else if (k.repo) {
                        <span>{{ k.repo }} {{ k.kind }} {{ k.number }}</span>
                      } @else {
                        <span>Item unknown</span>
                      }
                      <span class="muted">{{ k.job }}-{{ k.lease }}</span>
                      @if (k.ended) {
                        <hx-tag
                          severity="secondary"
                          [value]="
                            k.ended === 'merged'
                              ? 'Safe to remove: merged'
                              : 'Safe to remove: issue closed'
                          "
                        />
                      }
                      @if (k.waiting) {
                        <hx-tag
                          severity="info"
                          value="Removal waits for the worker"
                        />
                      } @else if (mayRemove()) {
                        <button
                          hx-button
                          variant="text"
                          severity="danger"
                          type="button"
                          [attr.aria-label]="'Remove ' + nameOf(k)"
                          (click)="removal.ask(w, k)"
                        >
                          Remove
                        </button>
                      }
                    </li>
                  }
                </ul>
                @if (mayRemove() && removable(w)) {
                  <p>
                    <button
                      hx-button
                      variant="outlined"
                      severity="secondary"
                      type="button"
                      (click)="removal.ask(w)"
                    >
                      Remove all safe
                    </button>
                  </p>
                }
              }
              @for (
                at of w.accounts_at_limit;
                track at.harness + "/" + at.account
              ) {
                <p>
                  At its limit: {{ at.harness }} account {{ at.account }},
                  @if (at.resets_at) {
                    free again <app-ago [at]="at.resets_at" [now]="now()" />
                  } @else {
                    no time known when it is free again
                  }
                </p>
              }
              @for (s of work.sessions; track s.lease) {
                <p class="session">
                  <span>
                    <a
                      [routerLink]="page(s)"
                      queryParamsHandling="preserve"
                      [attr.data-key]="s.repo + '#' + s.number"
                      >{{ repos() ? s.repo : "" }}#{{ s.number }}
                      {{ s.role }}</a
                    >, since <app-ago [at]="s.since" [now]="now()" />
                  </span>
                  <app-github-link [repo]="s.repo" [number]="s.number" />
                </p>
              }
              @for (t of work.tasks; track t.lease!.lease) {
                <p>
                  Task {{ t.number }} of {{ t.repo }}: {{ t.kind }}, since
                  <app-ago [at]="t.lease!.since" [now]="now()" />
                </p>
              }
              @if (work.others) {
                <p class="muted">
                  {{ count(work.others) }} used
                  {{
                    repo()
                      ? "outside this filter"
                      : "by work that is not listed"
                  }}
                </p>
              } @else if (!work.sessions.length && !work.tasks.length) {
                <p class="muted">No session.</p>
              }
              @for (r of w.refused_settings ?? []; track r.key) {
                <p>
                  Refused setting <code>{{ r.key }}</code>{{
                    w.settings_current === false ? " of earlier settings" : ""
                  }}: {{ r.reason }}
                </p>
              }
              @if (mayOpen(w)) {
                <p>
                  <a
                    class="settings"
                    [routerLink]="settings(w)"
                    queryParamsHandling="preserve"
                    [attr.data-key]="'settings ' + w.user + '/' + w.name"
                    >Settings of {{ w.name }}</a
                  >
                </p>
              }
            </hx-card>
          </li>
        }
      </ul>
    } @else {
      <hx-empty-state icon="pi pi-server" title="No worker." />
    }
  `,
})
export class WorkerCards {
  private readonly me = inject(Me);
  protected readonly number = number;
  protected readonly size = bytes;
  protected readonly count = slotCount;
  protected readonly limit = limitLine;
  protected readonly settings = workerPage;
  protected readonly version = versionLine;
  readonly workers = input.required<ReadWorker[]>();
  readonly versions = input.required<ReadVersions>();
  readonly now = input.required<number>();
  /** The sessions of the items, of all workers. */
  readonly sessions = input.required<ReadLease[]>();
  /** The tasks; those with a lease run on a worker. */
  readonly tasks = input.required<ReadTask[]>();
  /** The repository whose work is listed, "" for every one. */
  readonly repo = input("");
  /** Whether each session names its repository. */
  readonly repos = input(false);

  constructor() {
    // Roles may have changed since the last page.
    const store = inject(StateStore);
    this.me.outdate();
    effect(() => {
      store.state();
      untracked(() => void this.me.read());
    });
  }

  protected readonly nameOf = keptName;

  /** The dispatcher takes a removal from an admin only. */
  protected mayRemove(): boolean {
    return isAdmin(this.me.me());
  }

  protected removable(worker: ReadWorker): boolean {
    return !!worker.kept?.some((k) => k.ended && !k.waiting);
  }

  protected healthOf(worker: ReadWorker) {
    return health(worker, this.now());
  }

  /** The sessions and tasks listed on a worker, and the slots it uses for what is not listed. */
  protected workOf(worker: ReadWorker) {
    const on = (l: ReadLease) =>
      l.user === worker.user && l.worker === worker.name;
    const shown = (e: { repo: string }) =>
      !this.repo() || e.repo === this.repo();
    const sessions = this.sessions().filter((s) => on(s) && shown(s));
    const tasks = this.tasks().filter(
      (t) => t.lease && on(t.lease) && shown(t),
    );
    return {
      sessions,
      tasks,
      others: Math.max(worker.used - sessions.length - tasks.length, 0),
    };
  }

  /** Neither used nor free: what a limit holds back. */
  protected heldBack(worker: ReadWorker): number {
    return Math.max(worker.slots - worker.used - worker.free, 0);
  }

  protected slots(worker: ReadWorker): Slot[] {
    const held = this.heldBack(worker);
    return Array.from({ length: worker.slots }, (_, i) =>
      i < worker.used ? "used" : i < worker.slots - held ? "free" : "held",
    );
  }

  protected page(of: { repo?: string; number?: number }): string[] {
    return itemPage(of.repo!, of.number!);
  }

  /** As the dispatcher reads the settings (docs/read.md): an admin all, anyone else their own. */
  protected mayOpen(worker: ReadWorker): boolean {
    const me = this.me.me();
    return !!me && (isAdmin(me) || worker.user === me.user);
  }
}
