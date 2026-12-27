import { ChangeDetectionStrategy, Component, computed, input } from '@angular/core';
import { HxField, HxInput } from '@gravionlabs/helix-ui';
import { inForce } from './labels';
import type { Repository } from './repository';
import { groupStyles, type RepositoryForm, RepositorySwitch } from './repository-fields';

/** The fields of Disturbances and of Planning and refinement. */
@Component({
  selector: 'app-repository-automation',
  imports: [HxField, HxInput, RepositorySwitch],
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
          hint="1 to 10080 after the base turned red; empty is 60"
          [error]="form().errors()['red_base_revert_after']"
        >
          <input
            hx-input
            type="number"
            min="1"
            max="10080"
            name="red_base_revert_after"
            [value]="form().draft().revertAfter"
            (input)="form().edit({ revertAfter: $any($event.target).value })"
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
          hint="Empty is partition:plan"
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
          hint="Empty is partition:refine"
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
          hint="1 to 50; empty is 10"
          [error]="form().errors()['refine_limit']"
        >
          <input
            hx-input
            type="number"
            min="1"
            max="50"
            name="refine_limit"
            [value]="form().draft().refineLimit"
            (input)="form().edit({ refineLimit: $any($event.target).value })"
          />
        </hx-field>
        <hx-field
          label="Refine at"
          hint="A time and a time zone, such as 07:00 Europe/Berlin; empty is none"
          [error]="form().errors()['refine_at']"
        >
          <input
            hx-input
            name="refine_at"
            autocomplete="off"
            [value]="form().draft().refineAt"
            (input)="form().edit({ refineAt: $any($event.target).value })"
          />
        </hx-field>
        <hx-field
          label="Labels a refine release takes off"
          hint="Separated by commas, such as needs-refinement; empty is none"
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
      @if (labelsInForce(); as line) {
        <p class="why">{{ line }}</p>
      }
    }
  `,
})
export class RepositoryAutomation {
  readonly group = input.required<'disturbances' | 'planning'>();
  readonly form = input.required<RepositoryForm>();
  readonly value = input.required<Repository>();

  protected readonly labelsInForce = computed(() => {
    const { plan_issues, plan_label, refine_issues, refine_label, old_labels_ended } = this.value();
    const lines: string[] = [];
    if (plan_issues) {
      lines.push(`Plan label: ${inForce(plan_label ?? 'partition:plan', old_labels_ended)}.`);
    }
    if (refine_issues) {
      lines.push(`Refine label: ${refine_label ?? 'partition:refine'}.`);
    }
    return lines.length ? `In force: ${lines.join(' ')}` : '';
  });
}
