import {
  ChangeDetectionStrategy,
  Component,
  computed,
  inject,
  input,
} from '@angular/core';
import { DOCUMENT } from '@angular/common';
import { RouterLink } from '@angular/router';
import { HxTag } from '@gravionlabs/helix-ui';
import { StateStore } from '../data/state.store';
import { injectNow } from '../room/page';
import { judgments, nowWords, statusOf } from './status';
import type { TargetCard } from './targets';

/** Whether something is wrong now: a judgment, its reasons with the way to each, and what runs. */
@Component({
  selector: 'app-status-section',
  imports: [HxTag, RouterLink],
  changeDetection: ChangeDetectionStrategy.OnPush,
  styles: `
    :host {
      display: block;
      min-width: 0;
      margin-bottom: var(--h-space-4);
      overflow-wrap: anywhere;
    }
    h2 {
      margin-top: 0;
      font-size: var(--h-font-size-lg);
    }
    h2 span {
      margin-left: var(--h-space-2);
      font-size: var(--h-font-size-sm);
      font-weight: 400;
      color: var(--h-text-muted-color);
    }
    p,
    ul {
      margin: var(--h-space-2) 0 0;
    }
    /* The reasons stand beside each other where there is room, so that the figures stay high. */
    ul {
      display: flex;
      flex-wrap: wrap;
      gap: var(--h-space-1) var(--h-space-6);
      padding-left: var(--h-space-4);
    }
    a {
      color: var(--h-primary-color);
      text-decoration: underline;
    }
  `,
  template: `
    <h2 id="status">Status <span>of now; the period changes only the targets</span></h2>
    <!-- Only the judgment is in the live region: a time that moves is not read out again. -->
    <div role="status">
      <hx-tag [severity]="tag().severity" [icon]="tag().icon" [value]="tag().value" />
    </div>
    @if (status().reasons.length) {
      <ul aria-label="Reasons">
        @for (reason of status().reasons; track reason.id) {
          <li>
            @if (reason.route) {
              <a [routerLink]="reason.route" queryParamsHandling="preserve">{{ reason.text }}</a>
            } @else if (reason.href) {
              <a [href]="reason.href" target="_blank" rel="noopener noreferrer">{{ reason.text }}</a>
            } @else if (reason.target) {
              <a
                routerLink="."
                queryParamsHandling="preserve"
                [fragment]="reason.target"
                (click)="show(reason.target)"
                >{{ reason.text }}</a
              >
            } @else {
              <a routerLink="/" [queryParams]="roomParams()" queryParamsHandling="replace">{{ reason.text }}</a>
            }
          </li>
        }
      </ul>
    }
    @if (note(); as note) {
      <p class="judged">{{ note }}</p>
    }
    @if (line(); as line) {
      <p class="now">{{ line }}</p>
    }
  `,
})
export class StatusSection {
  /** The repository filter of the page. */
  readonly repo = input.required<string>();
  /** The targets of the report; null while it is not read. */
  readonly targets = input.required<TargetCard[] | null>();
  readonly reportFailed = input.required<boolean>();
  private readonly store = inject(StateStore);
  private readonly time = injectNow();
  private readonly document = inject(DOCUMENT);

  protected readonly status = computed(() =>
    statusOf({
      state: this.store.state(),
      connection: this.store.connection(),
      stale: this.store.stale(),
      repo: this.repo(),
      time: this.time(),
      targets: this.targets(),
      reportFailed: this.reportFailed(),
    }),
  );
  protected readonly tag = computed(() => judgments[this.status().judgment]);
  protected readonly roomParams = computed(() => (this.repo() ? { repo: this.repo() } : {}));
  /** What could not be read, and that no target is set; without a reason it says so too. */
  protected readonly note = computed(() => {
    const { reasons, unread } = this.status();
    const targets = this.targets();
    const words = [...unread];
    if (targets && !targets.length) {
      words.push('No target is set: only what waits now is judged.');
    } else if (!reasons.length && !unread.length) {
      words.push('Nothing waits for a person, and no target is missed.');
    }
    return words.join(' ');
  });
  protected readonly line = computed(() => {
    const { now } = this.status();
    return now && nowWords(now, this.time());
  });

  /** Brings the card of a target into view and gives it the focus. */
  protected show(id: string): void {
    const card = this.document.getElementById(id);
    card?.scrollIntoView?.({ block: 'center' });
    card?.focus({ preventScroll: true });
  }
}
