import { ChangeDetectionStrategy, Component, computed, inject, input, signal } from '@angular/core';
import { HxButton, HxInput, HxSelect } from '@gravionlabs/helix-ui';
import type { IHeaderAngularComp } from 'ag-grid-angular';
import type { IHeaderParams } from 'ag-grid-community';
import type { SortField } from './choice';
import { headers, ItemsView } from './items-view';

/** The pixels one press of a key widens or narrows a column. */
const step = 20;

/** The heading of one column: the button that sorts and, below it, the filter of the column. */
@Component({
  selector: 'app-items-heading',
  imports: [HxButton, HxInput, HxSelect],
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
    .pi {
      color: var(--h-text-muted-color);
      font-size: var(--h-font-size-sm);
    }
    input,
    hx-select {
      width: 100%;
      min-width: 0;
      max-width: 20rem;
    }
    /* In a narrow column the chosen value is shortened, not the control cut off. */
    :host ::ng-deep .hx-select-trigger {
      width: 100%;
      min-width: 0;
    }
  `,
  template: `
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
      {{ name() }} <span class="pi" [class]="icon()" aria-hidden="true"></span>
    </button>
    <!-- A drag that starts in a filter does not move the column. -->
    <div
      class="filter"
      (mousedown)="$event.stopPropagation()"
      (pointerdown)="$event.stopPropagation()"
      (touchstart)="$event.stopPropagation()"
    >
      @switch (field()) {
        @case ('title') {
          <input
            hx-input
            size="small"
            id="search"
            type="search"
            placeholder="Number or title"
            aria-label="Search by number or title"
            [value]="view.choice().q"
            (input)="view.search('q', $any($event.target).value)"
          />
        }
        @case ('number') {
          <input
            hx-input
            size="small"
            id="number"
            type="search"
            inputmode="numeric"
            aria-label="Filter by number"
            [value]="view.choice().number"
            (input)="view.search('number', $any($event.target).value)"
          />
        }
        @case ('sessions') {
          <input
            hx-input
            size="small"
            id="sessions"
            type="search"
            inputmode="numeric"
            aria-label="Filter by sessions"
            [value]="view.choice().sessions"
            (input)="view.search('sessions', $any($event.target).value)"
          />
        }
        @case ('pull') {
          <input
            hx-input
            size="small"
            id="pull"
            type="search"
            inputmode="numeric"
            aria-label="Filter by pull request"
            [value]="view.choice().pull"
            (input)="view.search('pull', $any($event.target).value)"
          />
        }
        @case ('step') {
          <hx-select
            size="small"
            inputId="step"
            ariaLabel="Filter by step"
            optionLabel="label"
            optionValue="value"
            [options]="view.options('step')"
            [value]="view.selected('step')"
            (valueChange)="view.pickOption('step', $any($event))"
          />
        }
        @case ('user') {
          <hx-select
            size="small"
            inputId="user"
            ariaLabel="Filter by user"
            optionLabel="label"
            optionValue="value"
            [options]="view.options('user')"
            [value]="view.selected('user')"
            (valueChange)="view.pickOption('user', $any($event))"
          />
        }
        @case ('level') {
          <hx-select
            size="small"
            inputId="priority"
            ariaLabel="Filter by priority"
            optionLabel="label"
            optionValue="value"
            [options]="view.options('priority')"
            [value]="view.selected('priority')"
            (valueChange)="view.pickOption('priority', $any($event))"
          />
        }
      }
    </div>
  `,
})
export class ItemsHeading {
  readonly field = input.required<SortField>();
  protected readonly view = inject(ItemsView);
  protected readonly name = computed(() => headers[this.field()]);
  private readonly sorted = computed(() =>
    this.view.choice().sort === this.field() ? this.view.choice().order : 0,
  );
  protected readonly icon = computed(() =>
    !this.sorted()
      ? 'pi-sort-alt'
      : this.sorted() === 1
        ? 'pi-sort-amount-up-alt'
        : 'pi-sort-amount-down',
  );
  protected readonly label = computed(() => {
    const state = !this.sorted() ? '' : this.sorted() === 1 ? ', ascending' : ', descending';
    return `Sort by ${this.name()}${state}`;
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
  selector: 'app-items-grid-header',
  // The grid would take Tab for itself: the page has the order of its own elements.
  host: {
    '(keydown.tab)': '$event.stopPropagation()',
    '(keydown.shift.tab)': '$event.stopPropagation()',
  },
  imports: [ItemsHeading],
  changeDetection: ChangeDetectionStrategy.OnPush,
  styles: `
    :host {
      display: block;
      width: 100%;
      min-width: 0;
      padding-block: var(--h-space-2);
    }
  `,
  template: `<app-items-heading [field]="field()" />`,
})
export class ItemsGridHeader implements IHeaderAngularComp {
  protected readonly field = signal<SortField>('number');

  agInit(params: IHeaderParams): void {
    this.field.set(params.column.getColId() as SortField);
  }

  refresh(params: IHeaderParams): boolean {
    this.agInit(params);
    return true;
  }
}
