import {
  ChangeDetectionStrategy,
  Component,
  computed,
  effect,
  ElementRef,
  inject,
  input,
  signal,
  TemplateRef,
  untracked,
  viewChild,
} from "@angular/core";
import { NgTemplateOutlet } from "@angular/common";
import { HxButton, HxDialog, HxField, HxInput } from "@gravionlabs/helix-ui";
import { Api, SessionEnded, TokenNotRenewed } from "../data/api";
import { StateStore } from "../data/state.store";
import { Follower } from "../data/follower";
import { Me } from "../data/me";
import type { ReadItem } from "../data/read";
import { needsPerson } from "../room/view";
import { giveBackWithin, mayGiveBack } from "./give-back";

/** The longest note POST /v1/solve takes (schema/protocol/solve.schema.json). */
export const longestNote = 1000;

const unknownOutcome =
  "it is not known whether the request was taken. The state is read anew.";

/** What each refusal of POST /v1/solve says to the person (docs/read.md). */
export const solveRefusals: Record<string, string> = {
  no_right:
    "You may not ask this for the item. It needs the operator role, its repository granted to you, " +
    "and the admin role for the item of another user.",
  account_not_linked:
    "Your account is not linked to a user, so it may not ask this.",
  not_handed_over:
    "This item is not handed over, so there is nothing to solve.",
  handover_final:
    "The handover of this flow is final: partition does not go on with this item.",
  withdrawn:
    "The issue of this item is closed or no longer ready. Accept it again when it should " +
    "still be done.",
  session_running:
    "A session of this item still runs. Wait for its end, then try again.",
  given_back_already:
    "This item was given back or asked to be solved already, and the dispatcher has not taken " +
    "that yet.",
};

/** Whether partition can try to solve the handover: for who may give the item back. */
export function maySolve(item: ReadItem, me: Me): boolean {
  return !!item.can_solve && mayGiveBack({ ...item, can_give_back: true }, me);
}

const key = (item: { repo: string; number: number }) =>
  `${item.repo}#${item.number}`;

/**
 * Try to solve: asks a session to work on the cause of a handover, with an optional note
 * (docs/handover.md). With `item` it has the button of that item; else a list asks through `ask`.
 */
@Component({
  selector: "app-solve",
  imports: [HxButton, HxDialog, HxField, HxInput, NgTemplateOutlet],
  changeDetection: ChangeDetectionStrategy.OnPush,
  styles: `
    :host {
      display: block;
    }
    p:empty {
      margin: 0;
    }
    .note {
      width: 100%;
    }
  `,
  template: `
    <ng-template #button>
      @if (offered() || (item() && sending())) {
        <button
          hx-button
          type="button"
          severity="secondary"
          [loading]="!!sending()"
          (click)="ask(item()!)"
        >
          Try to solve
        </button>
      }
    </ng-template>
    @if (!elsewhere()) {
      <ng-container [ngTemplateOutlet]="button" />
    }
    <p #answer role="status" tabindex="-1">{{ message() }}</p>
    <hx-dialog
      [(visible)]="open"
      [header]="'Try to solve ' + name() + '?'"
      [closable]="false"
      size="sm"
    >
      @if (target(); as target) {
        @if (target.title) {
          <p>{{ target.title }}</p>
        }
        <p>
          A session gets the reason of the handover, the latest findings and
          your note, and works on the cause. It counts against the budget of the
          item. It merges and releases nothing itself; then the item goes on in
          its flow.
        </p>
        <hx-field label="Note (optional)">
          <textarea
            hx-input
            class="note"
            rows="4"
            [maxLength]="longest"
            placeholder="What you know about the cause"
            [value]="note()"
            (input)="type($event)"
          ></textarea>
        </hx-field>
      }
      <div hxDialogFooter>
        <button
          hx-button
          variant="text"
          severity="secondary"
          type="button"
          (click)="open.set(false)"
        >
          Cancel
        </button>
        <button hx-button type="button" (click)="confirm()">
          Try to solve
        </button>
      </div>
    </hx-dialog>
  `,
})
export class Solve {
  private readonly api = inject(Api);
  private readonly follower = inject(Follower);
  private readonly store = inject(StateStore);
  private readonly me = inject(Me);
  private readonly answer =
    viewChild.required<ElementRef<HTMLElement>>("answer");

  readonly item = input<ReadItem>();
  /** Whether the button of the item stands elsewhere, where `button` is shown. */
  readonly elsewhere = input(false);
  readonly button = viewChild<TemplateRef<unknown>>("button");

  protected readonly longest = longestNote;
  protected readonly open = signal(false);
  /** The key of the item whose request is on its way, else empty. */
  readonly sending = signal("");
  protected readonly message = signal("");
  protected readonly note = signal("");
  protected readonly target = signal<ReadItem | undefined>(undefined);
  protected readonly name = computed(
    () => `${this.target()?.repo} #${this.target()?.number}`,
  );
  protected readonly offered = computed(() => {
    const item = this.item();
    return !!item && maySolve(item, this.me);
  });

  constructor() {
    // Who the person is, once it matters.
    effect(() => {
      const state = this.store.state();
      const item = this.item();
      const items = item ? [item] : (state?.items ?? []);
      if (items.some((i) => i.can_solve && needsPerson(i))) {
        untracked(() => void this.me.read());
      }
    });
  }

  ask(item: ReadItem): void {
    if (!this.sending()) {
      this.target.set(item);
      this.note.set("");
      this.message.set("");
      this.open.set(true);
    }
  }

  protected type(event: Event): void {
    this.note.set((event.target as HTMLTextAreaElement).value);
  }

  protected async confirm(): Promise<void> {
    const item = this.target();
    if (!item || this.sending()) {
      return;
    }
    this.sending.set(key(item));
    this.open.set(false);
    const request = new AbortController();
    const unanswered = setTimeout(() => request.abort(), giveBackWithin);
    // Without a button of its own the answer names its item.
    const about = this.item() ? "" : `${item.repo} #${item.number}: `;
    const note = this.note().trim();
    try {
      const response = await this.api.post(
        "/v1/solve",
        { repo: item.repo, number: item.number, ...(note && { note }) },
        request.signal,
      );
      this.say(
        about +
          (response.ok
            ? "Asked. A session works on the cause in a moment."
            : await this.refusal(response)),
      );
    } catch (error) {
      if (error instanceof TokenNotRenewed) {
        this.say(
          `${about}Your sign-in could not be renewed. Nothing was asked; try again.`,
        );
      } else if (!(error instanceof SessionEnded)) {
        this.say(`${about}No answer came, so ${unknownOutcome}`);
      }
    } finally {
      clearTimeout(unanswered);
      this.sending.set("");
      // Also ends the view for an ended session.
      void this.follower.reread();
    }
  }

  private say(message: string): void {
    this.message.set(message);
    // The button may be gone; the focus goes to what says why.
    this.answer().nativeElement.focus();
  }

  private async refusal(response: Response): Promise<string> {
    const body = (await response.json().catch(() => ({}))) as {
      error?: string;
    };
    if (response.status === 403) {
      // The roles may have changed.
      this.me.forget();
    }
    if (response.status === 404) {
      return "There is no such item, or you may not see it.";
    }
    if (body.error && Object.hasOwn(solveRefusals, body.error)) {
      return solveRefusals[body.error];
    }
    if (response.status >= 500) {
      return `The dispatcher failed, so ${unknownOutcome}`;
    }
    return `The dispatcher refused the request (status ${response.status}).`;
  }
}
