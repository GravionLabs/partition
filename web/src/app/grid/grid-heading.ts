import { NgTemplateOutlet } from '@angular/common';
import { ChangeDetectionStrategy, Component, computed, inject, input, signal } from '@angular/core';
import { HxButton } from '@gravionlabs/helix-ui';
import type { IHeaderAngularComp } from 'ag-grid-angular';
import type { IHeaderParams } from 'ag-grid-community';
import { GridView } from './grid-model';

/** The pixels one press of a key widens or narrows a column. */
const step = 20;

/** The heading of one column: the button that sorts and, below it, the filter of the page. */
@Component({
  selector: 'app-grid-heading',
  imports: [HxButton, NgTemplateOutlet],
  changeDetection: ChangeDetectionStrategy.OnPush,
  styles: `
    :host {
      display: flex;
      flex-direction: column;
      align-items: flex-start;
      gap: var(--h-space-1);
      width: 100%;
      min-width: 0;
      font-weight: normal;
    }
    /* A long name breaks in a narrow column instead of being cut off. */
    button {
      max-width: 100%;
      text-align: start;
      white-space: normal;
      /* Between words only. */
      overflow-wrap: normal;
    }
    /* Level with the text of the buttons that sort. */
    .alone {
      padding: var(--h-space-2) var(--h-space-3);
    }
    .pi {
      color: var(--h-text-muted-color);
      font-size: var(--h-font-size-sm);
    }
    .filter {
      width: 100%;
      min-width: 0;
    }
  `,
  template: `
    @if (column()?.sortable === false) {
      <span class="alone">{{ column()!.header }}</span>
    } @else {
      <button
        hx-button
        type="button"
        variant="text"
        severity="secondary"
        size="small"
        [attr.data-sort]="field()"
        [attr.aria-label]="label()"
        (click)="view.toggleSort(field())"
        (keydown)="arrange($event)"
      >
        {{ column()?.header }} <span class="pi" [class]="icon()" aria-hidden="true"></span>
      </button>
      <!-- A drag that starts in a filter does not move the column. -->
      <div
        class="filter"
        (mousedown)="$event.stopPropagation()"
        (pointerdown)="$event.stopPropagation()"
        (touchstart)="$event.stopPropagation()"
      >
        @if (view.filter(); as filter) {
          <ng-container *ngTemplateOutlet="filter; context: { $implicit: field() }" />
        }
      </div>
    }
  `,
})
export class GridHeading {
  readonly field = input.required<string>();
  protected readonly view = inject(GridView);
  protected readonly column = computed(() =>
    this.view.columns().find((c) => c.field === this.field()),
  );
  private readonly sorted = computed(() => {
    const sort = this.view.sort();
    return sort?.field === this.field() ? sort.dir : null;
  });
  protected readonly icon = computed(() =>
    !this.sorted()
      ? 'pi-sort-alt'
      : this.sorted() === 'asc'
        ? 'pi-sort-amount-up-alt'
        : 'pi-sort-amount-down',
  );
  protected readonly label = computed(() => {
    const state = !this.sorted() ? '' : this.sorted() === 'asc' ? ', ascending' : ', descending';
    return `Sort by ${this.column()?.header}${state}`;
  });

  /** As the grid has it on its own headings: Shift and an arrow move, Alt and an arrow widen. */
  protected arrange(event: KeyboardEvent): void {
    const by = event.key === 'ArrowLeft' ? -1 : event.key === 'ArrowRight' ? 1 : 0;
    if (!by || (!event.shiftKey && !event.altKey)) {
      return;
    }
    event.preventDefault();
    if (event.shiftKey) {
      this.view.moveColumn(this.field(), by);
    } else {
      this.view.widenColumn(this.field(), by * step);
    }
  }
}

/** The heading as the grid creates it. */
@Component({
  selector: 'app-grid-header',
  // The grid would take Tab for itself: the page has the order of its own elements.
  host: {
    '(keydown.tab)': '$event.stopPropagation()',
    '(keydown.shift.tab)': '$event.stopPropagation()',
  },
  imports: [GridHeading],
  changeDetection: ChangeDetectionStrategy.OnPush,
  styles: `
    :host {
      display: block;
      width: 100%;
      min-width: 0;
      padding-block: var(--h-space-2);
    }
  `,
  template: `<app-grid-heading [field]="field()" />`,
})
export class GridHeader implements IHeaderAngularComp {
  protected readonly field = signal('');

  agInit(params: IHeaderParams): void {
    this.field.set(params.column.getColId());
  }

  refresh(params: IHeaderParams): boolean {
    this.agInit(params);
    return true;
  }
}
