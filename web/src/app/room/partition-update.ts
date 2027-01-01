import {
  ChangeDetectionStrategy,
  Component,
  computed,
  ElementRef,
  inject,
  input,
  signal,
  viewChild,
} from '@angular/core';
import { HxButton, HxDialog, HxTag } from '@gravionlabs/helix-ui';
import { Api, SessionEnded, TokenNotRenewed } from '../data/api';
import { Follower } from '../data/follower';
import { isAdmin, Me } from '../data/me';
import type { ReadPartitionUpdate } from '../data/read-instance';
import { StateStore } from '../data/state.store';
import { Ago } from './ago';
import { partitionRefusals, partitionTags } from './update-rules';

/** A start without an answer after this long is taken as lost. */
const startWithin = 60_000;

const unknownOutcome =
  'it is not known whether the update was started. The state is read anew.';

/**
 * The update of partition itself (docs/updating.md): for an admin the button that starts one, or
 * the command to run where the web app may not, and how the last one goes on. The dispatcher is
 * away for a moment meanwhile; Follower tries again by itself, and NewVersion loads the web app of
 * the new version.
 */
@Component({
  selector: 'app-partition-update',
  imports: [Ago, HxButton, HxDialog, HxTag],
  changeDetection: ChangeDetectionStrategy.OnPush,
  styles: `
    :host {
      display: block;
      margin-bottom: var(--h-space-3);
    }
    p {
      margin: var(--h-space-1) 0;
      font-size: var(--h-font-size-sm);
    }
    p:empty {
      margin: 0;
    }
    .muted {
      color: var(--h-text-muted-color);
    }
    .reason {
      white-space: pre-line;
    }
    button.start {
      margin-top: var(--h-space-2);
    }
    .command {
      display: flex;
      flex-wrap: wrap;
      align-items: center;
      gap: var(--h-space-2);
    }
    code {
      max-width: 100%;
      font-size: var(--h-font-size-sm);
      overflow-wrap: anywhere;
    }
  `,
  template: `
    @if (update().last; as last) {
      @let tag = tags[last.state];
      <p class="last">
        <hx-tag [severity]="tag.severity" [icon]="tag.icon" [value]="tag.value" />
        Update of partition from {{ last.from }} to {{ last.version }}, started by {{ last.by }}
        <app-ago [at]="last.since" [now]="now()" />
      </p>
      @if (last.state === 'failed') {
        <p class="reason">
          The dispatcher has version {{ own() || 'unknown' }}.
          {{ last.reason ? 'Why the update failed: ' + last.reason : 'The update failed.' }}
        </p>
      }
    }
    <p class="goes-on" role="status">{{ goesOn() }}</p>
    @if (update().auto_refused; as why) {
      <p class="auto-refused muted">partition does not update itself: {{ why }}.</p>
    }
    @if (admin()) {
      @if (offered()) {
        <button hx-button class="start" type="button" [disabled]="pending()" (click)="ask()">
          Update partition to {{ newest() }}
        </button>
      } @else if (update().refused && update().refused !== update().auto_refused) {
        <p class="refused muted">The web app cannot update partition: {{ update().refused }}.</p>
      }
      @if (command(); as command) {
        <p>Run this on <code>server</code>:</p>
        <div class="command">
          <code>{{ command }}</code>
          <button hx-button variant="outlined" severity="secondary" type="button" (click)="copy(command)">
            {{ copied() === command ? 'Copied' : 'Copy the command' }}
          </button>
        </div>
      }
    }
    <p #answer class="answer" role="status" tabindex="-1">{{ message() }}</p>
    <hx-dialog
      [(visible)]="open"
      [header]="'Update partition to ' + asked() + '?'"
      [closable]="false"
      size="sm"
    >
      <p>
        The dispatcher goes from version {{ own() }} to {{ asked() }}, and then the workers that
        follow it. The database is backed up before it is changed.
        <a [href]="notes()" target="_blank" rel="noopener noreferrer">
          Release notes of {{ asked() }}
        </a>
      </p>
      <p>
        The web app is away for a moment and comes back by itself. Running sessions go on. When the
        new version does not come up, {{ own() }} is put back, unless it cannot run on the changed
        database.
      </p>
      <div hxDialogFooter>
        <button hx-button variant="text" severity="secondary" type="button" (click)="open.set(false)">
          Cancel
        </button>
        <button hx-button type="button" [disabled]="!offered()" (click)="confirm()">
          Start the update
        </button>
      </div>
    </hx-dialog>
  `,
})
export class PartitionUpdate {
  private readonly api = inject(Api);
  private readonly follower = inject(Follower);
  private readonly me = inject(Me);
  private readonly store = inject(StateStore);
  private readonly answer = viewChild.required<ElementRef<HTMLElement>>('answer');

  protected readonly tags = partitionTags;
  readonly update = input.required<ReadPartitionUpdate>();
  /** The version of the dispatcher. */
  readonly own = input.required<string>();
  readonly newest = input.required<string>();
  readonly now = input.required<number>();

  protected readonly open = signal(false);
  protected readonly pending = signal(false);
  protected readonly message = signal('');
  protected readonly copied = signal('');
  /** The version the dialog names, which is the one that is sent. */
  protected readonly asked = signal('');
  /** The command a refusal named. */
  private readonly instead = signal('');

  protected readonly admin = computed(() => isAdmin(this.me.me()));
  protected readonly offered = computed(() => this.update().offered && this.admin());
  protected readonly command = computed(() => this.update().command || this.instead());
  protected readonly notes = computed(
    () => `https://github.com/GravionLabs/partition/releases/tag/v${this.asked()}`,
  );

  protected readonly goesOn = computed(() => {
    const last = this.update().last;
    if (last?.state !== 'goes_on') {
      return '';
    }
    if (this.store.connection() !== 'live') {
      return (
        'The dispatcher is away, and the update goes on without it. This page asks again by ' +
        'itself and then shows the new version, or why the update failed.'
      );
    }
    return this.own() === last.version
      ? 'The dispatcher has the version. The workers that follow it are asked next.'
      : 'The release is checked and installed. The web app is away for a moment then.';
  });

  protected ask(): void {
    this.message.set('');
    this.instead.set('');
    this.asked.set(this.newest());
    this.open.set(true);
  }

  protected async confirm(): Promise<void> {
    if (this.pending()) {
      return;
    }
    this.pending.set(true);
    this.open.set(false);
    const request = new AbortController();
    const unanswered = setTimeout(() => request.abort(), startWithin);
    try {
      const response = await this.api.post(
        '/v1/update-partition',
        { version: this.asked() },
        request.signal,
      );
      this.say(response.ok ? `You started the update to ${this.asked()}.` : await this.refusal(response));
    } catch (error) {
      if (error instanceof TokenNotRenewed) {
        this.say('Your sign-in could not be renewed. Nothing was started; try again.');
      } else if (!(error instanceof SessionEnded)) {
        this.say(`No answer came, so ${unknownOutcome}`);
      }
    } finally {
      clearTimeout(unanswered);
      this.pending.set(false);
      void this.follower.reread();
    }
  }

  protected copy(command: string): void {
    // A browser may offer no clipboard or refuse: the command stays there to select.
    void navigator.clipboard?.writeText(command).then(
      () => this.copied.set(command),
      () => this.copied.set(''),
    );
  }

  private say(message: string): void {
    this.message.set(message);
    // The button may be gone; the focus goes to what was answered.
    this.answer().nativeElement.focus();
  }

  private async refusal(response: Response): Promise<string> {
    const body = (await response.json().catch(() => ({}))) as {
      error?: string;
      message?: string;
      command?: string;
    };
    if (response.status === 403) {
      // The roles may have changed.
      this.me.forget();
    }
    this.instead.set(body.command ?? '');
    if (body.error && Object.hasOwn(partitionRefusals, body.error)) {
      return partitionRefusals[body.error] + (body.message ? ` The reason: ${body.message.replace(/\.$/, '')}.` : '');
    }
    if (response.status >= 500) {
      return `The dispatcher failed, so ${unknownOutcome}`;
    }
    return `The dispatcher refused the change (status ${response.status}).`;
  }
}
