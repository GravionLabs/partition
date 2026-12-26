import { ChangeDetectionStrategy, Component, inject, input, output } from '@angular/core';
import { NgTemplateOutlet } from '@angular/common';
import { RouterLink } from '@angular/router';
import { HxButton, HxTag } from '@gravionlabs/helix-ui';
import { Me } from '../data/me';
import { HandoverHelp } from '../handover-help';
import type { ReadItem, ReadTask } from '../data/read';
import { mayDismiss } from '../tasks/dismiss';
import { mayGiveBack } from '../item/give-back';
import { PriorityChoice } from '../item/priority';
import { Ago } from './ago';
import { PriorityMark } from './priority-mark';
import { More, Prose } from './reason';
import { WaitsFor } from './waits-for';
import type { Row } from './view';

/**
 * One list; a row is one link, so the whole row opens its page: an item, or what
 * helps with another entry that waits for a person. What has no page in the app
 * opens GitHub.
 */
@Component({
  selector: 'app-rows',
  imports: [Ago, HandoverHelp, HxButton, HxTag, More, NgTemplateOutlet, PriorityChoice, PriorityMark, Prose, RouterLink, WaitsFor],
  changeDetection: ChangeDetectionStrategy.OnPush,
  styles: `
    :host {
      display: block;
    }
    ul {
      list-style: none;
      margin: 0;
      padding: 0;
    }
    a {
      display: grid;
      grid-template-columns: 4rem minmax(0, 1fr) auto;
      gap: 0.125rem 0.75rem;
      padding: 0.75rem 0;
      border-top: 1px solid var(--h-content-border-color);
      color: inherit;
      text-decoration: none;
      overflow-wrap: anywhere;
    }
    a:hover strong {
      text-decoration: underline;
    }
    a.poimen {
      display: inline-block;
      margin-left: 4.75rem;
      padding: 0 0 0.75rem;
      border: 0;
      color: var(--h-primary-color);
      font-size: 0.875rem;
      text-decoration: underline;
    }
    a:focus-visible {
      outline: 2px solid var(--h-primary-color);
      outline-offset: 2px;
    }
    .number {
      color: var(--h-primary-color);
      font-weight: 600;
      font-variant-numeric: tabular-nums;
    }
    .kind,
    .paused {
      margin-right: 0.5rem;
    }
    .line {
      display: block;
      font-size: 0.875rem;
      color: var(--h-text-muted-color);
    }
    app-ago {
      font-size: 0.875rem;
      color: var(--h-text-muted-color);
    }
    app-more {
      margin-left: 4.75rem;
      padding-bottom: 0.5rem;
    }
    app-handover-help {
      margin-left: 4.75rem;
    }
    .give-back,
    .dismiss {
      margin-left: 4.75rem;
      padding-bottom: 0.75rem;
    }
    app-priority {
      margin-left: 4.75rem;
      padding-bottom: 0.5rem;
    }
    .waits {
      display: block;
      margin-left: 4.75rem;
      padding-bottom: 0.5rem;
      font-size: 0.875rem;
      color: var(--h-text-muted-color);
    }
    p {
      margin: 0;
      padding: 0.5rem 0;
      color: var(--h-text-muted-color);
    }
    @container (width < 30rem) {
      a {
        grid-template-columns: 3.25rem minmax(0, 1fr);
      }
      app-ago {
        grid-column: 2;
      }
      a.poimen,
      app-more,
      app-handover-help,
      .give-back,
      .dismiss,
      app-priority,
      .waits {
        margin-left: 4rem;
      }
    }
  `,
  template: `
    <ng-template #content let-row="row">
      <span class="number">{{ row.number ? '#' + row.number : '' }}</span>
      <span>
        @if (row.tag) {
          <hx-tag class="kind" severity="secondary" [value]="row.tag" />
        }
        @if (row.paused) {
          <hx-tag class="paused" severity="warn" icon="pi pi-pause" value="Paused" />
        }
        <strong>{{ row.title || 'No title' }}</strong>
        <span class="line">
          @if (row.place) {
            Place {{ row.place }} ·
          }
          @if (repos() && row.repo) {
            {{ row.repo }}
            @if (row.line) {
              ·
            }
          }
          <app-prose [text]="row.line" />
        </span>
        @if (row.priority) {
          <app-priority-mark [priority]="row.priority" [raisedBy]="row.raisedBy" />
        }
      </span>
      @if (row.since) {
        <app-ago [at]="row.since" [now]="now()" />
      }
    </ng-template>
    @if (rows().length) {
      <ul>
        @for (row of rows(); track row.id) {
          <li>
            @if (row.route; as route) {
              <a [routerLink]="route" queryParamsHandling="preserve" [attr.data-key]="row.key">
                <ng-container [ngTemplateOutlet]="content" [ngTemplateOutletContext]="{ row }" />
              </a>
            } @else {
              <a
                [href]="row.href"
                target="_blank"
                rel="noopener noreferrer"
                [attr.data-key]="row.key"
              >
                <ng-container [ngTemplateOutlet]="content" [ngTemplateOutletContext]="{ row }" />
              </a>
            }
            @if (row.blockers) {
              <app-waits-for class="waits" [repo]="row.repo" [blockers]="row.blockers" />
            }
            @if (row.detail) {
              <app-more
                [text]="row.detail"
                [label]="'more about ' + row.repo + ' #' + row.number"
                [attr.data-key]="row.key + ' more'"
              />
            }
            @if (row.handedOver) {
              <app-handover-help
                [code]="row.handedOver.handover_code"
                [label]="'What can I do? ' + row.repo + ' #' + row.number"
                [attr.data-key]="row.key + ' guide'"
              />
            }
            @if (row.poimen) {
              <a
                class="poimen"
                [href]="row.poimen"
                [attr.aria-label]="'Open in poimen: ' + row.repo + ' #' + row.number"
                [attr.data-key]="row.key + ' poimen'"
                >Open in poimen</a
              >
            }
            @if (row.handedOver && mayGiveBack(row.handedOver, me)) {
              <div class="give-back" [attr.data-key]="row.key + ' give-back'">
                <button
                  hx-button
                  type="button"
                  variant="outlined"
                  size="small"
                  [attr.aria-label]="'Give back to partition: ' + row.repo + ' #' + row.number"
                  [loading]="sending() === row.key"
                  (click)="giveBack.emit(row.handedOver)"
                >
                  Give back to partition
                </button>
              </div>
            }
            @if (row.failedTask && mayDismiss(row.failedTask, me)) {
              <div class="dismiss" [attr.data-key]="row.key + ' dismiss'">
                <button
                  hx-button
                  type="button"
                  variant="outlined"
                  size="small"
                  [attr.aria-label]="'Dismiss task ' + row.failedTask.number + ' of ' + row.repo"
                  [loading]="dismissing() === row.key"
                  (click)="dismiss.emit(row.failedTask)"
                >
                  Dismiss
                </button>
              </div>
            }
            @if (row.change) {
              <app-priority [target]="row.change" />
            }
          </li>
        }
      </ul>
    } @else {
      <p>{{ empty() }}</p>
    }
  `,
})
export class Rows {
  readonly rows = input.required<Row[]>();
  readonly empty = input.required<string>();
  readonly now = input.required<number>();
  /** Whether each row names its repository. */
  readonly repos = input(false);
  /** The key of the item whose give-back is on its way. */
  readonly sending = input('');
  readonly giveBack = output<ReadItem>();
  /** The key of the task whose dismissal is on its way. */
  readonly dismissing = input('');
  readonly dismiss = output<ReadTask>();

  protected readonly me = inject(Me);
  protected readonly mayGiveBack = mayGiveBack;
  protected readonly mayDismiss = mayDismiss;
}
