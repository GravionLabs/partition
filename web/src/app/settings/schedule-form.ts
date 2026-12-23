import { ChangeDetectionStrategy, Component, input, output, viewChild } from '@angular/core';
import { HxButton, HxCheckbox, HxField, HxInput } from '@gravionlabs/helix-ui';
import type { ReadSetting } from '../data/read';
import { formStyles, injectForm } from './setting-form';
import { SettingSave } from './setting-save';
import {
  days,
  emptyEntry,
  type EntryDraft,
  type Schedule,
  scheduleDraft,
  scheduleValue,
} from './values';

/** Changes or removes the schedule of one worker. */
@Component({
  selector: 'app-schedule-form',
  imports: [HxButton, HxCheckbox, HxField, HxInput, SettingSave],
  changeDetection: ChangeDetectionStrategy.OnPush,
  styles: [
    formStyles,
    `
      fieldset {
        display: flex;
        flex-wrap: wrap;
        align-items: flex-start;
        gap: 0.75rem;
        box-sizing: border-box;
        max-width: 100%;
        min-width: 0;
        border: 1px solid var(--h-content-border-color);
        border-radius: var(--h-border-radius-md);
      }
      .days {
        display: flex;
        flex-wrap: wrap;
        gap: 0.75rem;
      }
      .days label {
        display: inline-flex;
        align-items: center;
        gap: 0.25rem;
      }
    `,
  ],
  template: `
    <form
      [attr.aria-label]="'Schedule of ' + worker()"
      novalidate
      (submit)="$event.preventDefault(); submit()"
    >
      @if (form.stale()) {
        <p role="status">
          The setting changed while you were typing. The current value is shown above.
        </p>
      }
      <hx-field
        label="Time zone"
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
      @for (entry of form.draft().entries; track $index; let i = $index) {
        <fieldset>
          <legend>Entry {{ i + 1 }}</legend>
          <hx-field label="Days" group [error]="form.errors()[i + '.days']">
            <span class="days">
              @for (day of days; track day) {
                <label>
                  <input
                    hx-checkbox
                    type="checkbox"
                    [attr.data-day]="day"
                    [checked]="entry.days.includes(day)"
                    (change)="toggle(i, day, $any($event.target).checked)"
                  />
                  {{ day }}
                </label>
              }
            </span>
          </hx-field>
          <hx-field label="From" hint="HH:MM" [error]="form.errors()[i + '.from']">
            <input
              hx-input
              name="from"
              autocomplete="off"
              [value]="entry.from"
              (input)="set(i, { from: $any($event.target).value })"
            />
          </hx-field>
          <hx-field label="To" hint="HH:MM, or 24:00" [error]="form.errors()[i + '.to']">
            <input
              hx-input
              name="to"
              autocomplete="off"
              [value]="entry.to"
              (input)="set(i, { to: $any($event.target).value })"
            />
          </hx-field>
          <hx-field label="Slots" [error]="form.errors()[i + '.slots']">
            <input
              hx-input
              name="slots"
              inputmode="numeric"
              autocomplete="off"
              [value]="entry.slots"
              (input)="set(i, { slots: $any($event.target).value })"
            />
          </hx-field>
          @if (form.errors()[i + '.entry']; as message) {
            <p class="error" role="alert">{{ message }}</p>
          }
          <button
            hx-button
            type="button"
            variant="text"
            [attr.aria-label]="'Remove entry ' + (i + 1)"
            (click)="removeEntry(i)"
          >
            Remove entry
          </button>
        </fieldset>
      }
      @if (form.errors()['']; as message) {
        <p class="error" role="alert">{{ message }}</p>
      }
      <div class="actions">
        <button hx-button type="button" variant="outlined" (click)="addEntry()">Add entry</button>
        <button hx-button type="submit" [loading]="save().sending()">Change schedule</button>
        @if (setting().value) {
          <button hx-button type="button" severity="secondary" (click)="remove()">
            Remove schedule
          </button>
        }
      </div>
    </form>
    <app-setting-save
      [subject]="'the schedule of ' + worker()"
      [setting]="setting()"
      (answered)="answered.emit($event)"
      (saved)="form.reset()"
      (refused)="form.refuse($event)"
    />
  `,
})
export class ScheduleForm {
  readonly setting = input.required<ReadSetting>();
  /** The worker as `user / name`. */
  readonly worker = input.required<string>();
  /** The zone proposed where there is no schedule yet. */
  readonly timeZone = input.required<string>();
  readonly answered = output<ReadSetting>();
  protected readonly days = days;
  protected readonly save = viewChild.required(SettingSave);
  protected readonly form = injectForm(
    () => this.setting(),
    (value) => scheduleDraft(value as Schedule | null, this.timeZone()),
  );

  protected set(index: number, change: Partial<EntryDraft>): void {
    this.form.edit({
      entries: this.form.draft().entries.map((e, i) => (i === index ? { ...e, ...change } : e)),
    });
  }

  protected toggle(index: number, day: string, on: boolean): void {
    const chosen = this.form.draft().entries[index].days.filter((d) => d !== day);
    this.set(index, { days: on ? [...chosen, day] : chosen });
  }

  protected addEntry(): void {
    this.form.edit({ entries: [...this.form.draft().entries, emptyEntry()] });
  }

  protected removeEntry(index: number): void {
    this.form.edit({ entries: this.form.draft().entries.filter((_, i) => i !== index) });
  }

  protected submit(): void {
    const result = scheduleValue(this.form.draft());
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
