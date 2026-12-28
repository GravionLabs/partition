import { NgTemplateOutlet } from '@angular/common';
import { ChangeDetectionStrategy, Component, inject, signal } from '@angular/core';
import type { ICellRendererAngularComp } from 'ag-grid-angular';
import type { ICellRendererParams } from 'ag-grid-community';
import { blockColumn, type GridColumn, GridView } from './grid-model';

/** One value of a row, or, in the column of a narrow page, all of them with their names. */
@Component({
  selector: 'app-grid-cell',
  // The grid would take Tab for itself: the page has the order of its own elements.
  host: {
    '(keydown.tab)': '$event.stopPropagation()',
    '(keydown.shift.tab)': '$event.stopPropagation()',
  },
  imports: [NgTemplateOutlet],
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
    .label {
      margin-inline-end: var(--h-space-2);
      color: var(--h-text-muted-color);
    }
  `,
  template: `
    @if (row(); as row) {
      @if (field() === block) {
        @for (column of view.columns(); track column.field) {
          @if (!column.blank?.(row)) {
            <div>
              @if (!column.bare) {
                <span class="label">{{ column.header }}</span>
              }
              <ng-container
                *ngTemplateOutlet="view.cell(); context: { $implicit: row, field: column.field }"
              />
            </div>
          }
        }
      } @else {
        <ng-container *ngTemplateOutlet="view.cell(); context: { $implicit: row, field: field() }" />
      }
    }
  `,
})
export class GridCell implements ICellRendererAngularComp {
  protected readonly view = inject(GridView);
  protected readonly block = blockColumn;
  protected readonly row = signal<unknown>(undefined);
  protected readonly field = signal<GridColumn['field']>(blockColumn);

  agInit(params: ICellRendererParams): void {
    this.field.set(params.column!.getColId());
    this.row.set(params.data);
  }

  /** The elements stay, and with them the focus. */
  refresh(params: ICellRendererParams): boolean {
    this.agInit(params);
    return true;
  }
}
