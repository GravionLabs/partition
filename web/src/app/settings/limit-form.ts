import {
  ChangeDetectionStrategy,
  Component,
  computed,
  DestroyRef,
  effect,
  ElementRef,
  inject,
  input,
  signal,
  untracked,
  viewChild,
} from '@angular/core';
import { HxButton, HxDialog, HxField, HxForm, HxInput, HxInputNumber } from '@gravionlabs/helix-ui';
import { Api, SessionEnded, TokenNotRenewed } from '../data/api';
import { Follower } from '../data/follower';
import type { ReadWorker } from '../data/read';
import { exact } from '../room/time';
import { numberOf, textOf } from './controls';
import { columnStyles } from './form-columns';
import { injectInvalidFocus, recheck, rowStyles } from './setting-form';
import { Sends, saveWithin } from './setting-save';
import { slotCount } from './slots';
import type { FieldErrors } from './values';

const unknownOutcome = 'it is not known whether the change was made. The state is read anew.';

/** What each refusal of POST /v1/slots says to the person (docs/read.md). */
export const limitRefusals: Record<string, string> = {
  no_right: 'You may not limit the slots of this worker.',
  account_not_linked: 'Your account is not linked to a user, so it may not set a limit.',
  no_worker: 'There is no such worker any more.',
};

/** A limit to be set, or with `slots` null to be removed. */
interface Question {
  slots: number | null;
  until?: string;
}

const describeLimit = (slots: number, until?: string) =>
  `${slotCount(slots)}, ${until ? `until ${exact(Date.parse(until))}` : 'without an end'}`;

/** Sets and removes the limit by hand of one worker. */
@Component({
  selector: 'app-limit-form',
  imports: [HxButton, HxDialog, HxField, HxForm, HxInput, HxInputNumber],
  changeDetection: ChangeDetectionStrategy.OnPush,
  styles: [
    rowStyles,
    columnStyles,
    `
      p:empty {
        margin: 0;
      }
      input {
        box-sizing: border-box;
        max-width: 100%;
      }
      dt {
        font-weight: 600;
      }
      dd {
        margin: 0 0 0.75rem;
      }
    `,
  ],
  template: `
    <form
      hxForm
      (focusout)="leave()"
      [attr.aria-label]="'Limit of ' + title()"
      novalidate
      (submit)="$event.preventDefault(); submit()"
    >
      <div class="columns">
        <hx-field
          label="Limit in slots"
          [hint]="'A whole number from 0 to ' + worker().slots"
          [error]="errors()['slots']"
        >
          <hx-input-number
            name="slots"
            [min]="0"
            [max]="worker().slots"
            [maxFractionDigits]="0"
            [useGrouping]="false"
            [value]="number(slots())"
            (valueChange)="slots.set(text($event)); errors.set({})"
          />
        </hx-field>
        <hx-field
          label="Until"
          [hint]="
            untilInForce() + '. In the time of your browser; empty for a limit without an end'
          "
          [error]="errors()['until']"
        >
          <input
            #untilInput
            hx-input
            type="datetime-local"
            name="until"
            [value]="until()"
            (input)="until.set($any($event.target).value); errors.set({})"
          />
        </hx-field>
      </div>
      @if (errors()['']; as message) {
        <p class="error" role="alert">{{ message }}</p>
      }
      <div class="actions">
        <button hx-button type="submit" [loading]="sending()">Set limit</button>
        @if (limited()) {
          <button hx-button variant="outlined" severity="danger" type="button" (click)="remove()">
            Remove limit
          </button>
        }
      </div>
    </form>
    <p #answer role="status" tabindex="-1">{{ message() }}</p>
    <hx-dialog
      [visible]="!!question()"
      (visibleChange)="$event || question.set(null)"
      [header]="'Change ' + subject()"
      [closable]="false"
      size="sm"
    >
      @if (question(); as q) {
        <p>Sessions that run go on.</p>
        <dl>
          <dt>Current value</dt>
          <dd class="old">{{ current() }}</dd>
          <dt>New value</dt>
          <dd class="new">{{ next(q) }}</dd>
        </dl>
      }
      <div hxDialogFooter>
        <button
          hx-button
          variant="text"
          severity="secondary"
          type="button"
          (click)="question.set(null)"
        >
          Cancel
        </button>
        <button
          hx-button
          type="button"
          [severity]="question()?.slots === null ? 'danger' : 'primary'"
          (click)="confirm()"
        >
          {{ question()?.slots === null ? 'Remove limit' : 'Change' }}
        </button>
      </div>
    </hx-dialog>
  `,
})
export class LimitForm {
  private readonly api = inject(Api);
  private readonly follower = inject(Follower);
  private readonly sends = inject(Sends);
  private readonly focusInvalid = injectInvalidFocus();
  private readonly answer = viewChild.required<ElementRef<HTMLElement>>('answer');
  private readonly untilInput = viewChild.required<ElementRef<HTMLInputElement>>('untilInput');
  private gone = false;

  readonly user = input.required<string>();
  readonly worker = input.required<ReadWorker>();

  protected readonly title = computed(() => `${this.user()} / ${this.worker().name}`);
  protected readonly subject = computed(() => `the limit of ${this.title()}`);
  protected readonly sending = computed(() => this.sends.sending(this.subject()));
  protected readonly limited = computed(() => this.worker().slots_by === 'by_hand');
  protected readonly current = computed(() =>
    this.limited()
      ? describeLimit(this.worker().limit!, this.worker().limit_until)
      : 'No limit by hand',
  );
  protected readonly slots = signal('');
  protected readonly until = signal('');
  protected readonly errors = signal<FieldErrors>({});
  protected readonly question = signal<Question | null>(null);
  protected readonly message = signal('');

  constructor() {
    inject(DestroyRef).onDestroy(() => (this.gone = true));
    // What became of a change after its form was left is said once, by the form that shows now.
    effect(() => {
      const told = this.sends.told(this.subject());
      if (told) {
        this.message.set(told);
        untracked(() => this.sends.forget(this.subject()));
      }
    });
  }

  /** Whether something is typed that is not on its way. */
  dirty(): boolean {
    return !this.sending() && !!(this.slots() || this.until());
  }

  discard(): void {
    this.slots.set('');
    this.until.set('');
    this.errors.set({});
    this.hxForm().reset();
  }

  protected next(question: Question): string {
    return question.slots === null
      ? 'No limit by hand'
      : describeLimit(question.slots, question.until);
  }

  private readonly hxForm = viewChild.required(HxForm);
  protected readonly number = numberOf;
  protected readonly text = textOf;
  protected readonly untilInForce = computed(() => {
    if (!this.limited()) {
      return 'In force: no limit by hand, the default';
    }
    const until = this.worker().limit_until;
    return `In force: ${until ? `until ${exact(Date.parse(until))}` : 'without an end'}, set by hand`;
  });

  private check() {
    const errors: FieldErrors = {};
    const slots = this.slots().trim();
    if (!/^\d{1,6}$/.test(slots)) {
      errors['slots'] = 'Write a whole number; 0 is no session.';
    }
    // A time that is filled in only in part has an empty value, which would mean no end.
    const until = this.until();
    const end = until ? Date.parse(until) : undefined;
    if (this.untilInput().nativeElement.validity.badInput || Number.isNaN(end)) {
      errors['until'] = 'Write a whole date and time, or leave it empty.';
    }
    return { errors, slots, end };
  }

  protected leave(): void {
    recheck(this.hxForm().submitted(), this.check().errors, this.errors);
  }

  protected submit(): void {
    const { errors, slots, end } = this.check();
    this.errors.set(errors);
    if (Object.keys(errors).length) {
      this.focusInvalid();
    } else {
      this.ask({
        slots: Number(slots),
        until: end === undefined ? undefined : new Date(end).toISOString(),
      });
    }
  }

  protected remove(): void {
    this.errors.set({});
    this.ask({ slots: null });
  }

  private ask(question: Question): void {
    if (!this.sending()) {
      this.message.set('');
      this.question.set(question);
    }
  }

  protected async confirm(): Promise<void> {
    const question = this.question();
    if (!question || this.sending()) {
      return;
    }
    this.question.set(null);
    const key = this.subject();
    const body = { user: this.user(), worker: this.worker().name, ...question };
    this.sends.start(key);
    const request = new AbortController();
    const unanswered = setTimeout(() => request.abort(), saveWithin);
    try {
      const response = await this.api.post('/v1/slots', body, request.signal);
      const answer = (await response.json().catch(() => ({}))) as {
        error?: string;
        message?: string;
        max?: number;
      };
      if (response.ok && answer.max !== undefined) {
        if (!this.gone) {
          this.slots.set('');
          this.until.set('');
          this.hxForm().reset();
        }
        this.say(
          key,
          question.slots === null
            ? 'The limit is removed.'
            : 'The limit is set. It holds from the next pull of the worker.',
        );
      } else if (answer.error === 'invalid_value' && answer.message) {
        if (this.gone) {
          this.say(key, `The change was refused: ${answer.message}`);
        } else {
          const field = answer.message.includes('future') ? 'until' : 'slots';
          this.errors.set({ [field]: answer.message });
          this.focusInvalid();
        }
      } else if (answer.error && Object.hasOwn(limitRefusals, answer.error)) {
        this.say(key, limitRefusals[answer.error]);
      } else if (response.ok || response.status >= 500) {
        this.say(key, `The dispatcher failed, so ${unknownOutcome}`);
      } else {
        this.say(key, `The dispatcher refused the change (status ${response.status}).`);
      }
    } catch (error) {
      if (error instanceof TokenNotRenewed) {
        this.say(key, 'Your sign-in could not be renewed. Nothing was changed; try again.');
      } else if (!(error instanceof SessionEnded)) {
        this.say(key, `No answer came, so ${unknownOutcome}`);
      }
    } finally {
      clearTimeout(unanswered);
      this.sends.end(key);
      // The state shows the limit; it also ends the view for an ended session.
      void this.follower.reread();
    }
  }

  private say(key: string, message: string): void {
    if (this.gone) {
      this.sends.keep(key, message);
    } else {
      this.message.set(message);
      this.answer().nativeElement.focus();
    }
  }
}
