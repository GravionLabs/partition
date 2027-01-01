import { ChangeDetectionStrategy, Component, computed, ElementRef, inject, signal } from '@angular/core';
import { HxRadio } from '@gravionlabs/helix-ui';
import type { IFilterAngularComp } from 'ag-grid-angular';
import type { IAfterGuiAttachedParams, IFilterParams } from 'ag-grid-community';
import { ItemsView, type Selection } from './items-view';

/**
 * The values of a column as a list of which one is chosen, in the filter menu of AG Grid, whose
 * set filter is an Enterprise feature. The address holds the choice, not the grid.
 */
@Component({
  selector: 'app-list-filter',
  imports: [HxRadio],
  changeDetection: ChangeDetectionStrategy.OnPush,
  styles: `
    :host {
      display: block;
      min-width: 12rem;
      max-width: min(20rem, 90vw);
      max-height: 16rem;
      overflow: auto;
      padding: var(--h-space-2);
    }
    label {
      display: flex;
      gap: var(--h-space-2);
      align-items: center;
      padding: var(--h-space-1);
      overflow-wrap: anywhere;
    }
  `,
  template: `
    <div role="radiogroup" [attr.aria-label]="'Filter by ' + name()">
      @for (option of view.options(name()); track option.value) {
        <label>
          <input
            hx-radio
            type="radio"
            [name]="group"
            [value]="option.value"
            [checked]="view.selected(name()) === option.value"
            (change)="view.pickOption(name(), option.value)"
          />
          {{ option.label }}
        </label>
      }
    </div>
  `,
})
export class ListFilter implements IFilterAngularComp {
  private static count = 0;
  protected readonly group = `list-filter-${++ListFilter.count}`;
  protected readonly view = inject(ItemsView);
  private readonly host = inject<ElementRef<HTMLElement>>(ElementRef).nativeElement;
  private readonly params = signal<{ list: Selection } | null>(null);
  protected readonly name = computed(() => this.params()?.list ?? 'step');

  agInit(params: IFilterParams & { list: Selection }): void {
    this.params.set(params);
  }

  refresh(params: IFilterParams & { list: Selection }): boolean {
    this.params.set(params);
    return true;
  }

  /** The grid filters nothing itself: the rows it gets fit already. */
  isFilterActive(): boolean {
    return false;
  }
  doesFilterPass(): boolean {
    return true;
  }
  getModel(): null {
    return null;
  }
  setModel(): void {
    // The address holds the choice.
  }

  /** For the place below a heading of a narrow page. */
  getGui(): HTMLElement {
    return this.host;
  }

  afterGuiAttached(params?: IAfterGuiAttachedParams): void {
    if (!params?.suppressFocus) {
      const inputs = [...this.host.querySelectorAll('input')];
      (inputs.find((i) => i.checked) ?? inputs[0])?.focus();
    }
  }
}
