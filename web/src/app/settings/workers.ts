import { DocLink } from '../doc-link';
import {
  ChangeDetectionStrategy,
  Component,
  inject,
  output,
  signal,
  viewChild,
} from '@angular/core';
import { HxButton, HxDialog, HxField, HxForm, HxInput } from '@gravionlabs/helix-ui';
import { Api, SessionEnded, TokenNotRenewed } from '../data/api';
import { Follower } from '../data/follower';
import { saveWithin } from './setting-save';
import { formStyles, injectInvalidFocus, recheck } from './setting-form';
import type { FieldErrors } from './values';

export interface WorkerName {
  user: string;
  worker: string;
}

type Action = 'add' | 'new_token' | 'remove';

/** The token of a worker and the steps for its machine. It is kept here only, until the dialog is
 * closed: in no address and no storage of the browser. */
interface Secret extends WorkerName {
  action: Action;
  token: string;
  command: string;
  config: string;
}

interface Session {
  repo: string;
  number: number;
  kind: string;
  role: string;
}

interface Answer {
  error?: string;
  message?: string;
  token?: string;
  command?: string;
  config?: string;
  sessions?: Session[];
}

/** What the refusals of POST /v1/workers say to the person (docs/read.md). */
export const workerRefusals: Record<string, string> = {
  no_right: 'Only an admin changes workers. Nothing was changed.',
  account_not_linked: 'Your account is not linked to a user, so it may not change a worker.',
  no_worker: 'There is no such worker any more.',
  no_listener:
    'The dispatcher does not know how a worker reaches it, so no token was made. Restart it with a certificate.',
};

/** What the form to add a worker does not take, by field. */
function missingNames({ user, worker }: WorkerName): FieldErrors {
  const errors: FieldErrors = {};
  if (!user.trim()) {
    errors['user'] = 'Name the user.';
  }
  if (!worker.trim()) {
    errors['worker'] = 'Name the worker.';
  }
  return errors;
}

/**
 * The dialogs that add a worker, give it a new token and remove it (docs/read.md), and what became
 * of the last of these. The settings page holds it once, outside its pages, so that what it says
 * stays when the page of a worker goes.
 */
@Component({
  selector: 'app-workers',
  imports: [HxForm, DocLink, HxButton, HxDialog, HxField, HxInput],
  changeDetection: ChangeDetectionStrategy.OnPush,
  styles: [
    formStyles,
    `
      :host {
        display: block;
        overflow-wrap: anywhere;
      }
      p:empty {
        margin: 0;
      }
      hx-field,
      input:not([type='checkbox']) {
        width: 100%;
      }
      pre {
        margin: var(--h-space-1) 0 var(--h-space-3);
        padding: var(--h-space-2);
        border: 1px solid var(--h-content-border-color);
        white-space: pre-wrap;
        overflow-wrap: anywhere;
        font-size: var(--h-font-size-sm);
      }
    `,
  ],
  template: `
    <p role="status">{{ message() }}</p>

    <hx-dialog
      header="Add a worker"
      [visible]="!!adding()"
      (visibleChange)="$event || closeAdd()"
      [canClose]="notSending"
    >
      @if (adding(); as draft) {
        <form
          hxForm
          aria-label="Add a worker"
          novalidate
          (focusout)="leave()"
          (submit)="$event.preventDefault(); add()"
        >
          <hx-field label="User" hint="Whose jobs the worker takes" [error]="errors()['user']">
            <input
              hx-input
              name="user"
              autocomplete="off"
              [value]="draft.user"
              (input)="edit({ user: $any($event.target).value })"
            />
          </hx-field>
          <hx-field
            label="Name"
            hint="The role of the machine, for example laptop"
            [error]="errors()['worker']"
          >
            <input
              hx-input
              name="worker"
              autocomplete="off"
              [value]="draft.worker"
              (input)="edit({ worker: $any($event.target).value })"
            />
          </hx-field>
          @if (errors()['']; as message) {
            <p class="error" role="alert">{{ message }}</p>
          }
          <div class="actions">
            <button hx-button type="submit" [loading]="sending()">Add worker</button>
          </div>
        </form>
      }
    </hx-dialog>

    <hx-dialog
      [header]="question()?.header ?? ''"
      size="sm"
      [visible]="!!question()"
      (visibleChange)="$event || cancel()"
      [closable]="false"
    >
      @if (question()?.action === 'new_token') {
        <p>
          The token in use stops working. The running worker ends at its next request and does not
          report its sessions. Start it again with the new token.
        </p>
      } @else {
        <p>
          Its token is revoked, and its schedule, its settings and a limit set by hand are removed.
          History and figures stay.
        </p>
      }
      <div hxDialogFooter>
        <button hx-button variant="text" severity="secondary" type="button" (click)="cancel()">
          Cancel
        </button>
        <button
          hx-button
          type="button"
          [severity]="question()?.action === 'remove' ? 'danger' : 'primary'"
          (click)="confirm()"
        >
          {{ question()?.action === 'remove' ? 'Remove worker' : 'Make a new token' }}
        </button>
      </div>
    </hx-dialog>

    <hx-dialog
      [header]="secret() ? 'Token of ' + secret()!.user + ' / ' + secret()!.worker : ''"
      [visible]="!!secret()"
      (visibleChange)="$event || done()"
      [canClose]="keepOpen"
      [closable]="false"
    >
      @if (secret(); as s) {
        <p>
          <strong>The token is shown only now.</strong> When it is lost, make a new one on the page
          of the worker.
        </p>
        @if (s.action === 'new_token') {
          <p>The worker that ran with the old token ends at its next request.</p>
        }
        <p>
          The worker is started on its machine, by you: partition starts no process there. On that
          machine, in one folder:
        </p>
        <p>
          1. Run <code>(umask 077; cat &gt; {{ tokenFile(s) }})</code>, paste the token, press Enter
          and Ctrl-D.
        </p>
        <pre class="token">{{ s.token }}</pre>
        <p>
          2. Save this as <code>worker.yaml</code> and adjust it (<app-doc-link
            name="docs/worker.md"
          />). A machine that has one keeps it.
        </p>
        <pre class="config">{{ s.config }}</pre>
        <p>3. Start the worker.</p>
        <pre class="command">{{ s.command }}</pre>
      }
      <div hxDialogFooter>
        <button hx-button variant="text" severity="secondary" type="button" (click)="done()">
          Done
        </button>
      </div>
    </hx-dialog>
  `,
})
export class Workers {
  private readonly api = inject(Api);
  private readonly follower = inject(Follower);
  private readonly focusInvalid = injectInvalidFocus();
  private readonly hxForm = viewChild(HxForm);
  /** A worker was removed. */
  readonly removed = output<WorkerName>();

  protected readonly adding = signal<WorkerName | null>(null);
  protected readonly question = signal<(WorkerName & { action: Action; header: string }) | null>(
    null,
  );
  protected readonly secret = signal<Secret | null>(null);
  protected readonly errors = signal<FieldErrors>({});
  protected readonly message = signal('');
  readonly sending = signal(false);

  protected readonly notSending = () => !this.sending();
  /** Only Done closes the dialog of a token, so that Escape does not lose it. */
  protected readonly keepOpen = () => false;

  /** The name of the file, as the command names it. */
  protected tokenFile(s: Secret): string {
    return /--token-file (\S+)/.exec(s.command)?.[1] ?? `${s.worker}.token`;
  }

  askAdd(user: string): void {
    if (!this.sending()) {
      this.message.set('');
      this.errors.set({});
      this.adding.set({ user, worker: '' });
    }
  }

  askNewToken({ user, worker }: WorkerName): void {
    this.ask('new_token', user, worker, `New token for ${user} / ${worker}`);
  }

  askRemove({ user, worker }: WorkerName): void {
    this.ask('remove', user, worker, `Remove ${user} / ${worker}`);
  }

  private ask(action: Action, user: string, worker: string, header: string): void {
    if (!this.sending()) {
      this.message.set('');
      this.question.set({ action, user, worker, header });
    }
  }

  protected leave(): void {
    const draft = this.adding();
    if (draft) {
      recheck(this.hxForm()?.submitted(), missingNames(draft), this.errors);
    }
  }

  protected edit(change: Partial<WorkerName>): void {
    this.adding.update((d) => d && { ...d, ...change });
    this.errors.set({});
  }

  protected add(): void {
    const draft = this.adding();
    if (!draft || this.sending()) {
      return;
    }
    const user = draft.user.trim();
    const worker = draft.worker.trim();
    const errors = missingNames(draft);
    this.show(errors);
    if (!Object.keys(errors).length) {
      void this.send('add', user, worker);
    }
  }

  protected closeAdd(): void {
    this.adding.set(null);
  }

  protected cancel(): void {
    this.question.set(null);
  }

  protected confirm(): void {
    const q = this.question();
    if (q && !this.sending()) {
      this.question.set(null);
      void this.send(q.action, q.user, q.worker);
    }
  }

  protected done(): void {
    this.secret.set(null);
  }

  private show(errors: FieldErrors): void {
    this.errors.set(errors);
    this.focusInvalid();
  }

  private async send(action: Action, user: string, worker: string): Promise<void> {
    this.sending.set(true);
    this.message.set('');
    const name = `${user} / ${worker}`;
    /** Says it in the form that asked, or below the settings without one. */
    const say = (message: string, field = '') => {
      if (action === 'add' && this.adding()) {
        this.show({ [field]: message });
      } else {
        this.message.set(message);
      }
    };
    const lost =
      action === 'remove'
        ? `It is not known whether ${name} was removed. The list is read anew.`
        : `It is not known whether a token was made for ${name}. A token cannot be read again: ` +
          'when the worker is in the list, make a new one on its page.';
    const request = new AbortController();
    const unanswered = setTimeout(() => request.abort(), saveWithin);
    try {
      const response = await this.api.post('/v1/workers', { action, user, worker }, request.signal);
      const body = (await response.json().catch(() => ({}))) as Answer;
      if (response.ok && action === 'remove') {
        this.message.set(`Removed ${name}.`);
        this.removed.emit({ user, worker });
      } else if (response.ok && body.token) {
        this.adding.set(null);
        const { token, command = '', config = '' } = body;
        this.secret.set({ action, user, worker, token, command, config });
      } else if (body.error === 'worker_exists') {
        say(
          `${name} is a worker already. Make a new token on its page, or remove it first.`,
          'worker',
        );
      } else if (body.error === 'no_user') {
        say(`There is no user ${user}.`, 'user');
      } else if (body.error === 'invalid_value' && body.message) {
        say(body.message, 'worker');
      } else if (body.error === 'running_sessions' && body.sessions) {
        const sessions = body.sessions
          .map(
            (s) => `${s.role} of ${s.repo}#${s.number}${s.kind === 'issue' ? '' : ` (${s.kind})`}`,
          )
          .join(', ');
        say(`${name} was not removed: it runs ${sessions}. Try again when they have ended.`);
      } else if (body.error && Object.hasOwn(workerRefusals, body.error)) {
        say(workerRefusals[body.error]);
      } else if (response.ok || response.status >= 500) {
        say(lost);
      } else {
        say(`The dispatcher refused the change (status ${response.status}).`);
      }
    } catch (error) {
      if (error instanceof TokenNotRenewed) {
        say('Your sign-in could not be renewed. Nothing was changed; try again.');
      } else if (!(error instanceof SessionEnded)) {
        say(lost);
      }
    } finally {
      clearTimeout(unanswered);
      this.sending.set(false);
      void this.follower.reread();
    }
  }
}
