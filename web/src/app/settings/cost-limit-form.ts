import {
  ChangeDetectionStrategy,
  Component,
  input,
  output,
  viewChild,
} from "@angular/core";
import { HxButton, HxField, HxInput } from "@gravionlabs/helix-ui";
import type { ReadSetting } from "../data/read";
import { injectForm, rowStyles } from "./setting-form";
import { SettingSave } from "./setting-save";
import { costDraft, type CostLimit, costValue } from "./values";

/** Changes or removes the cost limit of the day. */
@Component({
  selector: "app-cost-limit-form",
  imports: [HxButton, HxField, HxInput, SettingSave],
  changeDetection: ChangeDetectionStrategy.OnPush,
  styles: rowStyles,
  template: `
    <form
      aria-label="Cost limit of the day"
      novalidate
      (submit)="$event.preventDefault(); submit()"
    >
      @if (form.stale()) {
        <p role="status">
          The setting changed while you were typing. The current value is shown
          above.
        </p>
      }
      <hx-field
        label="Limit in USD a day"
        hint="An amount with a point, such as 12.50"
        [error]="form.errors()['usd']"
      >
        <input
          hx-input
          name="usd"
          inputmode="decimal"
          autocomplete="off"
          [value]="form.draft().usd"
          (input)="form.edit({ usd: $any($event.target).value })"
        />
      </hx-field>
      <hx-field
        label="Time zone of the day"
        hint="A name such as Europe/Berlin or UTC"
        [error]="form.errors()['timeZone']"
      >
        <input
          hx-input
          name="timeZone"
          autocomplete="off"
          [value]="form.draft().timeZone"
          (input)="form.edit({ timeZone: $any($event.target).value })"
        />
      </hx-field>
      @if (form.errors()[""]; as message) {
        <p class="error" role="alert">{{ message }}</p>
      }
      <div class="actions">
        <button hx-button type="submit" [loading]="save().sending()">
          Change limit
        </button>
        @if (setting().value) {
          <button
            hx-button
            type="button"
            severity="secondary"
            (click)="remove()"
          >
            Remove limit
          </button>
        }
      </div>
    </form>
    <app-setting-save
      subject="the cost limit of the day"
      [setting]="setting()"
      (answered)="answered.emit($event)"
      (saved)="form.reset()"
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

  protected submit(): void {
    const result = costValue(this.form.draft());
    if ("errors" in result) {
      this.form.show(result.errors);
    } else {
      this.save().ask(result.value);
    }
  }

  protected remove(): void {
    this.save().ask(null);
  }
}
