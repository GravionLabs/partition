import { ChangeDetectionStrategy, Component, computed, input } from '@angular/core';
import { HxField, HxInput, HxInputNumber, HxSelect, HxTimePicker } from '@gravionlabs/helix-ui';
import { TimePickerRole } from './time-picker-role';
import { clockOf, numberOf, textOf, timeOf, zonesFor } from './controls';
import type { ReadRhythm } from '../data/read';
import { type Repository, reviewKind, rhythmStatus } from './repository';
import { groupStyles, type RepositoryForm, RepositorySwitch } from './repository-fields';
import { inForceHint } from './repository-texts';

/** The fields of Release and of Project review. */
@Component({
  selector: 'app-repository-delivery',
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
    @if (group() === 'release') {
      <app-repository-switch [form]="form()" name="releases" />
      @if (form().draft().releases) {
        <hx-field
          label="Candidate workflow"
          [hint]="hints().candidate + '. A file name such as candidate.yml; empty takes the commit'"
          [error]="form().errors()['candidate_workflow']"
        >
          <input
            hx-input
            name="candidate_workflow"
            autocomplete="off"
            [value]="form().draft().candidateWorkflow"
            (input)="form().edit({ candidateWorkflow: $any($event.target).value })"
          />
        </hx-field>
        <hx-field
          label="Release workflow"
          [hint]="hints().release + '. A file name such as release.yml; empty ends at the merge'"
          [error]="form().errors()['release_workflow']"
        >
          <input
            hx-input
            name="release_workflow"
            autocomplete="off"
            [value]="form().draft().releaseWorkflow"
            (input)="form().edit({ releaseWorkflow: $any($event.target).value })"
          />
        </hx-field>
        <hx-field
          label="Check after the release"
          [hint]="
            hints().check +
            '. A file of the repository such as docs/release-check.md; empty checks nothing'
          "
          [error]="form().errors()['release_check']"
        >
          <input
            hx-input
            name="release_check"
            autocomplete="off"
            [value]="form().draft().releaseCheck"
            (input)="form().edit({ releaseCheck: $any($event.target).value })"
          />
        </hx-field>
        <app-repository-switch [form]="form()" name="test" />
        @if (form().draft().test || form().draft().releaseCheck.trim()) {
          <hx-field
            label="Tags of the worker that tries and checks"
            [hint]="
              hints().needs +
              '. For the try of the candidate and the check after the release; separated by commas'
            "
            [error]="form().errors()['test_needs']"
          >
            <input
              hx-input
              name="test_needs"
              autocomplete="off"
              [value]="form().draft().testNeeds"
              (input)="form().edit({ testNeeds: $any($event.target).value })"
            />
          </hx-field>
        }
      }
    } @else {
      <hx-field
        label="Project review every so many weeks"
        [hint]="hints().weeks + '. 1 to 26; empty is no rhythm'"
        [error]="form().errors()['every_weeks']"
      >
        <hx-input-number
          name="every_weeks"
          [min]="1"
          [max]="26"
          [maxFractionDigits]="0"
          [value]="number(form().draft().reviewEvery)"
          (valueChange)="form().edit({ reviewEvery: text($event) })"
        />
      </hx-field>
      <hx-field label="Time of day" [hint]="hints().at" [error]="form().errors()['at']">
        <hx-time-picker
          appTimePickerRole
          name="at"
          [value]="time(form().draft().reviewAt)"
          (valueChange)="form().edit({ reviewAt: clock($event) })"
        />
      </hx-field>
      <hx-field label="Time zone" [hint]="hints().zone" [error]="form().errors()['time_zone']">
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
        <p class="why">{{ line }}</p>
      }
      <hx-field
        label="Open proposals of project reviews"
        [hint]="hints().proposals + '. 1 to 50; empty is 10'"
        [error]="form().errors()['review_proposals_limit']"
      >
        <hx-input-number
          name="review_proposals_limit"
          [min]="1"
          [max]="50"
          [maxFractionDigits]="0"
          [value]="number(form().draft().reviewProposalsLimit)"
          (valueChange)="form().edit({ reviewProposalsLimit: text($event) })"
        />
      </hx-field>
    }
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
  protected readonly hints = computed(() => {
    const { release, rhythms, review_proposals_limit } = this.value();
    const rhythm = rhythms?.[reviewKind];
    return {
      candidate: inForceHint(release?.candidate_workflow, 'none, so the commit is taken'),
      release: inForceHint(release?.release_workflow, 'none, so it ends at the merge'),
      check: inForceHint(release?.release_check, 'no check'),
      needs: inForceHint(release?.test_needs?.join(', '), 'no tag'),
      weeks: inForceHint(rhythm?.every_weeks, 'no rhythm'),
      at: inForceHint(rhythm?.at, 'no time'),
      zone: inForceHint(rhythm?.time_zone, 'no time zone'),
      proposals: inForceHint(review_proposals_limit, '10'),
    };
  });
  protected readonly rhythmLines = computed(() => rhythmStatus(this.rhythm()));
}
