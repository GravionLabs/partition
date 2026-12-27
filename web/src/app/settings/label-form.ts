import {
  ChangeDetectionStrategy,
  Component,
  computed,
  input,
  output,
  viewChild,
} from '@angular/core';
import { HxButton, HxField, HxForm, HxInput, HxRadio } from '@gravionlabs/helix-ui';
import type { ReadSetting } from '../data/read';
import { Ago } from '../room/ago';
import {
  acceptNotes,
  defaultAcceptLabel,
  defaultSkipLabels,
  labelDraft,
  type LabelName,
  labelValue,
} from './labels';
import type { Repository } from './repository';
import { injectForm, recheck, rowStyles } from './setting-form';
import { SettingSave } from './setting-save';
import { describe } from './values';

/** One label setting of the instance: what holds, and the form that changes it. */
@Component({
  selector: 'app-label-form',
  imports: [Ago, HxButton, HxField, HxForm, HxInput, HxRadio, SettingSave],
  changeDetection: ChangeDetectionStrategy.OnPush,
  styles: [
    rowStyles,
    `
      h3 {
        margin: var(--h-space-4) 0 var(--h-space-1);
        font-size: var(--h-font-size-sm);
      }
      ul {
        margin: 0;
        padding: 0;
        list-style: none;
      }
      label {
        display: flex;
        align-items: center;
        gap: var(--h-space-2);
      }
    `,
  ],
  template: `
    <h3>{{ title() }}</h3>
    <hx-field label="In force" hint="What holds now" group>
      <ul class="value">
        @for (line of lines(); track $index) {
          <li>{{ line }}</li>
        }
      </ul>
    </hx-field>
    <hx-field label="Last change" hint="Who set it, and when" group>
      <span class="changed">
        @if (setting().at; as at) {
          Changed by {{ setting().by }}, <app-ago [at]="at" [now]="now()" />
        } @else {
          Never changed.
        }
      </span>
    </hx-field>
    <form
      hxForm
      (focusout)="leave()"
      [attr.aria-label]="title() + ' of the instance'"
      novalidate
      (submit)="$event.preventDefault(); submit()"
    >
      @if (form.stale()) {
        <p role="status">
          The setting changed while you were typing. The current value is shown above.
        </p>
      }
      <hx-field label="New setting" group>
        @for (choice of choices(); track choice.value) {
          <label>
            <input
              hx-radio
              type="radio"
              [name]="name() + '-choice'"
              [value]="choice.value"
              [checked]="form.draft().choice === choice.value"
              (change)="form.edit({ choice: choice.value })"
            />
            {{ choice.label }}
          </label>
        }
      </hx-field>
      <hx-field
        [label]="field().label"
        [hint]="inForce() + '. ' + field().hint"
        [error]="form.errors()['text']"
      >
        <input
          hx-input
          [name]="name()"
          autocomplete="off"
          [value]="form.draft().text"
          (input)="form.edit({ choice: 'own', text: $any($event.target).value })"
        />
      </hx-field>
      <div class="actions">
        <button hx-button type="submit" [loading]="save().sending()">
          Change {{ title().toLowerCase() }}
        </button>
      </div>
    </form>
    <app-setting-save
      [subject]="'the ' + title().toLowerCase()"
      [setting]="setting()"
      [notes]="notes"
      [fieldOf]="fieldOf"
      done="Saved. It holds at once."
      (answered)="answered.emit($event)"
      (saved)="saved()"
      (refused)="form.refuse($event)"
    />
  `,
})
export class LabelForm {
  readonly setting = input.required<ReadSetting>();
  /** All repositories, to name those a change of the accept label leaves as they are. */
  readonly repositories = input<{ repo: string; value: Repository }[]>([]);
  readonly now = input.required<number>();
  readonly answered = output<ReadSetting>();
  protected readonly save = viewChild.required(SettingSave);

  protected readonly name = computed(() => this.setting().name as LabelName);
  private readonly accept = computed(() => this.name() === 'accept_label');
  protected readonly title = computed(() => (this.accept() ? 'Accept label' : 'Skip labels'));
  protected readonly lines = computed(() => describe(this.name(), this.setting().value));
  protected readonly field = computed(() =>
    this.accept()
      ? { label: 'Label', hint: 'An open issue is accepted only with it' }
      : {
          label: 'Labels',
          hint: 'Separated by commas; an issue with one is not accepted',
        },
  );
  protected readonly choices = computed(() =>
    this.accept()
      ? [
          {
            value: 'default' as const,
            label: `The default: ${defaultAcceptLabel}`,
          },
          { value: 'own' as const, label: 'This label' },
        ]
      : [
          {
            value: 'default' as const,
            label: `The default: ${defaultSkipLabels.join(', ')}`,
          },
          { value: 'none' as const, label: 'No skip label' },
          { value: 'own' as const, label: 'These labels' },
        ],
  );
  protected readonly form = injectForm(
    () => this.setting(),
    (value) => labelDraft(value),
  );

  /** A refusal of the dispatcher is about the one label of this form. */
  protected readonly fieldOf = () => 'text';
  protected readonly notes = (current: unknown, next: unknown) =>
    this.accept() ? acceptNotes(this.repositories(), current, next) : [];

  private readonly hxForm = viewChild.required(HxForm);
  /** The value in force and where it comes from, said at the field that may be empty. */
  protected readonly inForce = computed(() => {
    const value = this.setting().value;
    const lines = describe(this.name(), value).join(', ');
    return value === null || value === undefined
      ? `In force: ${lines.replace('The default: ', '')}, the default`
      : `In force: ${lines}, of the instance`;
  });

  protected leave(): void {
    const result = labelValue(this.name(), this.form.draft());
    recheck(this.hxForm().submitted(), 'errors' in result ? result.errors : {}, this.form.errors);
  }

  protected saved(): void {
    this.form.reset();
    this.hxForm().reset();
  }

  protected submit(): void {
    const result = labelValue(this.name(), this.form.draft());
    if ('errors' in result) {
      this.form.show(result.errors);
    } else if (JSON.stringify(result.value) === JSON.stringify(this.setting().value)) {
      this.form.show({ text: 'Nothing is changed yet.' });
    } else {
      this.save().ask(result.value);
    }
  }
}
