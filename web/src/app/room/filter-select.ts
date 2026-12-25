import { ChangeDetectionStrategy, Component, input, output } from '@angular/core';
import { HxSelect } from '@gravionlabs/helix-ui';

export interface FilterOption {
  value: string;
  label: string;
}

/**
 * A labeled filter of a page. Several stand side by side; on a narrow page each has a line, and
 * their labels and selects are aligned.
 */
@Component({
  selector: 'app-filter-select',
  imports: [HxSelect],
  changeDetection: ChangeDetectionStrategy.OnPush,
  styles: `
    :host {
      display: flex;
      align-items: center;
      gap: var(--h-space-2);
      min-width: 0;
      max-width: 100%;
      margin-bottom: var(--h-space-4);
    }
    label {
      white-space: nowrap;
    }
    hx-select {
      min-width: 0;
    }
    @media (width < 640px) {
      :host {
        width: 100%;
      }
      label {
        flex: 0 0 6rem;
        white-space: normal;
      }
      hx-select {
        flex: 1;
      }
    }
  `,
  template: `
    <label [for]="name()">{{ label() }}</label>
    <hx-select
      [inputId]="name()"
      optionLabel="label"
      optionValue="value"
      [options]="options()"
      [value]="value()"
      (valueChange)="picked.emit($any($event) ?? '')"
    />
  `,
})
export class FilterSelect {
  /** The id of the control. */
  readonly name = input.required<string>();
  readonly label = input.required<string>();
  readonly options = input.required<FilterOption[]>();
  readonly value = input.required<string>();
  readonly picked = output<string>();
}
