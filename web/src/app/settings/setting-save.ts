import {
  ChangeDetectionStrategy,
  Component,
  computed,
  DestroyRef,
  effect,
  ElementRef,
  inject,
  Injectable,
  input,
  output,
  signal,
  untracked,
  viewChild,
} from '@angular/core';
import { HxButton, HxDialog } from '@gravionlabs/helix-ui';
import { Api, SessionEnded, TokenNotRenewed } from '../data/api';
import { Follower } from '../data/follower';
import type { ReadSetting } from '../data/read';
import { describe, refusedField } from './values';

/** A change without an answer after this long is taken as lost. */
export const saveWithin = 30_000;

export const unknownOutcome =
  'it is not known whether the change was made. The settings are read anew.';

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
  /** Makes the value again from the one someone else set meanwhile. */
  rebase?: (current: unknown) => unknown;
  current: ReadSetting;
  /** Set when the setting changed after the person was asked. */
  changedBy?: string;
}

/**
 * The changes on their way, and what became of those whose form was left before the answer came,
 * by the key of the form. The settings page provides it: its forms live as long as their page of
 * the view is shown.
 */
@Injectable()
export class Sends {
  private readonly pending = signal<ReadonlySet<string>>(new Set());
  private readonly untold = signal<ReadonlyMap<string, string>>(new Map());

  sending(key: string): boolean {
    return this.pending().has(key);
  }

  told(key: string): string {
    return this.untold().get(key) ?? '';
  }

  start(key: string): void {
    this.pending.update((all) => new Set(all).add(key));
  }

  end(key: string): void {
    this.pending.update((all) => new Set([...all].filter((s) => s !== key)));
  }

  keep(key: string, message: string): void {
    this.untold.update((all) => new Map(all).set(key, message));
  }

  forget(key: string): void {
    this.untold.update((all) => new Map([...all].filter(([s]) => s !== key)));
  }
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
      [header]="(removing() ? 'Remove ' : 'Change ') + subject()"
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
        @for (note of notes()(q.current.value, q.value); track $index) {
          <p class="follows">{{ note }}</p>
        }
        @if (!removing()) {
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
      }
      <div hxDialogFooter>
        <button hx-button variant="text" severity="secondary" type="button" (click)="cancel()">Cancel</button>
        <button
          hx-button
          type="button"
          [severity]="takesAway() ? 'danger' : 'primary'"
          (click)="confirm()"
        >
          {{ takesAway() ? 'Remove ' + removes() : 'Change' }}
        </button>
      </div>
    </hx-dialog>
  `,
})
export class SettingSave {
  private readonly api = inject(Api);
  private readonly follower = inject(Follower);
  private readonly answer = viewChild.required<ElementRef<HTMLElement>>('answer');

  /**
   * What is changed, as a person says it. Not required: the form around reads `sending` before its
   * own template has bound it.
   */
  readonly subject = input('');
  /** What the change is kept under in `Sends`, for a form beside another of the same subject. The
   * subject, when there is none. */
  readonly key = input('');
  /** The setting as it is now. */
  readonly setting = input.required<ReadSetting>();
  /** What follows from the change, said before the person confirms. */
  readonly notes = input<(current: unknown, next: unknown) => string[]>(() => []);
  /** What is said after the change. */
  readonly done = input('Saved. It holds from the next claim on.');
  /** The setting is taken away: the notes alone are asked about, and the value is `null`. */
  readonly removing = input(false);
  /** What the value `null` takes away, as the button that confirms it names it; none where no value
   * removes something. */
  readonly removes = input('');
  /** The field of the form a refusal is about. */
  readonly fieldOf = input<(message: string) => string>(refusedField);
  /** The setting as the dispatcher answered it, after a change or a conflict. */
  readonly answered = output<ReadSetting>();
  readonly saved = output<void>();
  readonly refused = output<Refusal>();

  /** Whether the question is about taking something away. */
  protected readonly takesAway = computed(
    () => !!this.removes() && this.question()?.value === null,
  );

  private readonly sends = inject(Sends);
  private gone = false;

  private readonly keptAs = computed(() => this.key() || this.subject());
  readonly sending = computed(() => this.sends.sending(this.keptAs()));
  protected readonly question = signal<Question | null>(null);
  protected readonly message = signal('');

  constructor() {
    inject(DestroyRef).onDestroy(() => (this.gone = true));
    // What became of a change after its form was left is said once, by the form that shows now.
    effect(() => {
      const told = this.sends.told(this.keptAs());
      if (told) {
        this.message.set(told);
        untracked(() => this.sends.forget(this.keptAs()));
      }
    });
  }

  protected lines(value: unknown): string[] {
    return describe(this.setting().name, value);
  }

  /** Asks whether the setting is to have this value. */
  ask(value: unknown, rebase?: (current: unknown) => unknown): void {
    if (!this.sending()) {
      this.message.set('');
      this.question.set({ value, rebase, current: this.setting() });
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
    const key = this.keptAs();
    this.sends.start(key);
    const say = (message: string) => this.say(key, message);
    const { name, repo, user, worker, revision } = question.current;
    const request = new AbortController();
    const unanswered = setTimeout(() => request.abort(), saveWithin);
    try {
      const response = await this.api.post(
        '/v1/settings',
        { name, repo, user, worker, revision, value: question.value },
        request.signal,
      );
      const body = (await response.json().catch(() => ({}))) as {
        error?: string;
        message?: string;
        setting?: ReadSetting;
      };
      if (
        this.removing() &&
        body.setting?.value === null &&
        (response.ok || response.status === 409)
      ) {
        // Gone, also when someone else was faster. The form goes with it, so nothing is said here.
        if (!this.gone) {
          this.answered.emit(body.setting);
        }
      } else if (response.ok && body.setting) {
        if (!this.gone) {
          this.answered.emit(body.setting);
          this.saved.emit();
        }
        // It names what was added by itself.
        this.say(key, this.done());
      } else if (response.status === 409 && body.setting && this.gone) {
        const by = body.setting.by ?? 'Someone else';
        say(`${by} changed this setting meanwhile. Nothing was changed.`);
      } else if (response.status === 409 && body.setting) {
        this.answered.emit(body.setting);
        this.question.set({
          value: question.rebase ? question.rebase(body.setting.value) : question.value,
          rebase: question.rebase,
          current: body.setting,
          changedBy: body.setting.by ?? 'Someone else',
        });
      } else if (body.error === 'invalid_value' && body.message) {
        if (this.gone) {
          say(`The change was refused: ${body.message}`);
        } else {
          this.refused.emit({
            field: this.fieldOf()(body.message),
            message: body.message,
          });
        }
      } else if (body.error && Object.hasOwn(refusals, body.error)) {
        say(refusals[body.error]);
      } else if (response.ok || response.status >= 500) {
        say(`The dispatcher failed, so ${unknownOutcome}`);
      } else {
        say(`The dispatcher refused the change (status ${response.status}).`);
      }
    } catch (error) {
      if (error instanceof TokenNotRenewed) {
        say('Your sign-in could not be renewed. Nothing was changed; try again.');
      } else if (!(error instanceof SessionEnded)) {
        say(`No answer came, so ${unknownOutcome}`);
      }
    } finally {
      clearTimeout(unanswered);
      this.sends.end(key);
      // Also ends the view for an ended session, and the page reads the settings anew.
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
