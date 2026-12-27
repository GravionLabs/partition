import { ChangeDetectionStrategy, Component, computed, input } from '@angular/core';
import { FormsModule } from '@angular/forms';
import { alone, FieldError } from './field-error';
import {
  HxChipsInput,
  HxField,
  HxInput,
  HxInputNumber,
  HxSelect,
  HxTimePicker,
} from '@gravionlabs/helix-ui';
import { TimePickerRole } from './time-picker-role';
import { clockOf, numberOf, textOf, timeOf, zonesFor } from './controls';
import { inForce } from './labels';
import type { Repository } from './repository';
import { groupStyles, type RepositoryForm, RepositorySwitch } from './repository-fields';
import { inherited } from './repository-texts';

/** The fields of Disturbances and of Planning and refinement. */
@Component({
  selector: 'app-repository-automation',
  imports: [
    FormsModule,
    FieldError,
    HxChipsInput,
    HxField,
    HxInput,
    HxInputNumber,
    HxSelect,
    HxTimePicker,
    TimePickerRole,
    RepositorySwitch,
  ],
  changeDetection: ChangeDetectionStrategy.OnPush,
  styles: groupStyles,
  template: `
    @if (group() === 'disturbances') {
      <app-repository-switch [form]="form()" name="flaky_issues" />
      <app-repository-switch [form]="form()" name="red_base_issues" />
      @if (form().draft().red_base_issues) {
        <app-repository-switch [form]="form()" name="red_base_repairs" />
      }
      <app-repository-switch [form]="form()" name="red_base_revert" />
      @if (form().draft().red_base_revert) {
        <hx-field
          label="Minutes before a merge is taken back"
          hint="1 to 10080 after the base turned red"
          [inherited]="defaults().revertAfter"
          [error]="form().errors()['red_base_revert_after']"
        >
          <hx-input-number
            name="red_base_revert_after"
            [min]="1"
            [max]="10080"
            [maxFractionDigits]="0"
            [ngModel]="number(form().draft().revertAfter)"
            [ngModelOptions]="alone"
            [appFieldError]="form().errors()['red_base_revert_after']"
            (ngModelChange)="form().edit({ revertAfter: text($event) })"
          />
        </hx-field>
      }
      <app-repository-switch [form]="form()" name="dependency_issues" />
      <app-repository-switch [form]="form()" name="observe_patterns" />
      <app-repository-switch [form]="form()" name="proposals" />
    } @else {
      <app-repository-switch [form]="form()" name="plan_issues" />
      @if (form().draft().plan_issues) {
        <hx-field
          label="Plan label"
          [hint]="planHint()"
          [inherited]="defaults().planLabel"
          [error]="form().errors()['plan_label']"
        >
          <input
            hx-input
            name="plan_label"
            autocomplete="off"
            [ngModel]="form().draft().planLabel"
            [ngModelOptions]="alone"
            [appFieldError]="form().errors()['plan_label']"
            (ngModelChange)="form().edit({ planLabel: $event })"
          />
        </hx-field>
      }
      <app-repository-switch [form]="form()" name="breakdown_issues" />
      @if (form().draft().breakdown_issues) {
        <hx-field
          label="Breakdown label"
          [inherited]="defaults().breakdownLabel"
          [error]="form().errors()['breakdown_label']"
        >
          <input
            hx-input
            name="breakdown_label"
            autocomplete="off"
            [ngModel]="form().draft().breakdownLabel"
            [ngModelOptions]="alone"
            [appFieldError]="form().errors()['breakdown_label']"
            (ngModelChange)="form().edit({ breakdownLabel: $event })"
          />
        </hx-field>
      }
      <app-repository-switch [form]="form()" name="refine_issues" />
      @if (form().draft().refine_issues) {
        <hx-field
          label="Refine label"
          [inherited]="defaults().refineLabel"
          [error]="form().errors()['refine_label']"
        >
          <input
            hx-input
            name="refine_label"
            autocomplete="off"
            [ngModel]="form().draft().refineLabel"
            [ngModelOptions]="alone"
            [appFieldError]="form().errors()['refine_label']"
            (ngModelChange)="form().edit({ refineLabel: $event })"
          />
        </hx-field>
        <hx-field
          label="Issues of a refine run"
          hint="1 to 50"
          [inherited]="defaults().limit"
          [error]="form().errors()['refine_limit']"
        >
          <hx-input-number
            name="refine_limit"
            [min]="1"
            [max]="50"
            [maxFractionDigits]="0"
            [ngModel]="number(form().draft().refineLimit)"
            [ngModelOptions]="alone"
            [appFieldError]="form().errors()['refine_limit']"
            (ngModelChange)="form().edit({ refineLimit: text($event) })"
          />
        </hx-field>
        <hx-field
          label="Refine at"
          [inherited]="defaults().at"
          [error]="form().errors()['refine_at']"
        >
          <hx-time-picker
            appTimePickerRole
            name="refine_at"
            [ngModel]="time(form().draft().refineTime)"
            [ngModelOptions]="alone"
            [appFieldError]="form().errors()['refine_at']"
            (ngModelChange)="form().edit({ refineTime: clock($event) })"
          />
        </hx-field>
        <hx-field label="Time zone of the refine runs" hint="Counts with a time under Refine at">
          <hx-select
            filter
            inputId="refine-zone"
            optionLabel="label"
            optionValue="value"
            [options]="zones()"
            [value]="form().draft().refineZone"
            (valueChange)="form().edit({ refineZone: $any($event) })"
          />
        </hx-field>
        <hx-field
          label="Labels a refine release takes off"
          hint="Such as needs-refinement"
          [inherited]="defaults().clears"
          [error]="form().errors()['refine_clears']"
        >
          <hx-chips-input
            fluid
            inputId="refine_clears"
            [ngModel]="form().draft().refineClears"
            [ngModelOptions]="alone"
            [appFieldError]="form().errors()['refine_clears']"
            (ngModelChange)="form().edit({ refineClears: $event })"
          />
        </hx-field>
        <app-repository-switch [form]="form()" name="refine_on_label" />
        <app-repository-switch [form]="form()" name="refine_proposals" />
      }
    }
  `,
})
export class RepositoryAutomation {
  readonly group = input.required<'disturbances' | 'planning'>();
  readonly form = input.required<RepositoryForm>();
  readonly value = input.required<Repository>();

  protected readonly number = numberOf;
  protected readonly text = textOf;
  protected readonly time = timeOf;
  protected readonly clock = clockOf;
  protected readonly zones = zonesFor(() => this.form().draft().refineZone);
  protected readonly alone = alone;
  /** An own plan label that also counts under an older name is said so. */
  protected readonly planHint = computed(() => {
    const { plan_label: own, old_labels_ended } = this.value();
    const named = own && inForce(own, old_labels_ended);
    return named && named !== own ? `Counts as ${named}` : undefined;
  });
  protected readonly defaults = computed(() => ({
    revertAfter: inherited(60),
    planLabel: inherited(inForce('partition:plan', this.value().old_labels_ended)),
    breakdownLabel: inherited('partition:breakdown'),
    refineLabel: inherited('partition:refine'),
    limit: inherited(10),
    at: inherited('none'),
    clears: inherited('none'),
  }));
}
