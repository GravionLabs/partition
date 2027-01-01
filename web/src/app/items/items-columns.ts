import {
  ChangeDetectionStrategy,
  Component,
  computed,
  input,
  output,
} from '@angular/core';
import { HxMultiSelect } from '@gravionlabs/helix-ui';
import { type SortField, sortFields } from './choice';
import { headers } from './items-view';

/** Which columns the list of items shows, in the actions of its header. */
@Component({
  selector: 'app-items-columns',
  imports: [HxMultiSelect],
  changeDetection: ChangeDetectionStrategy.OnPush,
  styles: `
    :host {
      display: flex;
      align-items: center;
      gap: var(--h-space-2);
      min-width: 0;
      max-width: 100%;
    }
    hx-multi-select {
      min-width: 10rem;
    }
    @media (width < 640px) {
      :host {
        width: 100%;
      }
      label {
        flex: 0 0 6rem;
      }
      hx-multi-select {
        flex: 1;
        min-width: 0;
      }
    }
  `,
  template: `
    <label for="columns">Columns</label>
    <hx-multi-select
      inputId="columns"
      ariaLabel="Columns"
      optionLabel="label"
      optionValue="value"
      optionDisabled="fixed"
      selectedItemsLabel="{0} shown"
      [maxSelectedLabels]="0"
      [options]="options"
      [value]="value()"
      (valueChange)="pick($any($event))"
    />
  `,
})
export class ItemsColumns {
  readonly shown = input.required<SortField[]>();
  readonly picked = output<SortField[]>();
  /** The title is listed and counted, but cannot be hidden. */
  protected readonly options = sortFields.map((value) => ({
    value,
    label: headers[value],
    fixed: value === 'title',
  }));
  protected readonly value = computed<SortField[]>(() => ['title', ...this.shown()]);

  protected pick(fields: SortField[]): void {
    this.picked.emit(fields.filter((field) => field !== 'title'));
  }
}
