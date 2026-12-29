import {
  ChangeDetectionStrategy,
  Component,
  computed,
  input,
  output,
  viewChild,
} from '@angular/core';
import { HxButton, HxForm, HxField, HxInputNumber, HxSelect } from '@gravionlabs/helix-ui';
import { numberOf, textOf, zonesFor } from './controls';
import type { ReadSetting } from '../data/read';
import { columnStyles } from './form-columns';
import { notInField } from './not-in-field';
import { injectForm, recheck, rowStyles } from './setting-form';
import { SettingSave } from './setting-save';
import { costDraft, type CostLimit, costValue, describe } from './values';

/** Changes or removes the cost limit of the day. */
@Component({
  selector: 'app-cost-limit-form',
  imports: [HxButton, HxField, HxForm, HxInputNumber, HxSelect, SettingSave],
  changeDetection: ChangeDetectionStrategy.OnPush,
  styles: [rowStyles, columnStyles],
  template: `
    <form
      hxForm
      (focusout)="leave()"
      aria-label="Cost limit of the day"
      novalidate
      (submit)="$event.preventDefault(); submit()"
    >
      @if (form.stale()) {
        <p role="status">
          The setting changed while you were typing. It is now: {{ current() }}
        </p>
      }
      @for (line of kept(); track line) {
        <p>{{ line }}</p>
      }
      <div class="columns">
        <hx-field
          label="Limit in USD a day"
          hint="An amount with a point, such as 12.50"
          [error]="form.errors()['usd']"
        >
          <!-- In one locale: the amount is written with a point, as the hint says. -->
          <hx-input-number
            name="usd"
            locale="en-US"
            [min]="0"
            [minFractionDigits]="2"
            [maxFractionDigits]="6"
            [useGrouping]="false"
            [value]="number(form.draft().usd)"
            (input)="typed($any($event.target).value)"
            (valueChange)="picked($event)"
          />
        </hx-field>
        <hx-field
          label="Time zone of the day"
          hint="A day of the limit begins at midnight there"
          [error]="form.errors()['timeZone']"
        >
          <hx-select
            filter
            inputId="cost-zone"
            optionLabel="label"
            optionValue="value"
            [options]="zones()"
            [value]="form.draft().timeZone"
            (valueChange)="form.edit({ timeZone: $any($event) })"
          />
        </hx-field>
      </div>
      @if (form.errors()['']; as message) {
        <p class="error" role="alert">{{ message }}</p>
      }
      <div class="actions">
        <button hx-button type="submit" [loading]="save().sending()">Change limit</button>
        @if (setting().value) {
          <button hx-button variant="outlined" severity="danger" type="button" (click)="remove()">
            Remove limit
          </button>
        }
      </div>
    </form>
    <app-setting-save
      subject="the cost limit of the day"
      removes="limit"
      [setting]="setting()"
      (answered)="answered.emit($event)"
      (saved)="saved()"
      (refused)="form.refuse($event)"
    />
  `,
})
export class CostLimitForm {
  readonly setting = input.required<ReadSetting>();
  /** The zone proposed where there is no limit yet. */
  readonly timeZone = input.required<string>();
  readonly answered = output<ReadSetting>();
  protected readonly save = viewChild.required(SettingSave);
  protected readonly form = injectForm(
    () => this.setting(),
    (value) => costDraft(value as CostLimit | null, this.timeZone()),
  );

  private readonly hxForm = viewChild.required(HxForm);
  private readonly amount = viewChild.required(HxInputNumber);
  protected readonly zones = zonesFor(() => this.form.draft().timeZone);
  protected readonly number = numberOf;
  /**
   * Whether the amount was typed in a way the number input would read as another one, such as
   * `12,5` as 125 or `1e3` as 13.
   */
  private odd = false;
  protected readonly kept = computed(() => notInField(this.setting()));
  protected readonly current = computed(() =>
    describe(this.setting().name, this.setting().value).join(', '),
  );

  protected typed(raw: string): void {
    const odd = !/^\s*\d*(\.\d*)?\s*$/.test(raw);
    if (odd) {
      // The input has made another number of it. Without one the field is empty once it is left,
      // and does not show an amount that was not typed.
      this.amount().value.set(null);
      this.form.edit({ usd: '' });
    }
    // Last: taking the number away counts as a number the input made.
    this.odd = odd;
  }

  /** A number the input made; what was typed for it is judged after it. */
  protected picked(amount: number | null): void {
    this.odd = false;
    this.form.edit({ usd: textOf(amount) });
  }

  private checked() {
    return costValue(
      this.odd ? { ...this.form.draft(), usd: 'not as written' } : this.form.draft(),
    );
  }

  protected leave(): void {
    const result = this.checked();
    recheck(this.hxForm().submitted(), 'errors' in result ? result.errors : {}, this.form.errors);
  }

  protected saved(): void {
    this.odd = false;
    this.form.reset();
    this.hxForm().reset();
  }

  protected submit(): void {
    const result = this.checked();
    if ('errors' in result) {
      this.form.show(result.errors);
    } else {
      this.save().ask(result.value);
    }
  }

  protected remove(): void {
    this.save().ask(null);
  }
}
