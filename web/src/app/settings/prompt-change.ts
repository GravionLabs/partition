import { ChangeDetectionStrategy, Component, inject, output, signal } from '@angular/core';
import { HxButton, HxDialog } from '@gravionlabs/helix-ui';
import { Api, SessionEnded, TokenNotRenewed } from '../data/api';
import type { ReadPrompt } from '../data/read-prompts';
import { PromptDiff } from './prompt-diff';

/** A change the person is asked to confirm. `text` is null for a removal. */
export interface Question {
  role: string;
  revision: number;
  text: string | null;
  before: string;
  after: string;
}

/** What came of a change that was sent. */
export interface Answer {
  asked: Question;
  saved: boolean;
  /** What is said of it; empty for a refused text and for an ended session. */
  message: string;
  /** Why the text was refused. */
  refused: string;
  /** The prompt as it is now, after a change or when somebody else made one. */
  prompt?: ReadPrompt;
}

/** What each refusal of POST /v1/prompts says to the person (docs/read.md). */
export const promptRefusals: Record<string, string> = {
  no_right: 'You may not change a prompt.',
  account_not_linked: 'Your account is not linked to a user, so it may not change a prompt.',
};

/** Shows what a change of a prompt changes, asks, sends it and tells what came of it. */
@Component({
  selector: 'app-prompt-change',
  imports: [HxButton, HxDialog, PromptDiff],
  changeDetection: ChangeDetectionStrategy.OnPush,
  template: `
    <hx-dialog
      header="Change the prompt?"
      size="lg"
      [visible]="!!question()"
      (visibleChange)="$event || question.set(null)"
      [closable]="false"
    >
      @if (question(); as q) {
        <p>
          A prompt steers sessions that can push. Jobs made from now on get this text,
          {{ q.role }} of the whole instance.
        </p>
        <app-prompt-diff [before]="q.before" [after]="q.after" />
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
          [severity]="question()?.text === null ? 'danger' : 'primary'"
          (click)="confirm()"
        >
          {{ question()?.text === null ? 'Remove stored prompt' : 'Change' }}
        </button>
      </div>
    </hx-dialog>
  `,
})
export class PromptChange {
  readonly answered = output<Answer>();

  private readonly api = inject(Api);
  protected readonly question = signal<Question | null>(null);
  private readonly busy = signal(false);
  readonly sending = this.busy.asReadonly();

  ask(question: Question): void {
    if (!this.busy()) {
      this.question.set(question);
    }
  }

  protected async confirm(): Promise<void> {
    const asked = this.question();
    if (!asked || this.busy()) {
      return;
    }
    this.question.set(null);
    this.busy.set(true);
    const answer = await this.send(asked);
    this.busy.set(false);
    this.answered.emit({ asked, saved: false, message: '', refused: '', ...answer });
  }

  private async send(q: Question): Promise<Partial<Answer>> {
    try {
      const response = await this.api.post(
        '/v1/prompts',
        { role: q.role, revision: q.revision, text: q.text },
        AbortSignal.timeout(30_000),
      );
      const body = (await response.json().catch(() => ({}))) as {
        error?: string;
        message?: string;
        prompt?: ReadPrompt;
      };
      if (response.ok && body.prompt) {
        return {
          saved: true,
          message: 'Saved. It holds for the jobs made from now on.',
          prompt: body.prompt,
        };
      }
      if (response.status === 409 && body.prompt) {
        return {
          message: `${body.prompt.by ?? 'Someone else'} changed this prompt meanwhile. Nothing was changed; check the text in force and save again.`,
          prompt: body.prompt,
        };
      }
      if (body.error === 'invalid_value' && body.message) {
        return { refused: body.message };
      }
      if (body.error && Object.hasOwn(promptRefusals, body.error)) {
        return { message: promptRefusals[body.error] };
      }
      return { message: `The dispatcher refused the change (status ${response.status}).` };
    } catch (error) {
      if (error instanceof TokenNotRenewed) {
        return { message: 'Your sign-in could not be renewed. Nothing was changed; try again.' };
      }
      if (error instanceof SessionEnded) {
        return {};
      }
      return { message: 'No answer came, so it is not known whether the change was made.' };
    }
  }
}
