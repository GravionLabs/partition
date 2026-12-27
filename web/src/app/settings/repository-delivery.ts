import { ChangeDetectionStrategy, Component, computed, input } from '@angular/core';
import { HxField, HxInput } from '@gravionlabs/helix-ui';
import type { ReadRhythm } from '../data/read';
import { rhythmStatus } from './repository';
import { groupStyles, type RepositoryForm, RepositorySwitch } from './repository-fields';

/** The fields of Release and of Project review. */
@Component({
  selector: 'app-repository-delivery',
  imports: [HxField, HxInput, RepositorySwitch],
  changeDetection: ChangeDetectionStrategy.OnPush,
  styles: groupStyles,
  template: `
    @if (group() === 'release') {
      <app-repository-switch [form]="form()" name="releases" />
      @if (form().draft().releases) {
        <hx-field
          label="Candidate workflow"
          hint="A file name such as candidate.yml; empty takes the commit"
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
          hint="A file name such as release.yml; empty ends at the merge"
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
          hint="A file of the repository such as docs/release-check.md; empty checks nothing"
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
            hint="For the try of the candidate and the check after the release; separated by commas"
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
        hint="1 to 26; empty is no rhythm"
        [error]="form().errors()['every_weeks']"
      >
        <input
          hx-input
          type="number"
          min="1"
          max="26"
          name="every_weeks"
          [value]="form().draft().reviewEvery"
          (input)="form().edit({ reviewEvery: $any($event.target).value })"
        />
      </hx-field>
      <hx-field label="Time of day" hint="Such as 02:00" [error]="form().errors()['at']">
        <input
          hx-input
          name="at"
          autocomplete="off"
          [value]="form().draft().reviewAt"
          (input)="form().edit({ reviewAt: $any($event.target).value })"
        />
      </hx-field>
      <hx-field
        label="Time zone"
        hint="Such as Europe/Berlin"
        [error]="form().errors()['time_zone']"
      >
        <input
          hx-input
          name="time_zone"
          autocomplete="off"
          [value]="form().draft().reviewZone"
          (input)="form().edit({ reviewZone: $any($event.target).value })"
        />
      </hx-field>
      @for (line of rhythmLines(); track $index) {
        <p class="why">{{ line }}</p>
      }
      <hx-field
        label="Open proposals of project reviews"
        hint="1 to 50; empty is 10"
        [error]="form().errors()['review_proposals_limit']"
      >
        <input
          hx-input
          type="number"
          min="1"
          max="50"
          name="review_proposals_limit"
          [value]="form().draft().reviewProposalsLimit"
          (input)="form().edit({ reviewProposalsLimit: $any($event.target).value })"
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

  protected readonly rhythmLines = computed(() => rhythmStatus(this.rhythm()));
}
