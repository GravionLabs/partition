import { ChangeDetectionStrategy, Component, computed, input } from '@angular/core';
import { FormsModule } from '@angular/forms';
import { alone, FieldError } from './field-error';
import { HxChipsInput, HxField, HxInput, HxInputNumber, HxSwitch } from '@gravionlabs/helix-ui';
import { numberOf, textOf } from './controls';
import { inForce } from './labels';
import type { Repository } from './repository';
import { groupStyles, type RepositoryForm, RepositorySwitch } from './repository-fields';
import { inherited, missing } from './repository-texts';

/** The fields of General, Intake and After the merge. */
@Component({
  selector: 'app-repository-basics',
  imports: [
    FormsModule,
    FieldError,
    HxChipsInput,
    HxField,
    HxInput,
    HxInputNumber,
    HxSwitch,
    RepositorySwitch,
  ],
  changeDetection: ChangeDetectionStrategy.OnPush,
  styles: groupStyles,
  template: `
    <div class="columns">
      @switch (group()) {
        @case ('general') {
          <div class="cell">
            <label>
              <input
                hx-switch
                type="checkbox"
                role="switch"
                name="on"
                [attr.aria-label]="'Switched on: ' + repo()"
                aria-describedby="says-on"
                [checked]="form().draft().on"
                (change)="form().edit({ on: $any($event.target).checked })"
              />
              {{ form().draft().on ? 'Switched on' : 'Switched off' }}
            </label>
            <p class="why" id="says-on">
              partition accepts issues of the repository and starts agents for them.
            </p>
            @if (!value().on) {
              <p class="why">{{ missingText() }}</p>
            }
          </div>
          @if (admin()) {
            <hx-field label="Base branch" [error]="form().errors()['base']">
              <input
                hx-input
                name="base"
                autocomplete="off"
                [value]="form().draft().base"
                (input)="form().edit({ base: $any($event.target).value })"
              />
            </hx-field>
            <hx-field label="User" [error]="form().errors()['user']">
              <input
                hx-input
                name="user"
                autocomplete="off"
                [value]="form().draft().user"
                (input)="form().edit({ user: $any($event.target).value })"
              />
            </hx-field>
            <app-repository-switch [form]="form()" name="sandbox" />
          } @else {
            <div class="cell wide">
              <p class="why">Base {{ value().base }}</p>
              <p class="why">User {{ value().user }}</p>
              @if (value().sandbox) {
                <p class="why">Sandbox of replays</p>
              }
              <p class="why">Only an admin changes the base, the user and the sandbox mark.</p>
            </div>
          }
          <app-repository-switch [form]="form()" name="itemsOfReleaser" />
        }
        @case ('intake') {
          <hx-field
            label="Accept label"
            [hint]="acceptHint()"
            [inherited]="acceptInherited()"
            [error]="form().errors()['accept_label']"
          >
            <input
              hx-input
              name="accept_label"
              autocomplete="off"
              [ngModel]="form().draft().acceptLabel"
              [ngModelOptions]="alone"
              [appFieldError]="form().errors()['accept_label']"
              (ngModelChange)="form().edit({ acceptLabel: $event })"
            />
          </hx-field>
          <app-repository-switch [form]="form()" name="noSkip" />
          @if (!form().draft().noSkip) {
            <hx-field
              label="Skip labels"
              hint="An issue with one of them is not accepted"
              [inherited]="skipInherited()"
              [error]="form().errors()['skip_labels']"
            >
              <hx-chips-input
                fluid
                inputId="skip_labels"
                [ngModel]="form().draft().skipLabels"
                [ngModelOptions]="alone"
                [appFieldError]="form().errors()['skip_labels']"
                (ngModelChange)="form().edit({ skipLabels: $event })"
              />
            </hx-field>
          }
          <app-repository-switch [form]="form()" name="accept_by_label" />
          @if (form().draft().accept_by_label) {
            <hx-field
              label="Accepted label"
              hint="Not the accept label: a person sets it to accept an issue, and partition takes it off"
              [inherited]="acceptedInherited"
              [error]="form().errors()['accepted_label']"
            >
              <input
                hx-input
                name="accepted_label"
                autocomplete="off"
                [ngModel]="form().draft().acceptedLabel"
                [ngModelOptions]="alone"
                [appFieldError]="form().errors()['accepted_label']"
                (ngModelChange)="form().edit({ acceptedLabel: $event })"
              />
            </hx-field>
          }
          <hx-field
            label="Items in work"
            hint="0 to 100; with this many in work no new one is started, 0 starts none. One that only waits for its merge does not count, unless the base is red; with those, at most twice as many are in work"
            [inherited]="noLimit"
            [error]="form().errors()['open_items_limit']"
          >
            <hx-input-number
              name="open_items_limit"
              [min]="0"
              [max]="100"
              [maxFractionDigits]="0"
              [ngModel]="number(form().draft().openItemsLimit)"
              [ngModelOptions]="alone"
              [appFieldError]="form().errors()['open_items_limit']"
              (ngModelChange)="form().edit({ openItemsLimit: text($event) })"
            />
          </hx-field>
        }
        @case ('merge') {
          <app-repository-switch [form]="form()" name="close_issues" />
          <app-repository-switch [form]="form()" name="delete_branches" />
        }
      }
    </div>
  `,
})
export class RepositoryBasics {
  readonly group = input.required<'general' | 'intake' | 'merge'>();
  readonly form = input.required<RepositoryForm>();
  readonly repo = input.required<string>();
  readonly value = input.required<Repository>();
  readonly admin = input.required<boolean>();
  /** The accept label of the instance; null when the person is not shown it. */
  readonly instanceAccept = input.required<string | null>();

  protected readonly missingText = computed(() => missing(this.repo(), this.value().user));
  /** The skip labels of the instance; null when the person is not shown them. */
  readonly instanceSkip = input.required<string[] | null>();

  protected readonly number = numberOf;
  protected readonly text = textOf;
  protected readonly alone = alone;
  protected readonly acceptedInherited = inherited('partition:accepted');
  protected readonly noLimit = inherited('no limit');
  /** An own label that also counts under an older name is said so. */
  protected readonly acceptHint = computed(() => {
    const { accept_label: own, old_labels_ended } = this.value();
    const named = own === null ? '' : inForce(own, old_labels_ended);
    return named === own || own === null ? undefined : `Counts as ${named}`;
  });
  /** That of the instance is named to an admin only. */
  protected readonly acceptInherited = computed(() => {
    const accept = this.instanceAccept();
    return inherited(
      accept === null ? 'the accept label' : inForce(accept, this.value().old_labels_ended),
      'instance',
    );
  });
  protected readonly skipInherited = computed(() => {
    const ended = this.value().old_labels_ended;
    const labels = this.instanceSkip();
    const named =
      labels === null
        ? 'the skip labels'
        : labels.map((l) => inForce(l, ended)).join(', ') || 'no skip label';
    return inherited(named, 'instance');
  });
}
