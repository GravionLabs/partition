import {
  ChangeDetectionStrategy,
  Component,
  computed,
  effect,
  ElementRef,
  inject,
  input,
  signal,
  untracked,
  viewChild,
} from "@angular/core";
import { HxButton, HxDialog } from "@gravionlabs/helix-ui";
import { Api, SessionEnded, TokenNotRenewed } from "../data/api";
import { Follower } from "../data/follower";
import type { AllowedPaths, ReadEvent } from "../data/read";
import { Ago } from "../room/ago";

/** A change without an answer after this long is taken as lost. */
export const allowPathsWithin = 30_000;

const unknownOutcome =
  "it is not known whether the permission changed. It is read anew.";

/** What each refusal of POST /v1/allowed-paths says to the person (docs/read.md). */
export const allowPathsRefusals: Record<string, string> = {
  no_right:
    "You may not allow this. It needs the admin role and a sign-in in this web app; the sign-in " +
    "of the command line does not do.",
  account_not_linked:
    "Your account is not linked to a user, so it may not allow this.",
  no_permission_possible:
    "This item is merged or closed, so there is nothing left to allow.",
  withdrawn:
    "The issue of this item is closed or no longer ready, so there is no text to allow it for.",
  issue_changed:
    "Another text of the issue was accepted meanwhile. Read it, then decide again.",
};

/** The events after which the permission may be another one. */
const changing = new Set([
  "item.accepted",
  "item.withdrawn",
  "item.paths_allowed",
  "item.paths_disallowed",
  "item.merge_done",
  "item.step_changed",
]);

/**
 * The permission of an issue to change every protected path (docs/web-app.md): who gave it, the
 * paths a merge changed by it and, for an admin, giving it and taking it back. Without any of
 * these it shows nothing.
 */
@Component({
  selector: "app-allowed-paths",
  imports: [Ago, HxButton, HxDialog],
  changeDetection: ChangeDetectionStrategy.OnPush,
  styles: `
    :host {
      display: block;
    }
    .allowed {
      display: flex;
      flex-wrap: wrap;
      align-items: center;
      gap: var(--h-space-2);
      margin: var(--h-space-2) 0;
    }
    .answers {
      display: flex;
      justify-content: flex-end;
      gap: var(--h-space-2);
    }
    p {
      margin: var(--h-space-1) 0;
      overflow-wrap: anywhere;
    }
    p:empty {
      margin: 0;
    }
    ul {
      margin: var(--h-space-1) 0;
      padding-left: var(--h-space-5);
      overflow-wrap: anywhere;
    }
  `,
  template: `
    @if (paths(); as paths) {
      @if (paths.merged.length) {
        <p>
          Merged by the permission of {{ paths.merged_by }}: protected paths
          that <code>Touches:</code> did not name.
        </p>
        <ul>
          @for (path of paths.merged; track path) {
            <li>
              <code>{{ path }}</code>
            </li>
          }
        </ul>
      } @else if (paths.allowed || paths.may_change) {
        <div class="allowed">
          @if (paths.allowed) {
            <p>
              All protected paths are allowed by {{ paths.by }}
              @if (paths.since; as since) {
                · <app-ago [at]="since" [now]="now()" />
              }
            </p>
          }
          @if (paths.may_change) {
            <button
              hx-button
              type="button"
              size="small"
              variant="outlined"
              severity="secondary"
              [loading]="sending()"
              (click)="paths.allowed ? change(false) : ask()"
            >
              {{
                paths.allowed
                  ? "Take the permission back"
                  : "Allow all protected paths"
              }}
            </button>
          }
        </div>
      }
    }
    <p #answer role="status" tabindex="-1">{{ message() }}</p>
    <hx-dialog
      [(visible)]="open"
      [header]="'Allow ' + name() + ' all protected paths?'"
      [closable]="false"
      size="sm"
    >
      <p>
        partition may then merge the pull request of this issue also when it
        changes protected paths that <code>Touches:</code> does not name, such
        as limits, rights or the rules of the merge. The review and the checks
        stay as they are.
      </p>
      @if (waiting()) {
        <p>
          The item waits only for this: when the reviewed commit is still the
          head, it is merged now, without another review.
        </p>
      }
      <p>These stay with a person:</p>
      <ul>
        @for (path of paths()?.never; track path) {
          <li>
            <code>{{ path }}</code>
          </li>
        }
      </ul>
      <p>
        It holds for the accepted text of the issue and ends when that changes.
      </p>
      <div hxDialogFooter class="answers">
        <button
          hx-button
          type="button"
          variant="text"
          (click)="open.set(false)"
        >
          Cancel
        </button>
        <button hx-button type="button" (click)="change(true)">Allow</button>
      </div>
    </hx-dialog>
  `,
})
export class AllowedPathsOfItem {
  private readonly api = inject(Api);
  private readonly follower = inject(Follower);
  private readonly answer =
    viewChild.required<ElementRef<HTMLElement>>("answer");

  readonly repo = input.required<string>();
  readonly number = input.required<number>();
  /** The events of the item: some of them change what is read here. */
  readonly events = input.required<ReadEvent[]>();
  readonly now = input.required<number>();
  /** Whether the item was handed over for a protected path. */
  readonly waiting = input(false);

  protected readonly open = signal(false);
  protected readonly sending = signal(false);
  protected readonly message = signal("");
  protected readonly paths = signal<AllowedPaths | undefined>(undefined);
  protected readonly name = computed(() => `${this.repo()} #${this.number()}`);
  /** The last event that may have changed it. */
  private readonly changed = computed(
    () =>
      this.events()
        .filter((e) => changing.has(e.type))
        .at(-1)?.position ?? 0,
  );
  /** Counts the reads and changes: only the answer of the last one is taken. */
  private asked = 0;

  constructor() {
    effect(() => {
      if (this.changed()) {
        untracked(() => void this.read());
      }
    });
  }

  private async read(): Promise<void> {
    const asked = ++this.asked;
    try {
      const query = new URLSearchParams({
        repo: this.repo(),
        number: String(this.number()),
      });
      const response = await this.api.get(
        `/v1/allowed-paths?${query}`,
        AbortSignal.timeout(allowPathsWithin),
      );
      // A dispatcher of an older release does not know the read.
      const paths = response.ok
        ? ((await response.json()) as AllowedPaths)
        : undefined;
      if (asked === this.asked) {
        this.paths.set(paths);
      }
    } catch {
      // What was read before stays; the next event reads it again.
    }
  }

  protected ask(): void {
    if (!this.sending()) {
      this.message.set("");
      this.open.set(true);
    }
  }

  protected async change(allow: boolean): Promise<void> {
    const paths = this.paths();
    if (!paths || this.sending()) {
      return;
    }
    const asked = ++this.asked;
    this.sending.set(true);
    this.open.set(false);
    this.message.set("");
    const request = new AbortController();
    const unanswered = setTimeout(() => request.abort(), allowPathsWithin);
    try {
      const response = await this.api.post(
        "/v1/allowed-paths",
        {
          repo: paths.repo,
          number: paths.number,
          allow,
          // The text the person saw.
          ...(allow ? { body_sha256: paths.body_sha256 } : {}),
        },
        request.signal,
      );
      if (response.ok) {
        const now = (await response.json()) as AllowedPaths;
        if (asked === this.asked) {
          this.paths.set(now);
        }
        this.say(
          allow
            ? "All protected paths are allowed."
            : "The permission was taken back.",
        );
      } else {
        this.say(await this.refusal(response));
        void this.read();
      }
    } catch (error) {
      if (error instanceof TokenNotRenewed) {
        this.say(
          "Your sign-in could not be renewed. Nothing was changed; try again.",
        );
      } else if (!(error instanceof SessionEnded)) {
        this.say(`No answer came, so ${unknownOutcome}`);
        void this.read();
      }
    } finally {
      clearTimeout(unanswered);
      this.sending.set(false);
      // Also ends the view for an ended session.
      void this.follower.reread();
    }
  }

  private say(message: string): void {
    this.message.set(message);
    // The button is another one or gone; the focus goes to what says why.
    this.answer().nativeElement.focus();
  }

  private async refusal(response: Response): Promise<string> {
    const body = (await response.json().catch(() => ({}))) as {
      error?: string;
    };
    if (response.status === 404) {
      return "There is no such item, or you may not see it.";
    }
    if (body.error && Object.hasOwn(allowPathsRefusals, body.error)) {
      return allowPathsRefusals[body.error];
    }
    if (response.status >= 500) {
      return `The dispatcher failed, so ${unknownOutcome}`;
    }
    return `The dispatcher refused the change (status ${response.status}).`;
  }
}
