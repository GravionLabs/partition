import {
  ChangeDetectionStrategy,
  Component,
  inject,
  signal,
} from "@angular/core";
import { HxButton, HxDialog } from "@gravionlabs/helix-ui";
import { Api, SessionEnded } from "../data/api";
import { Follower } from "../data/follower";
import type { ReadWorker } from "../data/read";
import type { ReadKept } from "../data/read-kept";

interface Question {
  worker: ReadWorker;
  /** Every safe one when set, else the one to remove. */
  all: boolean;
  kept: ReadKept[];
}

/** What the refusals of POST /v1/kept-remove say to the person (docs/read.md). */
export const keptRefusals: Record<string, string> = {
  no_right: "Only an admin removes kept worktrees. Nothing was asked.",
  account_not_linked:
    "Your account is not linked to a user, so it may not remove a worktree.",
  no_kept: "The worker keeps that no longer. Nothing was asked.",
};

/** What `k` is, as a person reads it. */
export function keptName(k: ReadKept): string {
  const item = !k.repo
    ? "item unknown"
    : k.kind
      ? `${k.repo} ${k.kind} ${k.number}`
      : `${k.repo}#${k.number}`;
  return `${k.job}-${k.lease} (${item})`;
}

/** The dialog that removes kept worktrees of a worker (docs/worker.md, "Kept branches"). */
@Component({
  selector: "app-kept-removal",
  imports: [HxButton, HxDialog],
  changeDetection: ChangeDetectionStrategy.OnPush,
  styles: `
    :host {
      display: block;
      overflow-wrap: anywhere;
    }
    p:empty {
      margin: 0;
    }
  `,
  template: `
    <p role="status">{{ message() }}</p>
    <hx-dialog
      [header]="header()"
      size="sm"
      [visible]="!!question()"
      (visibleChange)="$event || cancel()"
      [closable]="false"
    >
      @if (question(); as q) {
        <ul>
          @for (k of q.kept; track k.job + k.lease) {
            <li>{{ name(k) }}</li>
          }
        </ul>
        @if (unsafe(q)) {
          <p>
            <strong>It is not marked safe to remove:</strong> commits that no
            remote has and uncommitted changes are lost.
          </p>
        } @else {
          <p>The item is merged or ended with its issue closed.</p>
        }
        <p>
          The worktree and its kept branches are removed on the machine of
          {{ q.worker.name }}.
        </p>
        <p>A worker that is not there does it when it registers again.</p>
      }
      <div hxDialogFooter>
        <button
          hx-button
          variant="text"
          severity="secondary"
          type="button"
          (click)="cancel()"
        >
          Cancel
        </button>
        <button hx-button type="button" severity="danger" (click)="confirm()">
          Remove
        </button>
      </div>
    </hx-dialog>
  `,
})
export class KeptRemoval {
  private readonly api = inject(Api);
  private readonly follower = inject(Follower);
  protected readonly question = signal<Question | null>(null);
  protected readonly message = signal("");
  protected readonly name = keptName;

  /** Asks about `one`, or without it about every safe worktree of the worker. */
  ask(worker: ReadWorker, one?: ReadKept): void {
    const kept = one
      ? [one]
      : (worker.kept ?? []).filter((k) => k.ended && !k.waiting);
    this.message.set("");
    this.question.set({ worker, all: !one, kept });
  }

  protected header(): string {
    const q = this.question();
    if (!q) {
      return "";
    }
    return q.all
      ? `Remove all safe worktrees of ${q.worker.name}?`
      : `Remove a kept worktree of ${q.worker.name}?`;
  }

  protected unsafe(q: Question): boolean {
    return q.kept.some((k) => !k.ended);
  }

  protected cancel(): void {
    this.question.set(null);
  }

  protected async confirm(): Promise<void> {
    const q = this.question();
    if (!q) {
      return;
    }
    this.question.set(null);
    const { user, name: worker } = q.worker;
    const what = q.all
      ? { all_safe: true }
      : { job: q.kept[0].job, lease: q.kept[0].lease };
    try {
      const response = await this.api.post("/v1/kept-remove", {
        user,
        worker,
        ...what,
      });
      const { error = "" } = (await response.json().catch(() => ({}))) as {
        error?: string;
      };
      if (response.ok) {
        this.message.set(
          `${worker} was asked to remove. It shows as waiting until it has done so.`,
        );
      } else if (Object.hasOwn(keptRefusals, error)) {
        this.message.set(keptRefusals[error]);
      } else {
        this.message.set(
          `The dispatcher refused the change (status ${response.status}).`,
        );
      }
    } catch (error) {
      if (!(error instanceof SessionEnded)) {
        this.message.set(
          "The removal could not be sent, or no answer came. Check and try again.",
        );
      }
    } finally {
      void this.follower.reread();
    }
  }
}
