import {
  ChangeDetectionStrategy,
  Component,
  computed,
  inject,
  input,
  signal,
} from '@angular/core';
import { HxStatusItem } from '@gravionlabs/helix-app';
import { HxButton, HxPopover } from '@gravionlabs/helix-ui';
import { Api, SessionEnded, TokenNotRenewed } from './data/api';
import { Follower } from './data/follower';
import { isAdmin, Me } from './data/me';
import type { CheckUpdateResponse, ReadVersions } from './data/read-instance';
import { injectNow } from './room/page';
import { PartitionUpdate } from './room/partition-update';
import { checkRefusals } from './room/update-rules';

/** A check without an answer after this long is taken as lost. */
const checkWithin = 60_000;

/**
 * The newer release of partition in the status bar, and behind it the versions and the update of
 * partition (docs/web-app-control-room.md). An admin has **Check for updates** there, also without a
 * newer release; others see nothing without one.
 *
 * The content of the popover lives as long as this component and not as long as the open popover:
 * a click in the dialog of the update closes the popover, and the dialog and its start stay.
 */
@Component({
  selector: 'app-version-status',
  imports: [HxButton, HxPopover, HxStatusItem, PartitionUpdate],
  changeDetection: ChangeDetectionStrategy.OnPush,
  styles: `
    :host {
      display: contents;
    }
    .newer,
    .check {
      white-space: nowrap;
    }
    .panel {
      width: 24rem;
      max-width: calc(100vw - 4rem);
      padding: var(--h-space-3);
      overflow-wrap: anywhere;
    }
    .panel p {
      margin: var(--h-space-1) 0;
      font-size: var(--h-font-size-sm);
    }
    /* A narrow window has room for the version or the icon alone. */
    @media (width < 600px) {
      .rest {
        display: none;
      }
    }
  `,
  template: `
    @if (shown()) {
      <hx-status-item>
        <button
          hx-button
          variant="text"
          severity="secondary"
          size="small"
          type="button"
          [class]="newer() ? 'newer' : 'check'"
          aria-haspopup="dialog"
          [attr.aria-expanded]="popover.open()"
          [attr.aria-label]="newer() ? newer() + ' available' : 'Check for updates'"
          (click)="toggle(popover.open()); popover.toggle($event)"
        >
          @if (newer(); as newer) {
            <i class="pi pi-arrow-circle-up" aria-hidden="true"></i>&nbsp;{{ newer
            }}<span class="rest">&nbsp;available</span>
          } @else {
            <i class="pi pi-refresh" aria-hidden="true"></i
            ><span class="rest">&nbsp;Check for updates</span>
          }
        </button>
      </hx-status-item>
      <hx-popover #popover ariaLabel="Update of partition">
        <div class="panel">
          <p class="own">The dispatcher has version {{ own() || 'unknown' }}.</p>
          @if (newer(); as newer) {
            <p class="newest">Release {{ newer }} of partition is newer.</p>
            @if (state()?.partition_update; as update) {
              <app-partition-update [update]="update" [own]="own()" [newest]="newer" [now]="now()" />
            }
          }
          <p class="found" role="status">{{ found() }}</p>
          @if (admin() && newer()) {
            <button
              hx-button
              class="again"
              variant="outlined"
              severity="secondary"
              size="small"
              type="button"
              [disabled]="pending()"
              (click)="check()"
            >
              Check for updates
            </button>
          }
        </div>
      </hx-popover>
    }
  `,
})
export class VersionStatus {
  protected readonly me = inject(Me);
  private readonly api = inject(Api);
  private readonly follower = inject(Follower);
  protected readonly now = injectNow();

  readonly state = input.required<ReadVersions | null>();

  protected readonly own = computed(() => this.state()?.dispatcher_version ?? '');
  /** The version of the newer release; empty without one. */
  protected readonly newer = computed(() => {
    const newest = this.state()?.newest_release;
    return newest?.newer ? newest.version! : '';
  });
  protected readonly admin = computed(() => isAdmin(this.me.me()));
  protected readonly pending = signal(false);
  /** What the last check found, or why there was none. */
  protected readonly found = signal('');
  // What was found stays shown even when a refusal says that the person is no admin any more.
  protected readonly shown = computed(() => !!(this.newer() || this.admin() || this.found()));

  /** A click on the button in the status bar: without a newer release, opening it is a check. */
  protected toggle(open: boolean): void {
    this.me.read();
    if (open) {
      return;
    }
    if (!this.pending()) {
      this.found.set('');
    }
    if (!this.newer()) {
      void this.check();
    }
  }

  protected async check(): Promise<void> {
    if (this.pending() || !this.admin()) {
      return;
    }
    this.pending.set(true);
    this.found.set('Checking for updates…');
    const request = new AbortController();
    const unanswered = setTimeout(() => request.abort(), checkWithin);
    try {
      const response = await this.api.post('/v1/check-update', {}, request.signal);
      this.found.set(response.ok ? await this.answer(response) : await this.refusal(response));
    } catch (error) {
      if (error instanceof TokenNotRenewed) {
        this.found.set('Your sign-in could not be renewed. Nothing was checked; try again.');
      } else if (!(error instanceof SessionEnded)) {
        this.found.set('No answer came, so it is not known whether there is a newer release.');
      }
    } finally {
      clearTimeout(unanswered);
      this.pending.set(false);
      // The update of partition is offered by what the state says.
      void this.follower.reread();
    }
  }

  private async answer(response: Response): Promise<string> {
    const { newest_release: newest } = (await response.json()) as CheckUpdateResponse;
    if (newest.unread) {
      return 'The newest release could not be read from GitHub. Try again in a minute.';
    }
    return newest.newer
      ? `Found release ${newest.version}, which is newer.`
      : 'No release of partition is newer than the dispatcher.';
  }

  private async refusal(response: Response): Promise<string> {
    const body = (await response.json().catch(() => ({}))) as { error?: string };
    if (response.status === 403) {
      // The roles may have changed.
      this.me.forget();
    }
    if (body.error && Object.hasOwn(checkRefusals, body.error)) {
      return checkRefusals[body.error];
    }
    return `The dispatcher refused the change (status ${response.status}).`;
  }
}
