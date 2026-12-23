import {
  ChangeDetectionStrategy,
  Component,
  ElementRef,
  inject,
  input,
  output,
  signal,
  viewChild,
} from '@angular/core';
import { HxButton, HxDialog } from '@gravionlabs/helix-ui';
import { Api, SessionEnded, TokenNotRenewed } from '../data/api';
import { Follower } from '../data/follower';
import type { ReadSetting } from '../data/read';
import { describe, refusedField } from './values';

/** A change without an answer after this long is taken as lost. */
export const saveWithin = 30_000;

const unknownOutcome = 'it is not known whether the change was made. The settings are read anew.';

/** What each refusal of POST /v1/settings says to the person (docs/read.md). */
export const refusals: Record<string, string> = {
  no_right: 'You may not change this setting.',
  account_not_linked: 'Your account is not linked to a user, so it may not change a setting.',
  no_worker: 'There is no such worker any more.',
};

export interface Refusal {
  /** Empty when it is about the whole form. */
  field: string;
  message: string;
}

interface Question {
  value: unknown;
  current: ReadSetting;
  /** Set when the setting changed after the person was asked. */
  changedBy?: string;
}

/**
 * Sends one change of a setting: it shows old and new value and asks, sends, and asks again when
 * the setting changed meanwhile.
 */
@Component({
  selector: 'app-setting-save',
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
    dt {
      font-weight: 600;
    }
    dd {
      margin: 0 0 0.75rem;
    }
  `,
  template: `
    <p #answer role="status" tabindex="-1">{{ message() }}</p>
    <hx-dialog
      [visible]="!!question()"
      (visibleChange)="$event || cancel()"
      [header]="'Change ' + subject()"
      [closable]="false"
      size="sm"
    >
      @if (question(); as q) {
        @if (q.changedBy) {
          <p role="alert">
            {{ q.changedBy }} changed this setting meanwhile. Check the current value and confirm
            again.
          </p>
        }
        <dl>
          <dt>Current value</dt>
          @for (line of lines(q.current.value); track $index) {
            <dd class="old">{{ line }}</dd>
          }
          <dt>New value</dt>
          @for (line of lines(q.value); track $index) {
            <dd class="new">{{ line }}</dd>
          }
        </dl>
      }
      <div hxDialogFooter>
        <button hx-button type="button" variant="text" (click)="cancel()">Cancel</button>
        <button hx-button type="button" (click)="confirm()">Change</button>
      </div>
    </hx-dialog>
  `,
})
export class SettingSave {
  private readonly api = inject(Api);
  private readonly follower = inject(Follower);
  private readonly answer = viewChild.required<ElementRef<HTMLElement>>('answer');

  /** What is changed, as a person says it. */
  readonly subject = input.required<string>();
  /** The setting as it is now. */
  readonly setting = input.required<ReadSetting>();
  /** The setting as the dispatcher answered it, after a change or a conflict. */
  readonly answered = output<ReadSetting>();
  readonly saved = output<void>();
  readonly refused = output<Refusal>();

  readonly sending = signal(false);
  protected readonly question = signal<Question | null>(null);
  protected readonly message = signal('');

  protected lines(value: unknown): string[] {
    return describe(this.setting().name, value);
  }

  /** Asks whether the setting is to have this value. */
  ask(value: unknown): void {
    if (!this.sending()) {
      this.message.set('');
      this.question.set({ value, current: this.setting() });
    }
  }

  protected cancel(): void {
    this.question.set(null);
  }

  protected async confirm(): Promise<void> {
    const question = this.question();
    if (!question || this.sending()) {
      return;
    }
    this.question.set(null);
    this.sending.set(true);
    const { name, user, worker, revision } = question.current;
    const request = new AbortController();
    const unanswered = setTimeout(() => request.abort(), saveWithin);
    try {
      const response = await this.api.post(
        '/v1/settings',
        { name, user, worker, revision, value: question.value },
        request.signal,
      );
      const body = (await response.json().catch(() => ({}))) as {
        error?: string;
        message?: string;
        setting?: ReadSetting;
      };
      if (response.ok && body.setting) {
        this.answered.emit(body.setting);
        this.saved.emit();
        this.say('Saved. It holds from the next claim on.');
      } else if (response.status === 409 && body.setting) {
        this.answered.emit(body.setting);
        this.question.set({
          value: question.value,
          current: body.setting,
          changedBy: body.setting.by ?? 'Someone else',
        });
      } else if (body.error === 'invalid_value' && body.message) {
        this.refused.emit({ field: refusedField(body.message), message: body.message });
      } else if (body.error && Object.hasOwn(refusals, body.error)) {
        this.say(refusals[body.error]);
      } else if (response.ok || response.status >= 500) {
        this.say(`The dispatcher failed, so ${unknownOutcome}`);
      } else {
        this.say(`The dispatcher refused the change (status ${response.status}).`);
      }
    } catch (error) {
      if (error instanceof TokenNotRenewed) {
        this.say('Your sign-in could not be renewed. Nothing was changed; try again.');
      } else if (!(error instanceof SessionEnded)) {
        this.say(`No answer came, so ${unknownOutcome}`);
      }
    } finally {
      clearTimeout(unanswered);
      this.sending.set(false);
      // Also ends the view for an ended session, and the page reads the settings anew.
      void this.follower.reread();
    }
  }

  private say(message: string): void {
    this.message.set(message);
    this.answer().nativeElement.focus();
  }
}
