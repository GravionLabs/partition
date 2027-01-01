import {
  ChangeDetectionStrategy,
  Component,
  computed,
  input,
  output,
  viewChild,
} from '@angular/core';
import { FormsModule } from '@angular/forms';
import {
  HxButton,
  HxField,
  HxForm,
  HxInput,
  HxInputNumber,
  HxSelect,
  HxTimePicker,
} from '@gravionlabs/helix-ui';
import type { ReadSetting } from '../data/read';
import type { ReadLimitKey, ReadLimitSubject } from '../data/read-limits';
import { Ago } from '../room/ago';
import { injectNow } from '../room/page';
import { clockOf, numberOf, textOf, timeOf, zonesFor } from './controls';
import {
  changed,
  type Edits,
  groupsOf,
  inForce,
  isDirty,
  labelOf,
  type LimitsValue,
  notAnAmount,
  refusedKey,
  setText,
  without,
} from './limits';
import { CompareLink } from './compare-link';
import { alone, FieldError } from './field-error';
import { columnStyles } from './form-columns';
import { inherited } from './repository-texts';
import { injectForm, rowStyles } from './setting-form';
import { SettingSave } from './setting-save';
import { TimePickerRole } from './time-picker-role';

/**
 * The values of one setting of the limits. An empty field has its default, which `hx-field` names;
 * a set value says who set it, and the Reset of `hx-field` empties it, so that saving sets it
 * back. Without the right to change them the values in force are only shown.
 */
@Component({
  selector: 'app-limits-form',
  imports: [
    Ago,
    CompareLink,
    FieldError,
    FormsModule,
    HxButton,
    HxField,
    HxForm,
    HxInput,
    HxInputNumber,
    HxSelect,
    HxTimePicker,
    SettingSave,
    TimePickerRole,
  ],
  changeDetection: ChangeDetectionStrategy.OnPush,
  styles: [
    rowStyles,
    columnStyles,
    `
      h3 {
        margin: var(--h-space-2) 0 0;
        font-size: var(--h-font-size-sm);
      }
      .row {
        display: flex;
        flex-direction: column;
        align-items: flex-start;
        gap: var(--h-space-1);
      }
      .row hx-field {
        width: 100%;
      }
      hx-chips-input {
        max-width: 30rem;
      }
      input {
        box-sizing: border-box;
        width: 14rem;
        max-width: 100%;
      }
      .source {
        margin: 0;
      }
      /* Stays in sight while the form is longer than the window; a focused field stops above it. */
      .actions {
        position: sticky;
        bottom: 0;
        z-index: 1;
        padding-block: var(--h-space-2);
        background: var(--h-surface-panel);
        border-top: 1px solid var(--h-border-panel);
      }
      .row ::ng-deep * {
        scroll-margin-bottom: 5rem;
      }
    `,
  ],
  template: `
    <form
      hxForm
      [attr.aria-label]="'Limits of ' + subject().title"
      novalidate
      (submit)="$event.preventDefault(); submit()"
    >
      @if (form.stale()) {
        <p role="status">The setting changed while you were typing. Check what you typed.</p>
      }
      @for (group of groups(); track group.title) {
        @if (group.title) {
          <h3>{{ group.title }}</h3>
        }
        <div class="columns">
          @for (key of group.keys; track key.key) {
            <div class="row" [attr.data-key]="key.key">
              @if (!mayChange() || key.unused) {
                <hx-field [label]="label(key.key)" [hint]="hint(key)" group>
                  <span class="value">{{ shown(key) }}</span>
                </hx-field>
                <!-- A refusal can name a key without a control, which has no error of its own. -->
                @if (form.errors()[key.key]; as message) {
                  <p class="error" role="alert">{{ message }}</p>
                }
              } @else {
                <hx-field
                  [label]="label(key.key)"
                  [hint]="hint(key)"
                  [inherited]="standard(key)"
                  [error]="form.errors()[key.key]"
                >
                  @switch (key.kind) {
                    @case ('number') {
                      <hx-input-number
                        [attr.name]="key.key"
                        [maxFractionDigits]="0"
                        [useGrouping]="false"
                        [ngModel]="number(text(key))"
                        [ngModelOptions]="alone"
                        [appFieldError]="form.errors()[key.key]"
                        (ngModelChange)="edit(key.key, numberText($event))"
                      />
                    }
                    @case ('amount') {
                      <!-- In one locale: the amount is written with a point, as the hint says. -->
                      <hx-input-number
                        #amount
                        [attr.name]="key.key"
                        locale="en-US"
                        [minFractionDigits]="2"
                        [maxFractionDigits]="6"
                        [useGrouping]="false"
                        [ngModel]="number(text(key))"
                        [ngModelOptions]="alone"
                        [appFieldError]="form.errors()[key.key]"
                        (input)="typed(key.key, $any($event.target).value, amount)"
                        (ngModelChange)="picked(key.key, $event)"
                      />
                    }
                    @case ('time') {
                      <hx-time-picker
                        appTimePickerRole
                        [attr.name]="key.key"
                        [ariaLabel]="label(key.key)"
                        [ngModel]="time(text(key))"
                        [ngModelOptions]="alone"
                        [appFieldError]="form.errors()[key.key]"
                        (ngModelChange)="edit(key.key, clock($event))"
                      />
                    }
                    @case ('zone') {
                      <hx-select
                        filter
                        [inputId]="'zone-' + subject().name"
                        optionLabel="label"
                        optionValue="value"
                        [options]="zones()"
                        [ngModel]="text(key) || null"
                        [ngModelOptions]="alone"
                        [appFieldError]="form.errors()[key.key]"
                        (ngModelChange)="edit(key.key, $any($event) ?? '')"
                      />
                    }
                    @case ('choice') {
                      <hx-select
                        [inputId]="key.key + '-' + subject().name"
                        optionLabel="label"
                        optionValue="value"
                        [options]="choices(key)"
                        [ngModel]="text(key) || null"
                        [ngModelOptions]="alone"
                        [appFieldError]="form.errors()[key.key]"
                        (ngModelChange)="edit(key.key, $any($event) ?? '')"
                      />
                    }
                    @default {
                      <input
                        hx-input
                        [name]="key.key"
                        autocomplete="off"
                        [ngModel]="text(key)"
                        [ngModelOptions]="alone"
                        [appFieldError]="form.errors()[key.key]"
                        (ngModelChange)="edit(key.key, $event)"
                      />
                    }
                  }
                </hx-field>
              }
              @if (key.by && key.at) {
                <p class="source">Set by {{ key.by }}, <app-ago [at]="key.at" [now]="now()" /></p>
              } @else if (!mayChange() || key.unused) {
                <p class="source">Default</p>
              }
              <!-- A limit of a flow is recorded with each item, so its values can be compared. -->
              @if (subject().name.startsWith('flow:') && !key.unused) {
                <app-compare-link [setting]="key.key" [changedAt]="key.at" />
              }
              @if (mayChange() && key.unused) {
                <button
                  hx-button
                  variant="text"
                  severity="secondary"
                  size="small"
                  type="button"
                  [attr.aria-label]="removeText() + ': ' + label(key.key)"
                  (click)="removeUnused()"
                >
                  {{ removeText() }}
                </button>
              }
            </div>
          }
        </div>
      }
      @if (form.errors()['']; as message) {
        <p class="error" role="alert">{{ message }}</p>
      }
      @if (mayChange()) {
        <div class="actions">
          <button hx-button type="submit" [loading]="save().sending()">Save changes</button>
        </div>
      }
    </form>
    <app-setting-save
      [subject]="'the limits of ' + subject().title"
      [setting]="setting()"
      [done]="done()"
      [fieldOf]="fieldOf"
      (answered)="take($event)"
      (saved)="saved()"
      (refused)="form.refuse($event)"
    />
  `,
})
export class LimitsForm {
  readonly subject = input.required<ReadLimitSubject>();
  readonly mayChange = input.required<boolean>();
  readonly answered = output<ReadSetting>();

  protected readonly now = injectNow();
  protected readonly save = viewChild.required(SettingSave);
  protected readonly setting = computed<ReadSetting>(() => {
    const { name, revision, value } = this.subject();
    return { name, revision, value };
  });
  protected readonly form = injectForm<{ edits: Edits }>(
    () => this.setting(),
    () => ({ edits: {} }),
  );
  private readonly value = computed(() => this.subject().value as LimitsValue);
  readonly dirty = computed(() =>
    isDirty(this.value(), this.subject().keys, this.form.draft().edits),
  );
  protected readonly groups = computed(() => groupsOf(this.subject().name, this.subject().keys));
  private readonly unused = computed(() =>
    this.subject()
      .keys.filter((k) => k.unused)
      .map((k) => k.key),
  );
  /** The dispatcher refuses a value with any unused key, so they can only go together. */
  protected readonly removeText = computed(() =>
    this.unused().length > 1 ? 'Remove all unused' : 'Remove',
  );
  protected readonly zones = zonesFor(
    () => this.form.draft().edits['time_zone'] ?? setText(this.value(), 'time_zone') ?? '',
  );
  protected readonly done = computed(() => {
    const name = this.subject().name;
    return name === 'backup'
      ? 'Saved. It holds from the next backup on.'
      : `Saved. It holds for the ${name.startsWith('flow:') ? 'items accepted' : 'tasks started'} after it.`;
  });
  protected readonly label = (key: string) => labelOf(key, this.subject().name);
  protected readonly number = numberOf;
  protected readonly numberText = textOf;
  protected readonly alone = alone;
  protected readonly time = timeOf;
  protected readonly clock = clockOf;
  protected readonly fieldOf = (message: string) => refusedKey(this.subject().keys, message);

  /** The amounts that were typed in a way the number input reads as another one. */
  private readonly odd = new Set<string>();
  /** Set while what is sent is a removal, which leaves what was typed. */
  private removal: { revision: number; conflict: boolean } | null = null;
  private answeredRevision = 0;

  discard(): void {
    this.odd.clear();
    this.form.reset();
    this.form.clear();
  }

  /** What a field holds: what was typed, else the set value; empty for a default. */
  protected text(key: ReadLimitKey): string {
    const typed = this.form.draft().edits[key.key];
    return typed ?? setText(this.value(), key.key) ?? '';
  }

  protected standard(key: ReadLimitKey) {
    return inherited(key.default || 'not set');
  }

  protected shown(key: ReadLimitKey): string {
    return inForce(this.value(), key) || 'Not set';
  }

  protected hint(key: ReadLimitKey): string {
    if (key.unused) {
      return 'Set in the store, but the flow of the policy does not know it, so it has no effect. No change can be saved until it is removed.';
    }
    const form: Partial<Record<ReadLimitKey['kind'], string>> = {
      amount: 'An amount with a point, such as 12.50.',
      time: 'In the time zone below.',
    };
    return key.key === 'warn_after' ? 'A duration, such as 26h.' : (form[key.kind] ?? '');
  }

  protected choices(key: ReadLimitKey) {
    return [{ value: key.choice!, label: key.choice! }];
  }

  protected edit(key: string, text: string): void {
    const edits = { ...this.form.draft().edits, [key]: text };
    this.form.edit({ edits });
  }

  protected typed(key: string, raw: string, field: HxInputNumber): void {
    const odd = !/^\s*\d*(\.\d*)?\s*$/.test(raw);
    if (odd) {
      // The input has made another number of it; it does not show what was not typed.
      field.value.set(null);
      this.odd.add(key);
      this.edit(key, notAnAmount);
    } else {
      this.odd.delete(key);
    }
  }

  protected picked(key: string, amount: number | null): void {
    // Taking the number away for an odd text counts as a number the input made.
    if (amount === null && this.odd.has(key)) {
      return;
    }
    this.odd.delete(key);
    this.edit(key, textOf(amount));
  }

  protected submit(): void {
    if (this.save().sending()) {
      return;
    }
    this.removal = null;
    const { keys } = this.subject();
    const { edits } = this.form.draft();
    const result = changed(this.value(), keys, edits);
    if ('errors' in result) {
      this.form.show(result.errors);
    } else if (JSON.stringify(result.value) === JSON.stringify(this.value())) {
      this.form.show({ '': 'Nothing is changed.' });
    } else {
      // After a change by someone else, what was typed is put on their value, not on the old one.
      this.save().ask(result.value, (current) => {
        const again = changed(current as LimitsValue, keys, edits);
        return 'value' in again ? again.value : result.value;
      });
    }
  }

  /** Takes out the keys that the flow does not know; they have no field to reset. */
  protected removeUnused(): void {
    if (this.save().sending()) {
      return;
    }
    const keys = this.unused();
    const removal = { revision: this.subject().revision, conflict: false };
    this.removal = removal;
    this.save().ask(without(this.value(), ...keys), (current) => {
      removal.conflict = true;
      return without(current as LimitsValue, ...keys);
    });
  }

  protected take(setting: ReadSetting): void {
    this.answeredRevision = setting.revision;
    this.answered.emit(setting);
  }

  protected saved(): void {
    if (!this.removal) {
      this.discard();
      return;
    }
    this.form.clear();
    // After a change by someone else, what was typed stays marked as older than the setting.
    if (!this.removal.conflict) {
      this.form.seen(this.removal.revision, this.answeredRevision);
    }
  }
}
