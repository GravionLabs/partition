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
import { HxButton, HxCard, HxDialog, HxTag } from '@gravionlabs/helix-ui';
import { Api, SessionEnded, TokenNotRenewed } from '../data/api';
import { Follower } from '../data/follower';
import { isAdmin, Me } from '../data/me';
import type { ReadVersions } from '../data/read-instance';
import { Ago } from './ago';
import { PartitionUpdate } from './partition-update';
import { stopLine, updateLine, updateRefusals, updateTags } from './update-rules';

/** A start without an answer after this long is taken as lost. */
const startWithin = 30_000;

const unknownOutcome =
  'it is not known whether the update was started. The state is read anew.';

/**
 * The version of the dispatcher and the update of the workers to it: how the last one goes on, and
 * for an admin the button that starts one (docs/updating.md). WorkerCards, on the same page, reads
 * who the person is.
 */
@Component({
  selector: 'app-update-panel',
  imports: [Ago, HxButton, HxCard, HxDialog, HxTag, PartitionUpdate],
  changeDetection: ChangeDetectionStrategy.OnPush,
  styles: `
    :host {
      display: block;
      margin-bottom: var(--h-space-4);
      overflow-wrap: anywhere;
    }
    p,
    ul {
      margin: var(--h-space-1) 0;
      font-size: var(--h-font-size-sm);
    }
    p:empty {
      margin: 0;
    }
    ul {
      padding-left: var(--h-space-4);
    }
    .muted {
      color: var(--h-text-muted-color);
    }
    button.start {
      margin-top: var(--h-space-2);
    }
  `,
  template: `
    <hx-card title="Version" [headingLevel]="2">
      <p>The dispatcher has version {{ versions().dispatcher_version || 'unknown' }}.</p>
      @if (versions().newest_release; as newest) {
        @if (newest.newer) {
          <p class="newest">Release {{ newest.version }} of partition is newer.</p>
        }
        @if (newest.unread) {
          <p class="newest">
            Whether there is a newer release could not be read
            <app-ago [at]="newest.read_at" [now]="now()" />.
          </p>
        }
      }
      @if (versions().partition_update; as own) {
        <app-partition-update
          [update]="own"
          [own]="versions().dispatcher_version ?? ''"
          [newest]="versions().newest_release?.version ?? ''"
          [now]="now()"
        />
      }
      @if (versions().update; as update) {
        @let tag = tags[update.state];
        <p class="update">
          <hx-tag [severity]="tag.severity" [icon]="tag.icon" [value]="tag.value" />
          Update of the workers to {{ update.version }}, started by {{ update.by }}
          <app-ago [at]="update.since" [now]="now()" />
        </p>
        <p class="line">{{ line(update) }}</p>
        @if (update.before; as before) {
          <p class="before muted">
            The update before, to {{ before.version }}, was started by {{ before.by }}
            <app-ago [at]="before.since" [now]="now()" />. {{ stop(before) }}
          </p>
        }
      }
      @if (versions().workers_update?.refused; as refused) {
        <p class="muted">No update of the workers can be started: {{ refused }}.</p>
      }
      @if (offered()) {
        <button hx-button class="start" type="button" [disabled]="pending()" (click)="ask()">
          Update the workers
        </button>
      }
      <p #answer class="answer" role="status" tabindex="-1">{{ message() }}</p>
    </hx-card>
    <hx-dialog
      [(visible)]="open"
      [header]="'Update the workers to ' + versions().dispatcher_version + '?'"
      [closable]="false"
      size="sm"
    >
      <p>
        The dispatcher asks one worker after the other to go on as its own version. No session ends.
        It stops at the first worker that does not take the version.
      </p>
      <p id="update-asked">These workers will be asked:</p>
      <ul class="asked" aria-labelledby="update-asked">
        @for (w of asked(); track w.user + '/' + w.name) {
          <li>{{ w.user }}/{{ w.name }}</li>
        }
      </ul>
      @if (passed().length) {
        <p id="update-passed">These will not:</p>
        <ul class="passed" aria-labelledby="update-passed">
          @for (w of passed(); track w.user + '/' + w.name) {
            <li>{{ w.user }}/{{ w.name }}: {{ w.reason }}</li>
          }
        </ul>
      }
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
export class UpdatePanel {
  private readonly api = inject(Api);
  private readonly follower = inject(Follower);
  private readonly me = inject(Me);
  private readonly answer = viewChild.required<ElementRef<HTMLElement>>('answer');

  protected readonly tags = updateTags;
  protected readonly line = updateLine;
  protected readonly stop = stopLine;
  readonly versions = input.required<ReadVersions>();
  readonly now = input.required<number>();

  protected readonly open = signal(false);
  protected readonly pending = signal(false);
  protected readonly message = signal('');

  protected readonly offered = computed(
    () => !!this.versions().workers_update?.offered && isAdmin(this.me.me()),
  );
  private readonly lacking = computed(() => this.versions().workers_update?.lacking ?? []);
  protected readonly asked = computed(() => this.lacking().filter((w) => w.asked));
  protected readonly passed = computed(() => this.lacking().filter((w) => !w.asked));

  protected ask(): void {
    this.message.set('');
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
      const response = await this.api.post('/v1/update-workers', {}, request.signal);
      this.say(response.ok ? await this.started(response) : await this.refusal(response));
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

  private say(message: string): void {
    this.message.set(message);
    // The button may be gone; the focus goes to what was answered.
    this.answer().nativeElement.focus();
  }

  private async started(response: Response): Promise<string> {
    const body = (await response.json()) as { wanted_version: string; changed: boolean };
    return body.changed
      ? `The update to ${body.wanted_version} is started.`
      : `The update to ${body.wanted_version} goes on already.`;
  }

  private async refusal(response: Response): Promise<string> {
    const body = (await response.json().catch(() => ({}))) as { error?: string; message?: string };
    if (response.status === 403) {
      // The roles may have changed.
      this.me.forget();
    }
    if (body.error && Object.hasOwn(updateRefusals, body.error)) {
      const why = body.error === 'release_withdrawn' && body.message;
      return updateRefusals[body.error] + (why ? ` The reason: ${why}` : '');
    }
    if (response.status >= 500) {
      return `The dispatcher failed, so ${unknownOutcome}`;
    }
    return `The dispatcher refused the change (status ${response.status}).`;
  }
}
