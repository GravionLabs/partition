import {
  ChangeDetectionStrategy,
  Component,
  computed,
  input,
  output,
  viewChild,
} from '@angular/core';
import { FormsModule } from '@angular/forms';
import { alone, FieldError } from './field-error';
import {
  HxButton,
  HxCheckbox,
  HxChipsInput,
  HxField,
  HxForm,
  HxInput,
} from '@gravionlabs/helix-ui';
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
import { injectForm, rowStyles } from './setting-form';
import { SettingSave } from './setting-save';
import { describe } from './values';

/** One label setting of the instance: what holds, and the form that changes it. */
@Component({
  selector: 'app-label-form',
  imports: [
    FormsModule,
    FieldError,
    Ago,
    HxButton,
    HxCheckbox,
    HxChipsInput,
    HxField,
    HxForm,
    HxInput,
    SettingSave,
  ],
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
      [attr.aria-label]="title() + ' of the instance'"
      novalidate
      (submit)="$event.preventDefault(); submit()"
    >
      @if (form.stale()) {
        <p role="status">
          The setting changed while you were typing. The current value is shown above.
        </p>
      }
      @if (name() === 'accept_label') {
        <hx-field
          label="Label"
          hint="An open issue is accepted only with it"
          [inherited]="inherited()"
          [error]="form.errors()['text']"
        >
          <input
            hx-input
            [attr.name]="name()"
            autocomplete="off"
            [ngModel]="form.draft().text"
            [ngModelOptions]="alone"
            [appFieldError]="form.errors()['text']"
            (ngModelChange)="form.edit({ text: $event })"
          />
        </hx-field>
      } @else {
        <label>
          <input
            hx-checkbox
            type="checkbox"
            name="no-skip"
            [checked]="form.draft().none"
            (change)="form.edit({ none: $any($event.target).checked })"
          />
          No skip label
        </label>
        @if (!form.draft().none) {
          <hx-field
            label="Labels"
            hint="An issue with one is not accepted"
            [inherited]="inherited()"
            [error]="form.errors()['text']"
          >
            <hx-chips-input
              fluid
              [inputId]="name()"
              [ngModel]="form.draft().list"
              [ngModelOptions]="alone"
              [appFieldError]="form.errors()['text']"
              (ngModelChange)="form.edit({ list: $event })"
            />
          </hx-field>
        }
      }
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
  protected readonly alone = alone;
  protected readonly inherited = computed(() => ({
    value: this.accept() ? defaultAcceptLabel : defaultSkipLabels.join(', '),
    source: 'default',
  }));
  protected readonly form = injectForm(
    () => this.setting(),
    (value) => labelDraft(value),
  );

  /** A refusal of the dispatcher is about the one label of this form. */
  protected readonly fieldOf = () => 'text';
  protected readonly notes = (current: unknown, next: unknown) =>
    this.accept() ? acceptNotes(this.repositories(), current, next) : [];

  private readonly hxForm = viewChild.required(HxForm);

  protected saved(): void {
    this.form.reset();
    this.hxForm().reset();
  }

  protected submit(): void {
    const value = labelValue(this.name(), this.form.draft());
    if (JSON.stringify(value) === JSON.stringify(this.setting().value)) {
      this.form.show({ text: 'Nothing is changed yet.' });
    } else {
      this.save().ask(value);
    }
  }
}
