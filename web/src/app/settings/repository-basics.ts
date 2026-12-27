import { ChangeDetectionStrategy, Component, computed, input } from '@angular/core';
import { HxField, HxInput, HxInputNumber, HxSwitch } from '@gravionlabs/helix-ui';
import { numberOf, textOf } from './controls';
import { inForce } from './labels';
import type { Repository } from './repository';
import { groupStyles, type RepositoryForm, RepositorySwitch } from './repository-fields';
import { inForceHint, missing } from './repository-texts';

/** The fields of General, Intake and After the merge. */
@Component({
  selector: 'app-repository-basics',
  imports: [HxField, HxInput, HxInputNumber, HxSwitch, RepositorySwitch],
  changeDetection: ChangeDetectionStrategy.OnPush,
  styles: groupStyles,
  template: `
    @switch (group()) {
      @case ('general') {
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
          <p class="why">Base {{ value().base }}</p>
          <p class="why">User {{ value().user }}</p>
          @if (value().sandbox) {
            <p class="why">Sandbox of replays</p>
          }
          <p class="why">Only an admin changes the base, the user and the sandbox mark.</p>
        }
        <app-repository-switch [form]="form()" name="itemsOfReleaser" />
      }
      @case ('intake') {
        <hx-field
          label="Accept label"
          [hint]="acceptHint() + '. Empty is that of the instance'"
          [error]="form().errors()['accept_label']"
        >
          <input
            hx-input
            name="accept_label"
            autocomplete="off"
            [value]="form().draft().acceptLabel"
            (input)="form().edit({ acceptLabel: $any($event.target).value })"
          />
        </hx-field>
        <app-repository-switch [form]="form()" name="instanceSkip" />
        @if (!form().draft().instanceSkip) {
          <hx-field
            label="Skip labels"
            [hint]="skipHint() + '. Separated by commas; empty skips nothing'"
            [error]="form().errors()['skip_labels']"
          >
            <input
              hx-input
              name="skip_labels"
              autocomplete="off"
              [value]="form().draft().skipLabels"
              (input)="form().edit({ skipLabels: $any($event.target).value })"
            />
          </hx-field>
        }
        <hx-field
          label="Items in work"
          [hint]="
            limitHint() +
            '. 0 to 100; with this many in work no new one is started, 0 starts none; empty is no limit'
          "
          [error]="form().errors()['open_items_limit']"
        >
          <hx-input-number
            name="open_items_limit"
            [min]="0"
            [max]="100"
            [maxFractionDigits]="0"
            [value]="number(form().draft().openItemsLimit)"
            (valueChange)="form().edit({ openItemsLimit: text($event) })"
          />
        </hx-field>
      }
      @case ('merge') {
        <app-repository-switch [form]="form()" name="close_issues" />
        <app-repository-switch [form]="form()" name="delete_branches" />
      }
    }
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
  /** That of the instance is named to an admin only. */
  protected readonly acceptHint = computed(() => {
    const { accept_label, old_labels_ended } = this.value();
    if (accept_label !== null) {
      return `In force: ${inForce(accept_label, old_labels_ended)}, of this repository`;
    }
    const accept = this.instanceAccept();
    return accept === null
      ? 'In force: the accept label, from the instance'
      : `In force: ${inForce(accept, old_labels_ended)}, from the instance`;
  });
  protected readonly skipHint = computed(() => {
    const { skip_labels: own, old_labels_ended } = this.value();
    const labels = own ?? this.instanceSkip();
    const named =
      labels === null
        ? 'the skip labels'
        : labels.map((l) => inForce(l, old_labels_ended)).join(', ') || 'no skip label';
    return `In force: ${named}, ${own === null ? 'from the instance' : 'of this repository'}`;
  });
  protected readonly limitHint = computed(() =>
    inForceHint(this.value().open_items_limit, 'no limit'),
  );
}
