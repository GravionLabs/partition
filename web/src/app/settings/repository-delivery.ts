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
import type { ReadRhythm } from '../data/read';
import { type Repository, reviewKind, rhythmStatus } from './repository';
import { groupStyles, type RepositoryForm, RepositorySwitch } from './repository-fields';
import { inherited } from './repository-texts';

/** The fields of Release and of Project review. */
@Component({
  selector: 'app-repository-delivery',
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
    <div class="columns">
      @if (group() === 'release') {
        <app-repository-switch [form]="form()" name="releases" />
        @if (form().draft().releases) {
          <hx-field
            label="Candidate workflow"
            hint="A file name such as candidate.yml"
            [inherited]="defaults.candidate"
            [error]="form().errors()['candidate_workflow']"
          >
            <input
              hx-input
              name="candidate_workflow"
              autocomplete="off"
              [ngModel]="form().draft().candidateWorkflow"
              [ngModelOptions]="alone"
              [appFieldError]="form().errors()['candidate_workflow']"
              (ngModelChange)="form().edit({ candidateWorkflow: $event })"
            />
          </hx-field>
          <hx-field
            label="Release workflow"
            hint="A file name such as release.yml"
            [inherited]="defaults.release"
            [error]="form().errors()['release_workflow']"
          >
            <input
              hx-input
              name="release_workflow"
              autocomplete="off"
              [ngModel]="form().draft().releaseWorkflow"
              [ngModelOptions]="alone"
              [appFieldError]="form().errors()['release_workflow']"
              (ngModelChange)="form().edit({ releaseWorkflow: $event })"
            />
          </hx-field>
          <hx-field
            label="Check after the release"
            hint="A file of the repository such as docs/release-check.md"
            [inherited]="defaults.check"
            [error]="form().errors()['release_check']"
          >
            <input
              hx-input
              name="release_check"
              autocomplete="off"
              [ngModel]="form().draft().releaseCheck"
              [ngModelOptions]="alone"
              [appFieldError]="form().errors()['release_check']"
              (ngModelChange)="form().edit({ releaseCheck: $event })"
            />
          </hx-field>
          <app-repository-switch [form]="form()" name="test" />
          @if (form().draft().test || form().draft().releaseCheck.trim()) {
            <hx-field
              label="Tags of the worker that tries and checks"
              hint="For the try of the candidate and the check after the release"
              [inherited]="defaults.needs"
              [error]="form().errors()['test_needs']"
            >
              <hx-chips-input
                fluid
                inputId="test_needs"
                [ngModel]="form().draft().testNeeds"
                [ngModelOptions]="alone"
                [appFieldError]="form().errors()['test_needs']"
                (ngModelChange)="form().edit({ testNeeds: $event })"
              />
            </hx-field>
          }
        }
      } @else {
        <hx-field
          label="Project review every so many weeks"
          hint="1 to 26"
          [inherited]="defaults.weeks"
          [error]="form().errors()['every_weeks']"
        >
          <hx-input-number
            name="every_weeks"
            [min]="1"
            [max]="26"
            [maxFractionDigits]="0"
            [ngModel]="number(form().draft().reviewEvery)"
            [ngModelOptions]="alone"
            [appFieldError]="form().errors()['every_weeks']"
            (ngModelChange)="form().edit({ reviewEvery: text($event) })"
          />
        </hx-field>
        <hx-field label="Time of day" [inherited]="defaults.at" [error]="form().errors()['at']">
          <hx-time-picker
            appTimePickerRole
            name="at"
            [ngModel]="time(form().draft().reviewAt)"
            [ngModelOptions]="alone"
            [appFieldError]="form().errors()['at']"
            (ngModelChange)="form().edit({ reviewAt: clock($event) })"
          />
        </hx-field>
        <hx-field label="Time zone" [hint]="zoneHint()" [error]="form().errors()['time_zone']">
          <hx-select
            filter
            inputId="review-zone"
            optionLabel="label"
            optionValue="value"
            [options]="zones()"
            [value]="form().draft().reviewZone"
            (valueChange)="form().edit({ reviewZone: $any($event) })"
          />
        </hx-field>
        @for (line of rhythmLines(); track $index) {
          <p class="why wide">{{ line }}</p>
        }
        <hx-field
          label="Open proposals of project reviews"
          hint="1 to 50"
          [inherited]="defaults.proposals"
          [error]="form().errors()['review_proposals_limit']"
        >
          <hx-input-number
            name="review_proposals_limit"
            [min]="1"
            [max]="50"
            [maxFractionDigits]="0"
            [ngModel]="number(form().draft().reviewProposalsLimit)"
            [ngModelOptions]="alone"
            [appFieldError]="form().errors()['review_proposals_limit']"
            (ngModelChange)="form().edit({ reviewProposalsLimit: text($event) })"
          />
        </hx-field>
      }
    </div>
  `,
})
export class RepositoryDelivery {
  readonly group = input.required<'release' | 'review'>();
  readonly form = input.required<RepositoryForm>();
  /** When the dispatcher starts the next review; none without a rhythm that holds. */
  readonly rhythm = input<ReadRhythm>();

  readonly value = input.required<Repository>();

  protected readonly number = numberOf;
  protected readonly text = textOf;
  protected readonly time = timeOf;
  protected readonly clock = clockOf;
  protected readonly zones = zonesFor(() => this.form().draft().reviewZone);
  protected readonly alone = alone;
  protected readonly defaults = {
    candidate: inherited('none, so the commit is taken'),
    release: inherited('none, so it ends at the merge'),
    check: inherited('no check'),
    needs: inherited('no tag'),
    weeks: inherited('no rhythm'),
    at: inherited('no time'),
    proposals: inherited(10),
  };
  /** A zone is always chosen, so it inherits nothing; a stored one stands in its field. */
  protected readonly zoneHint = computed(() =>
    this.value().rhythms?.[reviewKind]?.time_zone
      ? undefined
      : 'In force: no time zone, the default',
  );
  protected readonly rhythmLines = computed(() => rhythmStatus(this.rhythm()));
}
