import {
  ChangeDetectionStrategy,
  Component,
  computed,
  effect,
  ElementRef,
  inject,
  input,
  output,
  signal,
  untracked,
  viewChild,
} from '@angular/core';
import { HxButton, HxDialog } from '@gravionlabs/helix-ui';
import { Api, SessionEnded, TokenNotRenewed } from '../data/api';
import { DashboardStore } from '../data/dashboard.store';
import { Follower } from '../data/follower';
import type { ReadItem, ReadMe } from '../data/read';

/** A take-over without an answer after this long is taken as lost. */
export const takeOverWithin = 30_000;

/** The steps of an item that is not in work. */
const notInWork = ['new', 'handover', 'merged', 'closed', 'done'];

const noRight =
  'You may not take this item over. It needs the operator role, its repository granted to you, ' +
  'and the admin role for the item of another user.';
const unknownOutcome = 'it is not known whether the item was taken over. The state is read anew.';

/** What each refusal of POST /v1/take-over says to the person (docs/read.md). */
export const refusals: Record<string, string> = {
  no_right: noRight,
  account_not_linked: 'Your account is not linked to a user, so it may not take an item over.',
  merge_asked: 'A merge of this item has begun, and it is not stopped. Wait for its end.',
  taken_over_already: 'This item is taken over already.',
  handed_over_or_ended: 'This item is handed over, merged or closed already.',
  not_in_work: 'No session of this item was started yet, so there is nothing to take over.',
  not_decided_yet:
    'This item was given back or accepted again, and the dispatcher has not taken that yet. ' +
    'Try again in a moment.',
  flow_without_take_over: 'The flow of this item does not know a take-over.',
};

/** Takes the item in work over, after a question (docs/running.md). */
@Component({
  selector: 'app-hand-over',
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
    @if (offered() || sending()) {
      <p>
        <button hx-button type="button" [loading]="sending()" (click)="ask()">
          Hand over to poimen
        </button>
      </p>
    }
    <p #answer role="status" tabindex="-1">{{ message() }}</p>
    <hx-dialog
      [(visible)]="open"
      [header]="'Hand over ' + name() + ' to poimen?'"
      [closable]="false"
      size="sm"
    >
      @if (item()?.title; as title) {
        <p>{{ title }}</p>
      }
      <p>The running session is stopped. Changes it had not committed are lost.</p>
      @if (item()?.can_give_back) {
        <p>partition goes on with this item only when the item is given back.</p>
      } @else {
        <p>
          The handover of this flow is final: partition does not go on with this item, and it cannot
          be given back.
        </p>
      }
      <div hxDialogFooter>
        <button hx-button type="button" variant="text" (click)="open.set(false)">Cancel</button>
        <button hx-button type="button" severity="danger" (click)="confirm()">Hand over</button>
      </div>
    </hx-dialog>
  `,
})
export class HandOver {
  private readonly api = inject(Api);
  private readonly follower = inject(Follower);
  private readonly store = inject(DashboardStore);
  private readonly answer = viewChild.required<ElementRef<HTMLElement>>('answer');

  readonly item = input<ReadItem>();
  readonly takenOver = output<void>();

  protected readonly open = signal(false);
  protected readonly sending = signal(false);
  protected readonly message = signal('');
  private readonly me = signal<ReadMe | null>(null);
  private reading = false;

  protected readonly name = computed(() => `${this.item()?.repo} #${this.item()?.number}`);
  private readonly takeable = computed(() => {
    const item = this.item();
    return !!item?.can_take_over && !item.inactive && !notInWork.includes(item.step);
  });
  protected readonly offered = computed(() => {
    const me = this.me();
    return (
      this.takeable() &&
      !!me?.roles.includes('operator') &&
      (me.roles.includes('admin') || this.item()?.user === me.user)
    );
  });

  constructor() {
    // Who the person is, once it matters; a failed read is tried again with the next state.
    effect(() => {
      this.store.state();
      if (this.takeable()) {
        untracked(() => void (this.me() ?? this.readMe()));
      }
    });
  }

  protected ask(): void {
    if (!this.sending()) {
      this.message.set('');
      this.open.set(true);
    }
  }

  protected async confirm(): Promise<void> {
    const item = this.item();
    if (!item || this.sending()) {
      return;
    }
    this.sending.set(true);
    this.open.set(false);
    const request = new AbortController();
    const unanswered = setTimeout(() => request.abort(), takeOverWithin);
    try {
      const response = await this.api.post(
        '/v1/take-over',
        { repo: item.repo, number: item.number },
        request.signal,
      );
      if (response.ok) {
        this.takenOver.emit();
        this.say('Wait 30 seconds before you go on: the session may still end.');
      } else {
        this.say(await this.refusal(response));
      }
    } catch (error) {
      if (error instanceof TokenNotRenewed) {
        this.say('Your sign-in could not be renewed. Nothing was taken over; try again.');
      } else if (!(error instanceof SessionEnded)) {
        this.say(`No answer came, so ${unknownOutcome}`);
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
    // The button may be gone; the focus goes to what says why.
    this.answer().nativeElement.focus();
  }

  private async refusal(response: Response): Promise<string> {
    const body = (await response.json().catch(() => ({}))) as { error?: string };
    if (response.status === 403) {
      // The roles may have changed.
      this.me.set(null);
    }
    if (response.status === 404) {
      return 'There is no such item, or you may not see it.';
    }
    if (body.error && Object.hasOwn(refusals, body.error)) {
      return refusals[body.error];
    }
    if (response.status >= 500) {
      return `The dispatcher failed, so ${unknownOutcome}`;
    }
    return `The dispatcher refused the take-over (status ${response.status}).`;
  }

  private async readMe(): Promise<void> {
    if (this.reading) {
      return;
    }
    this.reading = true;
    try {
      const response = await this.api.get('/v1/me', AbortSignal.timeout(10_000));
      if (response.ok) {
        this.me.set((await response.json()) as ReadMe);
      }
    } catch {
      // Without an answer there is no button.
    } finally {
      this.reading = false;
    }
  }
}
