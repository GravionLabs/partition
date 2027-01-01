import { ChangeDetectionStrategy, Component, computed, inject, input } from '@angular/core';
import { HxStatusItem } from '@gravionlabs/helix-app';
import { HxButton, HxPopover } from '@gravionlabs/helix-ui';
import { Me } from './data/me';
import type { ReadVersions } from './data/read-instance';
import { injectNow } from './room/page';
import { PartitionUpdate } from './room/partition-update';

/**
 * The newer release of partition in the status bar, and behind it the versions and the update of
 * partition (docs/web-app-control-room.md). Without a newer release it shows nothing.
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
    .newer {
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
    /* A narrow window has room for the version alone. */
    @media (width < 600px) {
      .rest {
        display: none;
      }
    }
  `,
  template: `
    @if (newer(); as newer) {
      <hx-status-item>
        <button
          hx-button
          variant="text"
          severity="secondary"
          size="small"
          type="button"
          class="newer"
          aria-haspopup="dialog"
          [attr.aria-expanded]="popover.open()"
          [attr.aria-label]="newer + ' available'"
          (click)="me.read(); popover.toggle($event)"
        >
          <i class="pi pi-arrow-circle-up" aria-hidden="true"></i>&nbsp;{{ newer
          }}<span class="rest">&nbsp;available</span>
        </button>
      </hx-status-item>
      <hx-popover #popover ariaLabel="Update of partition">
        <div class="panel">
          <p class="own">The dispatcher has version {{ own() || 'unknown' }}.</p>
          <p class="newest">Release {{ newer }} of partition is newer.</p>
          @if (state()?.partition_update; as update) {
            <app-partition-update [update]="update" [own]="own()" [newest]="newer" [now]="now()" />
          }
        </div>
      </hx-popover>
    }
  `,
})
export class VersionStatus {
  protected readonly me = inject(Me);
  protected readonly now = injectNow();

  readonly state = input.required<ReadVersions | null>();

  protected readonly own = computed(() => this.state()?.dispatcher_version ?? '');
  /** The version of the newer release; empty without one. */
  protected readonly newer = computed(() => {
    const newest = this.state()?.newest_release;
    return newest?.newer ? newest.version : '';
  });
}
