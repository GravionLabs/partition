import {
  booleanAttribute,
  ChangeDetectionStrategy,
  Component,
  inject,
  input,
  output,
} from '@angular/core';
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
import { treeStyles } from './rows-tree';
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
  host: {
    '[class.lines]': 'lines()',
    '[class.solving]': 'solving()',
    '[class.repos]': 'repos()',
  },
  styles: [`
    :host {
      display: block;
    }
    ul {
      list-style: none;
      margin: 0;
      padding: 0;
    }
    /*
     * The columns are those of the list item: the link takes them over, and what is no part of
     * the link stands in them. Narrow, an entry is a block of the title and what follows it.
     */
    li {
      display: grid;
      grid-template-columns:
        [c-number] 3.25rem [c-title] minmax(0, 1fr)
        [c-age] auto [c-end] 2rem;
      column-gap: var(--h-space-3);
      align-items: start;
      border-top: 1px solid var(--h-content-border-color);
    }
    a.hx-list-row {
      grid-column: 1 / -1;
      grid-row: 1;
      display: grid;
      grid-template-columns: subgrid;
      align-items: start;
      row-gap: 0.125rem;
      --h-list-row-padding-y: var(--h-space-3);
      --h-list-row-padding-x: 0px;
      overflow-wrap: anywhere;
    }
    .number {
      grid-column: c-number;
      color: var(--h-primary-color);
      font-weight: 600;
      font-variant-numeric: tabular-nums;
    }
    .main {
      grid-column: c-title;
      min-width: 0;
      white-space: normal;
    }
    .facts {
      grid-column: c-title / -1;
      display: flex;
      flex-wrap: wrap;
      align-items: center;
      gap: var(--h-space-1) var(--h-space-2);
    }
    app-ago {
      grid-column: c-age;
      grid-row: 1;
      font-size: 0.875rem;
      text-align: end;
      white-space: nowrap;
    }
    /* On the background of a hovered row the muted color loses contrast. */
    a.hx-list-row:hover :is(.line, .repo, app-ago) {
      color: inherit;
    }
    a:focus-visible {
      outline: 2px solid var(--h-primary-color);
      outline-offset: 2px;
    }
    .kind,
    .paused {
      margin-right: 0.5rem;
    }
    app-priority-mark {
      display: inline-block;
      margin-left: 0.5rem;
    }
    .line,
    .repo,
    app-ago {
      color: var(--h-text-muted-color);
    }
    .line,
    .repo {
      font-size: 0.875rem;
      min-width: 0;
    }
    .main .line {
      display: block;
    }
    /* The owner is cut off first; the name after its slash stays whole where there is room. */
    .repo {
      display: flex;
      min-width: 0;
    }
    .repo .owner {
      flex: 0 1 auto;
      min-width: 0;
      overflow: hidden;
      text-overflow: ellipsis;
    }
    .repo .name {
      flex: none;
    }
    /* Whatever is beside or below the link lies above it. */
    .waits,
    .solve,
    .extras,
    app-priority {
      position: relative;
      z-index: 1;
    }
    .waits,
    .solve,
    .extras {
      grid-column: c-title / -1;
      font-size: 0.875rem;
      padding-bottom: var(--h-space-3);
    }
    .waits {
      color: var(--h-text-muted-color);
    }
    .extras {
      display: flex;
      flex-wrap: wrap;
      align-items: center;
      gap: var(--h-space-1) var(--h-space-3);
    }
    .extras:empty {
      display: none;
    }
    .extras app-more:has(details[open]) {
      flex-basis: 100%;
    }
    a.poimen {
      color: var(--h-primary-color);
      text-decoration: underline;
    }
    @container (width >= 40rem) {
      /* One line each: fixed or shared widths, so the columns of both lists are aligned. */
      :host(.lines) li {
        grid-template-columns:
          [c-number] 3rem [c-title] minmax(0, 3fr)
          [c-tag] 7.5rem [c-line] minmax(0, 2fr) [c-age] 4.75rem [c-end] 2rem;
        column-gap: var(--h-space-2);
        align-items: center;
      }
      :host(.lines.repos) li {
        grid-template-columns:
          [c-number] 3rem [c-title] minmax(0, 3fr) [c-repo] minmax(8.5rem, 2fr)
          [c-tag] 7.5rem [c-line] minmax(0, 2fr) [c-age] 4.75rem [c-end] 2rem;
      }
      :host(.lines) a.hx-list-row {
        align-items: center;
      }
      :host(.lines) .facts {
        display: contents;
      }
      :host(.lines) .main {
        display: flex;
        align-items: center;
      }
      :host(.lines) .main > * {
        flex: none;
      }
      :host(.lines) .main strong {
        flex: 0 1 auto;
        min-width: 0;
      }
      :host(.lines) :is(strong, .repo, .line, .waits) {
        min-width: 0;
        overflow: hidden;
        white-space: nowrap;
        text-overflow: ellipsis;
      }
      /* The keyboard reads what is cut off in the row it is on; the pointer by its title. */
      :host(.lines) a:focus-visible :is(strong, .repo, .line) {
        white-space: normal;
      }
      /* Its links are reached one by one, and their outline is not to be cut off. */
      :host(.lines) li:has(a:focus-visible) .waits {
        overflow: visible;
        white-space: normal;
      }
      :host(.lines) .repo {
        grid-column: c-repo;
        grid-row: 1;
      }
      :host(.lines) .step {
        grid-column: c-tag;
        grid-row: 1;
        justify-self: start;
      }
      :host(.lines) .line {
        grid-column: c-line;
        grid-row: 1;
      }
      :host(.lines) .waits {
        grid-column: c-line;
        grid-row: 1;
        align-self: center;
        padding-bottom: 0;
      }
      /* The list is the grid, so that its rows share the width of the buttons. */
      :host(.solving) ul {
        display: grid;
        grid-template-columns:
          [c-number] 3rem [c-title] minmax(0, 1fr)
          [c-kind] 7.5rem [c-age] 4.75rem [c-end] auto;
        column-gap: var(--h-space-2);
      }
      :host(.solving.repos) ul {
        grid-template-columns:
          [c-number] 3rem [c-title] minmax(0, 1fr) [c-repo] minmax(8.5rem, 1fr)
          [c-kind] 7.5rem [c-age] 4.75rem [c-end] auto;
      }
      :host(.solving) li {
        grid-column: 1 / -1;
        grid-template-columns: subgrid;
      }
      :host(.solving) a.hx-list-row {
        grid-column: 1 / c-end;
        align-items: center;
      }
      :host(.solving) .facts {
        display: contents;
      }
      :host(.solving) .repo {
        grid-column: c-repo;
        grid-row: 1;
      }
      :host(.solving) .kind {
        grid-column: c-kind;
        grid-row: 1;
        justify-self: start;
      }
      :host(.solving) .solve {
        grid-column: c-end;
        grid-row: 1;
        align-self: center;
        justify-self: end;
        padding-bottom: 0;
      }
    }
  `, treeStyles],
  template: `
    <ng-template #content let-row="row">
      <span class="number hx-list-row-icon">@if (row.depth) {<span aria-hidden="true">└ </span>}{{ row.number ? '#' + row.number : '' }}</span>
      <span class="main hx-list-row-label">
        @if (row.paused) {
          <hx-tag class="paused" severity="warn" icon="pi pi-pause" value="Paused" />
        }
        <strong [title]="row.title">{{ row.title || 'No title' }}</strong>
        @if (row.under) {
          <span class="told">Waits for {{ row.under }}.</span>
        }
        @if (row.priority) {
          <app-priority-mark [priority]="row.priority" [raisedBy]="row.raisedBy" />
        }
        @if (!lines()) {
          <span class="line"><app-prose [text]="row.line" /></span>
        }
      </span>
      <span class="facts">
        @if (repos() && row.repo) {
          <span class="repo" [title]="row.repo"><span class="owner">{{ owner(row.repo) }}</span><span class="name">{{ name(row.repo) }}</span></span>
        }
        @if (row.tag) {
          <hx-tag class="kind" severity="secondary" [value]="row.tag" />
        }
        @if (row.step; as step) {
          <hx-tag class="step" severity="secondary" [icon]="step.icon" [value]="step.value" />
        }
        @if (lines()) {
          <span class="line" [title]="row.line">
            @if (row.place) {
              Place {{ row.place }} ·
            }
            <app-prose [text]="row.line" />
          </span>
        }
      </span>
      @if (row.since) {
        <app-ago class="hx-list-row-meta" [at]="row.since" [now]="now()" />
      }
    </ng-template>
    <ng-template #giveBackButton let-row="row" let-step="step">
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
    </ng-template>
    @if (rows().length) {
      <hx-list [attr.aria-label]="label()">
        <ul>
          @for (row of rows(); track row.id) {
            <li
              [class.nested]="row.depth"
              [style.--depth]="row.depth || null"
              [attr.aria-level]="row.depth === undefined ? null : row.depth + 1"
            >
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
              @if (row.blockers?.length) {
                <app-waits-for
                  class="waits"
                  lead="also waits for"
                  [repo]="row.repo"
                  [blockers]="row.blockers!"
                />
              }
              @let step = row.handedOver ? action(row.handedOver) : undefined;
              @let back = row.handedOver && mayGiveBack(row.handedOver, me);
              <!-- The button that solves the row stands in its line; what else it offers, below. -->
              @if (step?.kind === 'link') {
                <div class="action solve">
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
                <div class="action solve">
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
                <div class="action solve">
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
              @if (back && (!step || step.kind === 'give_back')) {
                <div class="give-back solve" [attr.data-key]="row.key + ' give-back'">
                  <ng-container [ngTemplateOutlet]="giveBackButton" [ngTemplateOutletContext]="{ row, step }" />
                </div>
              }
              @if (row.failedTask && mayDismiss(row.failedTask, me)) {
                <div class="dismiss solve" [attr.data-key]="row.key + ' dismiss'">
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
              @if (row.detail || row.handedOver || row.poimen) {
                <div class="extras">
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
                  @if (row.poimen && step?.kind !== 'poimen') {
                    <a
                      class="poimen"
                      [href]="row.poimen"
                      [attr.aria-label]="'Open in poimen: ' + row.repo + ' #' + row.number"
                      [attr.data-key]="row.key + ' poimen'"
                      >Open in poimen</a
                    >
                  }
                  @if (back && step && step.kind !== 'give_back') {
                    <div class="give-back" [attr.data-key]="row.key + ' give-back'">
                      <ng-container [ngTemplateOutlet]="giveBackButton" [ngTemplateOutletContext]="{ row, step }" />
                    </div>
                  }
                </div>
              }
              @if (row.change) {
                <app-priority menu [target]="row.change" />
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
  /** Each entry is one line with columns, where there is room: of Running, Next and Blocked. */
  readonly lines = input(false, { transform: booleanAttribute });
  /** The button that solves a row has its column: of "Needs you". */
  readonly solving = input(false, { transform: booleanAttribute });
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

  /** The owner of a repository: what is before its slash. */
  protected owner(repo: string): string {
    const at = repo.indexOf('/');
    return at < 0 ? '' : repo.slice(0, at);
  }

  /** The name of a repository from its slash on, so that owner and name join to the whole. */
  protected name(repo: string): string {
    const at = repo.indexOf('/');
    return at < 0 ? repo : repo.slice(at);
  }

  /** The step that solves the handover of a row, from the table the page of the item reads. */
  protected action(item: ReadItem) {
    return handoverAction(item, this.me);
  }
}
