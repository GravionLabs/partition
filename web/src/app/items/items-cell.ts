import { NgTemplateOutlet } from '@angular/common';
import { ChangeDetectionStrategy, Component, signal } from '@angular/core';
import { RouterLink } from '@angular/router';
import type { ICellRendererAngularComp } from 'ag-grid-angular';
import type { ICellRendererParams } from 'ag-grid-community';
import { number } from '../room/format';
import { PriorityMark } from '../room/priority-mark';
import { itemPage } from '../room/view';
import { type SortField, sortFields } from './choice';
import { headers } from './items-view';
import type { ItemEntry } from './list';

/** The column of a narrow window, which holds the whole item. */
export const blockColumn = 'item';

/** One value of an item, or, in the column of a narrow window, all of them with their names. */
@Component({
  selector: 'app-items-cell',
  // The grid would take Tab for itself: the page has the order of its own elements.
  host: {
    '(keydown.tab)': '$event.stopPropagation()',
    '(keydown.shift.tab)': '$event.stopPropagation()',
  },
  imports: [NgTemplateOutlet, PriorityMark, RouterLink],
  changeDetection: ChangeDetectionStrategy.OnPush,
  styles: `
    :host {
      display: block;
      min-width: 0;
      padding-block: var(--h-space-1);
      line-height: 1.5;
      overflow-wrap: anywhere;
      white-space: normal;
    }
    .number {
      font-weight: 600;
      font-variant-numeric: tabular-nums;
    }
    a {
      color: var(--h-primary-color);
    }
    a.title {
      color: inherit;
      text-decoration: underline;
    }
    .note {
      display: block;
      color: var(--h-text-muted-color);
      font-size: var(--h-font-size-sm);
    }
    .label {
      margin-inline-end: var(--h-space-2);
      color: var(--h-text-muted-color);
    }
  `,
  template: `
    @if (row(); as row) {
      @if (field() === block) {
        @for (field of fields; track field) {
          <div>
            @if (field !== 'number' && field !== 'title') {
              <span class="label">{{ names[field] }}</span>
            }
            <ng-container *ngTemplateOutlet="value; context: { $implicit: field }" />
          </div>
        }
      } @else {
        <ng-container *ngTemplateOutlet="value; context: { $implicit: field() }" />
      }
      <ng-template #value let-field>
        @switch (field) {
          @case ('number') {
            <span class="number" [attr.data-item]="row.key">#{{ row.number }}</span>
          }
          @case ('title') {
            <a class="title" [routerLink]="page(row)" queryParamsHandling="preserve">{{
              row.title || 'No title'
            }}</a>
          }
          @case ('repo') {
            {{ row.repo }}
          }
          @case ('user') {
            {{ row.user }}
          }
          @case ('step') {
            {{ row.step }}
            @if (row.note) {
              <span class="note">{{ row.note }}</span>
            }
          }
          @case ('level') {
            @if (row.priority === 'normal') {
              Normal
            } @else {
              <app-priority-mark [priority]="row.priority" [raisedBy]="row.raisedBy" />
            }
          }
          @case ('sessions') {
            {{ number(row.sessions) }}
          }
          @case ('pull') {
            @if (row.pull) {
              <a
                target="_blank"
                rel="noopener noreferrer"
                [href]="'https://github.com/' + row.repo + '/pull/' + row.pull"
                [attr.aria-label]="
                  'Pull request ' + row.repo + ' #' + row.pull + ' on GitHub (opens in a new tab)'
                "
                >#{{ row.pull }}</a
              >
            } @else {
              None
            }
          }
        }
      </ng-template>
    }
  `,
})
export class ItemsCell implements ICellRendererAngularComp {
  protected readonly block = blockColumn;
  protected readonly fields = sortFields;
  protected readonly names: Record<string, string> = headers;
  protected readonly number = number;
  protected readonly row = signal<ItemEntry | undefined>(undefined);
  protected readonly field = signal<SortField | typeof blockColumn>(blockColumn);

  agInit(params: ICellRendererParams<ItemEntry>): void {
    this.field.set(params.column!.getColId() as SortField);
    this.row.set(params.data);
  }

  /** The elements stay, and with them the focus. */
  refresh(params: ICellRendererParams<ItemEntry>): boolean {
    this.agInit(params);
    return true;
  }

  protected page(row: ItemEntry): string[] {
    return itemPage(row.repo, row.number);
  }
}
