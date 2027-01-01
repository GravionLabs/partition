import { NgTemplateOutlet } from '@angular/common';
import {
  ChangeDetectionStrategy,
  Component,
  computed,
  DestroyRef,
  effect,
  type ElementRef,
  inject,
  input,
  signal,
  untracked,
  viewChild,
} from '@angular/core';
import { HxButton } from '@gravionlabs/helix-ui';
import type { IHeaderAngularComp } from 'ag-grid-angular';
import type { IHeaderParams } from 'ag-grid-community';
import { GridView } from './grid-model';

/** The pixels one press of a key widens or narrows a column. */
const step = 20;

/** The heading of one column: the button that sorts and, below it, the filter of the page. */
@Component({
  selector: 'app-grid-heading',
  host: { '[class.open]': 'expanded()' },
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
    /* In a narrow column the button of the filter goes below that of the sorting. */
    .buttons {
      display: flex;
      flex-wrap: wrap;
      align-items: center;
      max-width: 100%;
    }
    .buttons button {
      gap: var(--h-space-1);
      padding-inline: var(--h-space-1);
    }
    :host.open {
      grid-column: 1 / -1;
    }
    .panel {
      max-width: 100%;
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
      <!-- A drag that starts on the filter does not move the column. -->
      <div class="buttons">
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
        @if (column()?.filter) {
          <button
            #opener
            hx-button
            type="button"
            variant="text"
            severity="secondary"
            size="small"
            [attr.data-filter]="field()"
            [attr.data-filtered]="filtered() ? '' : null"
            [attr.aria-label]="'Filter ' + column()!.header + (filtered() ? ', filtered' : '')"
            [attr.aria-expanded]="open() ? null : expanded()"
            (click)="openFilter(opener)"
            (mousedown)="$event.stopPropagation()"
            (pointerdown)="$event.stopPropagation()"
            (touchstart)="$event.stopPropagation()"
          >
            <span
              class="pi"
              [class]="filtered() ? 'pi-filter-fill' : 'pi-filter'"
              aria-hidden="true"
            ></span>
          </button>
        }
      </div>
      @if (expanded()) {
        <div
          #panel
          class="panel"
          role="group"
          [attr.aria-label]="'Filter of ' + column()!.header"
          (keydown.escape)="close()"
        ></div>
      }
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
  /** Opens the filter menu of the grid below a button; without it the filter opens here. */
  readonly open = input<((button: HTMLElement) => void) | null>(null);
  protected readonly view = inject(GridView);
  protected readonly filtered = computed(() => this.view.filtered().includes(this.field()));
  protected readonly expanded = signal(false);
  private readonly panel = viewChild<ElementRef<HTMLElement>>('panel');
  private readonly opener = viewChild<ElementRef<HTMLElement>>('opener');
  private unmount: (() => void) | null = null;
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

  constructor() {
    inject(DestroyRef).onDestroy(() => this.unmount?.());
    effect(() => {
      const host = this.panel()?.nativeElement;
      if (host) {
        untracked(() => void this.mount(host));
      }
    });
  }

  protected openFilter(button: HTMLElement): void {
    const open = this.open();
    if (open) {
      open(button);
    } else if (this.expanded()) {
      this.close();
    } else {
      this.expanded.set(true);
    }
  }

  protected close(): void {
    this.unmount?.();
    this.unmount = null;
    this.expanded.set(false);
    this.opener()?.nativeElement.focus();
  }

  private async mount(host: HTMLElement): Promise<void> {
    const unmount = await this.view.mountFilter(this.field(), host);
    // Closed again while the grid made the filter.
    if (this.expanded()) {
      this.unmount = unmount;
    } else {
      unmount();
    }
  }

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
  template: `<app-grid-heading [field]="field()" [open]="show" />`,
})
export class GridHeader implements IHeaderAngularComp {
  protected readonly field = signal('');

  private params?: IHeaderParams;
  protected readonly show = (button: HTMLElement) => this.params?.showFilter(button);

  agInit(params: IHeaderParams): void {
    this.params = params;
    this.field.set(params.column.getColId());
  }

  refresh(params: IHeaderParams): boolean {
    this.agInit(params);
    return true;
  }
}
