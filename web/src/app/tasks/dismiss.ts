import {
  ChangeDetectionStrategy,
  Component,
  effect,
  ElementRef,
  inject,
  signal,
  untracked,
  viewChild,
} from '@angular/core';
import { HxButton, HxDialog } from '@gravionlabs/helix-ui';
import { Api, SessionEnded, TokenNotRenewed } from '../data/api';
import { Follower } from '../data/follower';
import { Me } from '../data/me';
import type { ReadTask } from '../data/read';
import { StateStore } from '../data/state.store';
import { asksForPerson } from './tasks';

/** A dismissal without an answer after this long is taken as lost. */
export const dismissWithin = 30_000;

const unknownOutcome = 'it is not known whether the task was dismissed. The state is read anew.';

/** What each refusal of POST /v1/dismiss-task says to the person (docs/read.md). */
export const dismissRefusals: Record<string, string> = {
  no_right:
    'You may not dismiss this task. It needs the operator role, its repository granted to you, ' +
    'and the admin role for the task of another user.',
  account_not_linked: 'Your account is not linked to a user, so it may not dismiss a task.',
  no_task: 'There is no such task, or you may not see it.',
  not_failed: 'This task did not fail, so there is nothing to dismiss.',
};

/** Whether the task still asks for a person and this one may dismiss it. */
export function mayDismiss(task: ReadTask, me: Me): boolean {
  return asksForPerson(task) && me.operates(task.user);
}

const key = (task: ReadTask) => `${task.repo}#task-${task.number}`;
/** The key of the row of a task in "Needs you" (room/needs.ts). */
const rowKey = (task: ReadTask) => `task ${task.repo}#${task.number}`;

/**
 * Dismisses a failed task, after a question: a list asks through `ask`, and the answer stays here
 * also when the row or the button of the task is gone.
 */
@Component({
  selector: 'app-dismiss-task',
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
    <p #answer role="status" tabindex="-1">{{ message() }}</p>
    <hx-dialog
      [(visible)]="open"
      [header]="'Dismiss task ' + target()?.number + ' of ' + target()?.repo + '?'"
      [closable]="false"
      size="sm"
    >
      <p>
        It no longer waits under Needs you. It stays on the page of the tasks. A dismissal cannot be
        taken back.
      </p>
      <div hxDialogFooter>
        <button hx-button variant="text" severity="secondary" type="button" (click)="open.set(false)">Cancel</button>
        <button hx-button type="button" (click)="confirm()">Dismiss task</button>
      </div>
    </hx-dialog>
  `,
})
export class DismissTask {
  private readonly api = inject(Api);
  private readonly follower = inject(Follower);
  private readonly store = inject(StateStore);
  private readonly me = inject(Me);
  private readonly answer = viewChild.required<ElementRef<HTMLElement>>('answer');

  protected readonly open = signal(false);
  /** The task whose dismissal is on its way. */
  private readonly pending = signal<ReadTask | undefined>(undefined);
  protected readonly message = signal('');
  protected readonly target = signal<ReadTask | undefined>(undefined);

  constructor() {
    // Who the person is, once it matters; a failed read is tried again with the next state.
    effect(() => {
      if ((this.store.state()?.tasks ?? []).some(asksForPerson)) {
        untracked(() => void this.me.read());
      }
    });
  }

  /** The key of the task whose dismissal is on its way in the list that names it so. */
  sending(form: 'task' | 'row' = 'task'): string {
    const task = this.pending();
    return task ? (form === 'row' ? rowKey(task) : key(task)) : '';
  }

  ask(task: ReadTask): void {
    if (!this.pending()) {
      this.target.set(task);
      this.message.set('');
      this.open.set(true);
    }
  }

  protected async confirm(): Promise<void> {
    const task = this.target();
    if (!task || this.pending()) {
      return;
    }
    this.pending.set(task);
    this.open.set(false);
    const request = new AbortController();
    const unanswered = setTimeout(() => request.abort(), dismissWithin);
    const about = `${task.repo} task ${task.number}: `;
    try {
      const response = await this.api.post(
        '/v1/dismiss-task',
        { repo: task.repo, number: task.number },
        request.signal,
      );
      this.say(about + (response.ok ? 'Dismissed.' : await this.refusal(response)));
    } catch (error) {
      if (error instanceof TokenNotRenewed) {
        this.say(`${about}Your sign-in could not be renewed. Nothing was dismissed; try again.`);
      } else if (!(error instanceof SessionEnded)) {
        this.say(`${about}No answer came, so ${unknownOutcome}`);
      }
    } finally {
      clearTimeout(unanswered);
      this.pending.set(undefined);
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
      this.me.forget();
    }
    if (body.error && Object.hasOwn(dismissRefusals, body.error)) {
      return dismissRefusals[body.error];
    }
    if (response.status >= 500) {
      return `The dispatcher failed, so ${unknownOutcome}`;
    }
    return `The dispatcher refused the dismissal (status ${response.status}).`;
  }
}
