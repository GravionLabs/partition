import { ChangeDetectionStrategy, Component, computed, input } from '@angular/core';
import { HxCheckbox } from '@gravionlabs/helix-ui';
import type { RepositoryDraft } from './repository';
import { type Switch, switches } from './repository-switches';
import { columnStyles } from './form-columns';
import { formStyles, type injectForm } from './setting-form';

/** The form of one group of the page of a repository. */
export type RepositoryForm = ReturnType<typeof injectForm<RepositoryDraft>>;

export const groupStyles = [
  formStyles,
  columnStyles,
  `
    /* The group is the grid: each field or switch, with what it says, is one cell. */
    :host {
      display: block;
      width: 100%;
    }
    :host(.cell),
    .cell {
      display: flex;
      flex-direction: column;
      align-items: flex-start;
      gap: var(--h-space-4);
    }
    .why {
      margin: 0;
      color: var(--h-text-muted-color);
    }
    hx-field,
    input:not([type='checkbox']) {
      width: 100%;
    }
    label {
      display: flex;
      align-items: center;
      gap: var(--h-space-2);
    }
  `,
];

/** The switches that are no key of their own. */
const others = {
  noSkip: {
    label: 'No skip label',
    says: 'partition leaves no issue alone because of a label.',
  },
  itemsOfReleaser: {
    label: 'Items belong to who released their issue',
    says: 'partition gives an item to the person who released its issue, so their workers deliver it. When off, and for a person it cannot name, it goes to the user of the repository.',
  },
  releases: {
    label: 'Releases',
    says: 'partition releases the base branch when a person starts a release.',
  },
  test: {
    label: 'A session tries the candidate',
    says: 'partition starts a session that tries the candidate before it is released.',
  },
};

/** A checkbox of a group, with the sentence that says what partition does while it is on. */
@Component({
  selector: 'app-repository-switch',
  imports: [HxCheckbox],
  changeDetection: ChangeDetectionStrategy.OnPush,
  styles: groupStyles,
  host: { class: 'cell' },
  template: `
    <label>
      <input
        hx-checkbox
        type="checkbox"
        [name]="name()"
        [checked]="form().draft()[name()]"
        [attr.aria-describedby]="id()"
        (change)="change($any($event.target).checked)"
      />
      {{ text().label }}
    </label>
    <p class="why" [id]="id()">{{ text().says }}</p>
  `,
})
export class RepositorySwitch {
  readonly form = input.required<RepositoryForm>();
  readonly name = input.required<Switch | keyof typeof others>();

  protected readonly id = computed(() => `says-${this.name()}`);
  protected readonly text = computed(() => {
    const name = this.name();
    return switches.find((s) => s.key === name) ?? others[name as keyof typeof others];
  });

  protected change(on: boolean): void {
    this.form().edit({ [this.name()]: on });
  }
}
