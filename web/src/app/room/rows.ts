import { ChangeDetectionStrategy, Component, inject, input, output } from '@angular/core';
import { NgTemplateOutlet } from '@angular/common';
import { RouterLink } from '@angular/router';
import { HxButton, HxEmptyState, HxList, HxListRow, HxTag } from '@gravionlabs/helix-ui';
import { Me } from '../data/me';
import { HandoverHelp } from '../handover-help';
import type { ReadItem, ReadTask } from '../data/read';
import { mayDismiss } from '../tasks/dismiss';
import { mayGiveBack } from '../item/give-back';
import { PriorityChoice } from '../item/priority';
import { Ago } from './ago';
import { handoverAction } from './handover-action';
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
  imports: [Ago, HandoverHelp, HxButton, HxEmptyState, HxList, HxListRow, HxTag, More, NgTemplateOutlet, PriorityChoice, PriorityMark, Prose, RouterLink, WaitsFor],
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
    li {
      border-top: 1px solid var(--h-content-border-color);
    }
    /* The number, what the row says and its age, side by side and from the top. */
    a.hx-list-row {
      display: grid;
      grid-template-columns: 4rem minmax(0, 1fr) auto;
      align-items: start;
      gap: 0.125rem 0.75rem;
      --h-list-row-padding-y: var(--h-space-3);
      overflow-wrap: anywhere;
    }
    /* A title wraps and is not cut off. */
    .hx-list-row-label {
      white-space: normal;
    }
    /* On the background of a hovered row the muted color loses contrast. */
    a.hx-list-row:hover :is(.line, app-ago) {
      color: inherit;
    }
    a.poimen {
      display: inline-block;
      margin-left: 5.5rem;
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
    /* The step and the priority in one line; the mark wraps below the tag when both do not fit. */
    .tags {
      display: flex;
      flex-wrap: wrap;
      align-items: center;
      gap: var(--h-space-1) var(--h-space-2);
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
      margin-left: 5.5rem;
      padding-bottom: 0.5rem;
    }
    app-handover-help {
      margin-left: 5.5rem;
    }
    .action,
    .give-back,
    .dismiss {
      margin-left: 5.5rem;
      padding-bottom: 0.75rem;
    }
    app-priority {
      margin-left: 5.5rem;
      padding-bottom: 0.5rem;
    }
    .waits {
      display: block;
      margin-left: 5.5rem;
      padding-bottom: 0.5rem;
      font-size: 0.875rem;
      color: var(--h-text-muted-color);
    }
    @container (width < 30rem) {
      a.hx-list-row {
        grid-template-columns: 3.25rem minmax(0, 1fr);
      }
      a.hx-list-row app-ago {
        grid-column: 2;
        margin-inline-start: 0;
      }
      a.poimen,
      app-more,
      app-handover-help,
      .action,
      .give-back,
      .dismiss,
      app-priority,
      .waits {
        margin-left: 4.75rem;
      }
    }
  `,
  template: `
    <ng-template #content let-row="row">
      <span class="number hx-list-row-icon">{{ row.number ? '#' + row.number : '' }}</span>
      <span class="hx-list-row-label">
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
        @if (row.step || row.priority) {
          <span class="tags">
            @if (row.step; as step) {
              <hx-tag class="step" severity="secondary" [icon]="step.icon" [value]="step.value" />
            }
            @if (row.priority) {
              <app-priority-mark [priority]="row.priority" [raisedBy]="row.raisedBy" />
            }
          </span>
        }
      </span>
      @if (row.since) {
        <app-ago class="hx-list-row-meta" [at]="row.since" [now]="now()" />
      }
    </ng-template>
    @if (rows().length) {
      <hx-list [attr.aria-label]="label()">
        <ul>
          @for (row of rows(); track row.id) {
            <li>
              @if (row.route; as route) {
                <a hx-list-row [routerLink]="route" queryParamsHandling="preserve" [attr.data-key]="row.key">
                  <ng-container [ngTemplateOutlet]="content" [ngTemplateOutletContext]="{ row }" />
                </a>
              } @else {
                <a
                  hx-list-row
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
              @let step = row.handedOver ? action(row.handedOver) : undefined;
              @if (step?.kind === 'link') {
                <div class="action">
                  <a
                    hx-button
                    size="small"
                    [href]="step.href"
                    target="_blank"
                    rel="noopener noreferrer"
                    [attr.aria-label]="step.name"
                    [attr.data-key]="row.key + ' action'"
                    >{{ step.label }}</a
                  >
                </div>
              } @else if (step?.kind === 'entry') {
                <div class="action">
                  <a
                    hx-button
                    size="small"
                    [routerLink]="step.route"
                    [fragment]="step.fragment"
                    queryParamsHandling="preserve"
                    [attr.aria-label]="step.name"
                    [attr.data-key]="row.key + ' action'"
                    >{{ step.label }}</a
                  >
                </div>
              } @else if (step?.kind === 'poimen') {
                <div class="action">
                  <a
                    hx-button
                    size="small"
                    [href]="row.poimen"
                    [attr.aria-label]="'Open in poimen: ' + row.repo + ' #' + row.number"
                    [attr.data-key]="row.key + ' poimen'"
                    >Open in poimen</a
                  >
                </div>
              }
              @if (row.handedOver) {
                <app-handover-help
                  [code]="row.handedOver.handover_code"
                  [label]="'What can I do? ' + row.repo + ' #' + row.number"
                  [attr.data-key]="row.key + ' guide'"
                />
              }
              @if (row.poimen && step?.kind !== 'poimen') {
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
                    [severity]="step?.kind === 'give_back' ? 'primary' : 'secondary'"
                    size="small"
                    type="button"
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
                    severity="secondary"
                    size="small"
                    type="button"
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
      </hx-list>
    } @else {
      <hx-empty-state
        size="small"
        icon="pi pi-inbox"
        [headingLevel]="3"
        [title]="empty()"
      />
    }
  `,
})
export class Rows {
  readonly rows = input.required<Row[]>();
  /** Names the list for a screen reader. */
  readonly label = input.required<string>();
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

  /** The step that solves the handover of a row, from the table the page of the item reads. */
  protected action(item: ReadItem) {
    return handoverAction(item, this.me);
  }
}
