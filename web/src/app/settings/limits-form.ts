import {
  ChangeDetectionStrategy,
  Component,
  computed,
  input,
  output,
  viewChild,
} from '@angular/core';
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
import { injectForm, rowStyles } from './setting-form';
import { SettingSave } from './setting-save';
import { TimePickerRole } from './time-picker-role';

/**
 * The values of one setting of the limits: each field with the value in force, whether it is a
 * default or who set it, and the button that sets it back. Without the right to change them they
 * are only shown.
 */
@Component({
  selector: 'app-limits-form',
  imports: [
    Ago,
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
      textarea {
        width: 100%;
        max-width: 30rem;
        min-height: 5rem;
      }
      input {
        box-sizing: border-box;
        width: 14rem;
        max-width: 100%;
      }
      .source {
        margin: 0;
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
        @for (key of group.keys; track key.key) {
          <div class="row" [attr.data-key]="key.key">
            @if (!mayChange() || key.unused) {
              <hx-field [label]="label(key.key)" [hint]="hint(key)" group>
                <span class="value">{{ shown(key) }}</span>
              </hx-field>
            } @else {
              <hx-field
                [label]="label(key.key)"
                [hint]="hint(key)"
                [error]="form.errors()[key.key]"
              >
                @switch (key.kind) {
                  @case ('number') {
                    <hx-input-number
                      [attr.name]="key.key"
                      [maxFractionDigits]="0"
                      [useGrouping]="false"
                      [value]="number(text(key))"
                      (valueChange)="edit(key.key, numberText($event))"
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
                      [value]="number(text(key))"
                      (input)="typed(key.key, $any($event.target).value, amount)"
                      (valueChange)="picked(key.key, $event)"
                    />
                  }
                  @case ('time') {
                    <hx-time-picker
                      appTimePickerRole
                      [attr.name]="key.key"
                      [ariaLabel]="label(key.key)"
                      [value]="time(text(key))"
                      (valueChange)="edit(key.key, clock($event))"
                    />
                  }
                  @case ('zone') {
                    <hx-select
                      filter
                      [inputId]="'zone-' + subject().name"
                      optionLabel="label"
                      optionValue="value"
                      [options]="zones()"
                      [value]="text(key)"
                      (valueChange)="edit(key.key, $any($event) ?? '')"
                    />
                  }
                  @case ('choice') {
                    <hx-select
                      [inputId]="key.key + '-' + subject().name"
                      optionLabel="label"
                      optionValue="value"
                      [options]="choices(key)"
                      [value]="text(key) || 'off'"
                      (valueChange)="edit(key.key, $event === 'off' ? '' : $any($event))"
                    />
                  }
                  @case ('list') {
                    <textarea
                      hx-input
                      [name]="key.key"
                      spellcheck="false"
                      [value]="text(key)"
                      (input)="edit(key.key, $any($event.target).value)"
                    ></textarea>
                  }
                  @default {
                    <input
                      hx-input
                      [name]="key.key"
                      autocomplete="off"
                      [value]="text(key)"
                      (input)="edit(key.key, $any($event.target).value)"
                    />
                  }
                }
              </hx-field>
            }
            <p class="source">
              @if (key.by && key.at) {
                Set by {{ key.by }}, <app-ago [at]="key.at" [now]="now()" />
              } @else {
                Default
              }
            </p>
            @if (mayChange() && isSet(key.key)) {
              <button
                hx-button
                variant="text"
                severity="secondary"
                size="small"
                type="button"
                [attr.aria-label]="'Use the default: ' + label(key.key)"
                (click)="setBack(key.key)"
              >
                Use the default
              </button>
            }
          </div>
        }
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
      (answered)="answer($event)"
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
  protected readonly time = timeOf;
  protected readonly clock = clockOf;
  protected readonly fieldOf = (message: string) => refusedKey(this.subject().keys, message);

  /** The amounts that were typed in a way the number input reads as another one. */
  private readonly odd = new Set<string>();
  /** The key that is being set back, and the setting as it was answered last. */
  private settingBack: string | null = null;
  private lastAnswer: ReadSetting | null = null;

  discard(): void {
    this.odd.clear();
    this.form.reset();
    this.form.clear();
  }

  protected text(key: ReadLimitKey): string {
    const typed = this.form.draft().edits[key.key];
    return typed ?? inForce(this.value(), key);
  }

  protected shown(key: ReadLimitKey): string {
    return inForce(this.value(), key).replaceAll('\n', ', ') || 'Not set';
  }

  protected hint(key: ReadLimitKey): string {
    if (key.unused) {
      return 'Set in the store, but the flow of the policy does not know it, so it has no effect.';
    }
    const standard = key.default
      ? `The default is ${key.default}.`
      : 'Without a value nothing holds.';
    const form: Partial<Record<ReadLimitKey['kind'], string>> = {
      list: ' One path per line.',
      amount: ' An amount with a point, such as 12.50.',
      time: ' In the time zone below.',
    };
    const extra = key.key === 'warn_after' ? ' A duration, such as 26h.' : (form[key.kind] ?? '');
    return standard + extra;
  }

  protected choices(key: ReadLimitKey) {
    return [
      { value: 'off', label: 'Not set' },
      { value: key.choice!, label: key.choice! },
    ];
  }

  protected isSet(key: string): boolean {
    return setText(this.value(), key) !== undefined;
  }

  protected edit(key: string, text: string): void {
    // A field that shows the value in force again says nothing new.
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
    const { keys } = this.subject();
    const { edits } = this.form.draft();
    const result = changed(this.value(), keys, edits);
    if ('errors' in result) {
      this.form.show(result.errors);
    } else if (JSON.stringify(result.value) === JSON.stringify(this.value())) {
      this.form.show({ '': 'Nothing is changed.' });
    } else {
      this.settingBack = null;
      // After a change by someone else, what was typed is put on their value, not on the old one.
      this.save().ask(result.value, (current) => {
        const again = changed(current as LimitsValue, keys, edits);
        return 'value' in again ? again.value : result.value;
      });
    }
  }

  protected setBack(key: string): void {
    this.settingBack = key;
    this.save().ask(without(this.value(), key), (current) => without(current as LimitsValue, key));
  }

  protected answer(setting: ReadSetting): void {
    this.lastAnswer = setting;
    this.answered.emit(setting);
  }

  /** What was saved is not typed any more; setting one key back keeps what else was typed. */
  protected saved(): void {
    const key = this.settingBack;
    if (key === null) {
      this.discard();
      return;
    }
    const edits = { ...this.form.draft().edits };
    delete edits[key];
    if (!Object.keys(edits).length) {
      this.form.reset();
      return;
    }
    const before = this.subject().revision;
    this.form.edit({ edits });
    this.form.seen(before, this.lastAnswer?.revision ?? before);
  }
}
