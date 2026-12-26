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
} from '@angular/core';
import { HxButton, HxDialog } from '@gravionlabs/helix-ui';
import { Api, SessionEnded, TokenNotRenewed } from '../data/api';
import { StateStore } from '../data/state.store';
import { Follower } from '../data/follower';
import { Me } from '../data/me';
import type { AllowedPaths, ReadItem } from '../data/read';
import { needsPerson } from '../room/view';

/** A give-back without an answer after this long is taken as lost. */
export const giveBackWithin = 30_000;

const unknownOutcome = 'it is not known whether the item was given back. The state is read anew.';

/** What each refusal of POST /v1/give-back says to the person (docs/read.md). */
export const giveBackRefusals: Record<string, string> = {
  no_right:
    'You may not give this item back. It needs the operator role, its repository granted to you, ' +
    'and the admin role for the item of another user.',
  account_not_linked: 'Your account is not linked to a user, so it may not give an item back.',
  not_handed_over: 'This item is not handed over, so there is nothing to give back.',
  handover_final:
    'The handover of this flow is final: partition does not go on with this item, and it cannot ' +
    'be given back.',
  withdrawn:
    'The issue of this item is closed or no longer ready, so it cannot be given back. ' +
    'Accept it again when it should still be done.',
  session_running: 'A session of this item still runs. Wait for its end, then give it back.',
  given_back_already:
    'This item was given back already, and the dispatcher has not taken that yet.',
};

/** Whether the item can be given back and the person may do it. */
export function mayGiveBack(item: ReadItem, me: Me): boolean {
  return (
    !!item.can_give_back && needsPerson(item) && me.operates(item.user)
  );
}

/** Whether only a person merges what the item was handed over for. */
const keptByPaths = (item: ReadItem) =>
  item.handover_code === 'workflow_files' || item.handover_code === 'protected_path';

const key = (item: { repo: string; number: number }) => `${item.repo}#${item.number}`;

/**
 * Gives a handed-over item back, after a question (docs/handover.md). With
 * `item` it has the button of that item; else a list asks through `ask`, and
 * the answer stays here also when the row of the item is gone.
 */
@Component({
  selector: 'app-give-back',
  imports: [HxButton, HxDialog],
  changeDetection: ChangeDetectionStrategy.OnPush,
  styles: `
    :host {
      display: block;
    }
    p:empty {
      margin: 0;
    }
  `,
  template: `
    @if (offered() || (item() && sending())) {
      <button
        hx-button
        type="button"
        [variant]="main() ? 'filled' : 'outlined'"
        [severity]="main() ? 'primary' : 'secondary'"
        [loading]="!!sending()"
        (click)="ask(item()!)"
      >
        Give back to partition
      </button>
    }
    <p #answer role="status" tabindex="-1">{{ message() }}</p>
    <hx-dialog
      [(visible)]="open"
      [header]="'Give back ' + name() + ' to partition?'"
      [closable]="false"
      size="sm"
    >
      @if (asked(); as asked) {
        @if (asked.title) {
          <p>{{ asked.title }}</p>
        }
        @if (asked.pull) {
          <p>
            partition goes on with a review of pull request #{{ asked.pull }}
            and merges it when the review approves, with a new budget of sessions. If that pull
            request is not open any more, it starts a new implementation.
          </p>
        } @else {
          <p>
            There is no pull request, so partition starts a new implementation, with a new budget of
            sessions.
          </p>
        }
        @if (asked.pull && again() && keptByPaths(asked)) {
          <p>
            The item will be handed over again while pull request #{{ asked.pull }} changes these
            paths: only a person merges them.
          </p>
        }
        <p>Do what the reason of the handover asks for first.</p>
      }
      <div hxDialogFooter>
        <button hx-button type="button" variant="text" (click)="open.set(false)">Cancel</button>
        <button hx-button type="button" (click)="confirm()">Give back</button>
      </div>
    </hx-dialog>
  `,
})
export class GiveBack {
  private readonly api = inject(Api);
  private readonly follower = inject(Follower);
  private readonly store = inject(StateStore);
  private readonly me = inject(Me);
  private readonly answer = viewChild.required<ElementRef<HTMLElement>>('answer');

  readonly item = input<ReadItem>();
  /** Whether the button of the item is its main action. */
  readonly main = input(false);

  protected readonly open = signal(false);
  /** The key of the item whose give-back is on its way, else empty. */
  readonly sending = signal('');
  protected readonly message = signal('');
  private readonly target = signal<ReadItem | undefined>(undefined);
  /** Whether no permission for all protected paths holds for the item of the question. */
  protected readonly again = signal(false);
  protected readonly keptByPaths = keptByPaths;

  /** The item of the question, as the state has it now. */
  protected readonly asked = computed(() => {
    const target = this.target();
    return target && (this.store.state()?.items.find((i) => key(i) === key(target)) ?? target);
  });
  protected readonly name = computed(() => `${this.asked()?.repo} #${this.asked()?.number}`);
  protected readonly offered = computed(() => {
    const item = this.item();
    return !!item && mayGiveBack(item, this.me);
  });

  constructor() {
    // Who the person is, once it matters; a failed read is tried again with the next state.
    effect(() => {
      const state = this.store.state();
      const item = this.item();
      const items = item ? [item] : (state?.items ?? []);
      if (items.some((i) => i.can_give_back && needsPerson(i))) {
        untracked(() => void this.me.read());
      }
    });
  }

  ask(item: ReadItem): void {
    if (!this.sending()) {
      this.target.set(item);
      this.message.set('');
      this.open.set(true);
      this.again.set(false);
      if (keptByPaths(item)) {
        void this.readPermission(item);
      }
    }
  }

  private async readPermission(item: ReadItem): Promise<void> {
    let allowed = false;
    try {
      const query = new URLSearchParams({ repo: item.repo, number: String(item.number) });
      const response = await this.api.get(
        `/v1/allowed-paths?${query}`,
        AbortSignal.timeout(giveBackWithin),
      );
      // A dispatcher that does not know the read gives no permission either.
      allowed = response.ok && ((await response.json()) as AllowedPaths).allowed;
    } catch {
      // Not known: the question says what holds without the permission.
    }
    // Another item may be asked about by now.
    if (this.target() === item) {
      this.again.set(!allowed);
    }
  }

  protected async confirm(): Promise<void> {
    const item = this.asked();
    if (!item || this.sending()) {
      return;
    }
    this.sending.set(key(item));
    this.open.set(false);
    const request = new AbortController();
    const unanswered = setTimeout(() => request.abort(), giveBackWithin);
    // Without a button of its own the answer names its item.
    const about = this.item() ? '' : `${item.repo} #${item.number}: `;
    try {
      const response = await this.api.post(
        '/v1/give-back',
        { repo: item.repo, number: item.number },
        request.signal,
      );
      this.say(
        about +
          (response.ok
            ? 'Given back. partition goes on with it in a moment.'
            : await this.refusal(response)),
      );
    } catch (error) {
      if (error instanceof TokenNotRenewed) {
        this.say(`${about}Your sign-in could not be renewed. Nothing was given back; try again.`);
      } else if (!(error instanceof SessionEnded)) {
        this.say(`${about}No answer came, so ${unknownOutcome}`);
      }
    } finally {
      clearTimeout(unanswered);
      this.sending.set('');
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
      return 'There is no such item, or you may not see it.';
    }
    if (body.error && Object.hasOwn(giveBackRefusals, body.error)) {
      return giveBackRefusals[body.error];
    }
    if (response.status >= 500) {
      return `The dispatcher failed, so ${unknownOutcome}`;
    }
    return `The dispatcher refused the give-back (status ${response.status}).`;
  }
}
