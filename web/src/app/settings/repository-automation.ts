import { ChangeDetectionStrategy, Component, computed, input } from '@angular/core';
import { HxField, HxInput, HxInputNumber, HxSelect, HxTimePicker } from '@gravionlabs/helix-ui';
import { TimePickerRole } from './time-picker-role';
import { clockOf, numberOf, textOf, timeOf, zonesFor } from './controls';
import { inForce } from './labels';
import type { Repository } from './repository';
import { groupStyles, type RepositoryForm, RepositorySwitch } from './repository-fields';
import { inForceHint } from './repository-texts';

/** The fields of Disturbances and of Planning and refinement. */
@Component({
  selector: 'app-repository-automation',
  imports: [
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
          [hint]="hints().revertAfter + '. 1 to 10080 after the base turned red; empty is 60'"
          [error]="form().errors()['red_base_revert_after']"
        >
          <hx-input-number
            name="red_base_revert_after"
            [min]="1"
            [max]="10080"
            [maxFractionDigits]="0"
            [value]="number(form().draft().revertAfter)"
            (valueChange)="form().edit({ revertAfter: text($event) })"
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
          [hint]="hints().planLabel + '. Empty is partition:plan'"
          [error]="form().errors()['plan_label']"
        >
          <input
            hx-input
            name="plan_label"
            autocomplete="off"
            [value]="form().draft().planLabel"
            (input)="form().edit({ planLabel: $any($event.target).value })"
          />
        </hx-field>
      }
      <app-repository-switch [form]="form()" name="breakdown_issues" />
      <app-repository-switch [form]="form()" name="refine_issues" />
      @if (form().draft().refine_issues) {
        <hx-field
          label="Refine label"
          [hint]="hints().refineLabel + '. Empty is partition:refine'"
          [error]="form().errors()['refine_label']"
        >
          <input
            hx-input
            name="refine_label"
            autocomplete="off"
            [value]="form().draft().refineLabel"
            (input)="form().edit({ refineLabel: $any($event.target).value })"
          />
        </hx-field>
        <hx-field
          label="Issues of a refine run"
          [hint]="hints().limit + '. 1 to 50; empty is 10'"
          [error]="form().errors()['refine_limit']"
        >
          <hx-input-number
            name="refine_limit"
            [min]="1"
            [max]="50"
            [maxFractionDigits]="0"
            [value]="number(form().draft().refineLimit)"
            (valueChange)="form().edit({ refineLimit: text($event) })"
          />
        </hx-field>
        <hx-field
          label="Refine at"
          [hint]="hints().at + '. Empty is none'"
          [error]="form().errors()['refine_at']"
        >
          <hx-time-picker
            appTimePickerRole
            name="refine_at"
            [value]="time(form().draft().refineTime)"
            (valueChange)="form().edit({ refineTime: clock($event) })"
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
          [hint]="hints().clears + '. Separated by commas, such as needs-refinement; empty is none'"
          [error]="form().errors()['refine_clears']"
        >
          <input
            hx-input
            name="refine_clears"
            autocomplete="off"
            [value]="form().draft().refineClears"
            (input)="form().edit({ refineClears: $any($event.target).value })"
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
  protected readonly hints = computed(() => {
    const v = this.value();
    return {
      revertAfter: inForceHint(v.red_base_revert_after, '60'),
      planLabel: inForceHint(
        v.plan_label && inForce(v.plan_label, v.old_labels_ended),
        inForce('partition:plan', v.old_labels_ended),
      ),
      refineLabel: inForceHint(v.refine_label, 'partition:refine'),
      limit: inForceHint(v.refine_limit, '10'),
      at: inForceHint(v.refine_at, 'none'),
      clears: inForceHint(v.refine_clears?.join(', '), 'none'),
    };
  });
}
