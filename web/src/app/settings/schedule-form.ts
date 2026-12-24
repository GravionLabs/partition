import {
  ChangeDetectionStrategy,
  Component,
  computed,
  input,
  output,
  viewChild,
} from "@angular/core";
import {
  HxButton,
  HxCheckbox,
  HxField,
  HxInput,
  HxTable,
} from "@gravionlabs/helix-ui";
import type { ReadSetting } from "../data/read";
import { injectForm, rowStyles } from "./setting-form";
import { SettingSave } from "./setting-save";
import {
  days,
  emptyEntry,
  type EntryDraft,
  type Schedule,
  scheduleDraft,
  scheduleValue,
} from "./values";

/** Changes or removes the schedule of one worker. */
@Component({
  selector: "app-schedule-form",
  imports: [HxButton, HxCheckbox, HxField, HxInput, HxTable, SettingSave],
  changeDetection: ChangeDetectionStrategy.OnPush,
  styles: [
    rowStyles,
    `
      :host {
        container-type: inline-size;
      }
      table {
        width: 100%;
        margin: var(--h-space-2) 0;
        /* A word such as Remove is not broken apart. */
        overflow-wrap: normal;
      }
      td {
        vertical-align: top;
      }
      td hx-field {
        padding: 0;
      }
      .days {
        display: flex;
        flex-wrap: wrap;
        gap: var(--h-space-2);
      }
      .days label {
        display: inline-flex;
        align-items: center;
        gap: var(--h-space-1);
      }
      /* With room for it, the days of an entry stay on its line. */
      @container (min-width: 50rem) {
        .days {
          flex-wrap: nowrap;
        }
      }
      /* In a narrow view an entry is a block, and each cell says what it is. */
      @container (max-width: 40rem) {
        table,
        tbody,
        tr,
        td {
          display: block;
        }
        thead {
          display: none;
        }
        td[data-label]::before {
          content: attr(data-label);
          display: block;
          font-weight: 600;
        }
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
          The setting changed while you were typing. The current value is shown
          above.
        </p>
      }
      @if (filled()) {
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
      }
      @if (form.draft().entries.length) {
        <table hx-table size="small" aria-label="Entries">
          <thead>
            <tr>
              <th scope="col">Days</th>
              <th scope="col">From (HH:MM)</th>
              <th scope="col">To (or 24:00)</th>
              <th scope="col">Slots</th>
              <th scope="col">Remove</th>
            </tr>
          </thead>
          <tbody>
            @for (entry of form.draft().entries; track $index; let i = $index) {
              <tr class="entry">
                <td data-label="Days">
                  <hx-field group [error]="form.errors()[i + '.days']">
                    <span
                      class="days"
                      role="group"
                      [attr.aria-label]="'Days, entry ' + (i + 1)"
                    >
                      @for (day of days; track day) {
                        <label>
                          <input
                            hx-checkbox
                            type="checkbox"
                            [attr.data-day]="day"
                            [checked]="entry.days.includes(day)"
                            (change)="
                              toggle(i, day, $any($event.target).checked)
                            "
                          />
                          {{ day }}
                        </label>
                      }
                    </span>
                  </hx-field>
                </td>
                <td data-label="From (HH:MM)">
                  <hx-field [error]="form.errors()[i + '.from']">
                    <input
                      hx-input
                      name="from"
                      [attr.size]="5"
                      autocomplete="off"
                      [attr.aria-label]="'From, entry ' + (i + 1)"
                      [value]="entry.from"
                      (input)="set(i, { from: $any($event.target).value })"
                    />
                  </hx-field>
                </td>
                <td data-label="To (or 24:00)">
                  <hx-field [error]="form.errors()[i + '.to']">
                    <input
                      hx-input
                      name="to"
                      [attr.size]="5"
                      autocomplete="off"
                      [attr.aria-label]="'To, entry ' + (i + 1)"
                      [value]="entry.to"
                      (input)="set(i, { to: $any($event.target).value })"
                    />
                  </hx-field>
                </td>
                <td data-label="Slots">
                  <hx-field [error]="form.errors()[i + '.slots']">
                    <input
                      hx-input
                      name="slots"
                      [attr.size]="3"
                      inputmode="numeric"
                      autocomplete="off"
                      [attr.aria-label]="'Slots, entry ' + (i + 1)"
                      [value]="entry.slots"
                      (input)="set(i, { slots: $any($event.target).value })"
                    />
                  </hx-field>
                </td>
                <td>
                  <button
                    hx-button
                    type="button"
                    variant="text"
                    [attr.aria-label]="'Remove entry ' + (i + 1)"
                    (click)="removeEntry(i)"
                  >
                    Remove
                  </button>
                </td>
              </tr>
              @if (form.errors()[i + ".entry"]; as message) {
                <tr>
                  <td colspan="5">
                    <p class="error" role="alert">{{ message }}</p>
                  </td>
                </tr>
              }
            }
          </tbody>
        </table>
      }
      @if (form.errors()[""]; as message) {
        <p class="error" role="alert">{{ message }}</p>
      }
      <div class="actions">
        <button hx-button type="button" variant="outlined" (click)="addEntry()">
          Add entry
        </button>
        @if (filled()) {
          <button hx-button type="submit" [loading]="save().sending()">
            Change schedule
          </button>
        }
        @if (setting().value) {
          <button
            hx-button
            type="button"
            severity="secondary"
            (click)="remove()"
          >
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

  /** A new schedule without an entry shows no more than the button that adds one. */
  protected readonly filled = computed(
    () => !!this.setting().value || this.form.draft().entries.length > 0,
  );

  protected set(index: number, change: Partial<EntryDraft>): void {
    this.form.edit({
      entries: this.form
        .draft()
        .entries.map((e, i) => (i === index ? { ...e, ...change } : e)),
    });
  }

  protected toggle(index: number, day: string, on: boolean): void {
    const chosen = this.form
      .draft()
      .entries[index].days.filter((d) => d !== day);
    this.set(index, { days: on ? [...chosen, day] : chosen });
  }

  protected addEntry(): void {
    this.form.edit({ entries: [...this.form.draft().entries, emptyEntry()] });
  }

  protected removeEntry(index: number): void {
    this.form.edit({
      entries: this.form.draft().entries.filter((_, i) => i !== index),
    });
  }

  protected submit(): void {
    const result = scheduleValue(this.form.draft());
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
