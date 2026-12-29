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
  HxCheckbox,
  HxField,
  HxForm,
  HxInputNumber,
  HxSelect,
  HxTable,
  HxTimePicker,
} from '@gravionlabs/helix-ui';
import { columnStyles } from './form-columns';
import { TimePickerRole } from './time-picker-role';
import { clockOf, endOf, numberOf, textOf, timeOf, zonesFor } from './controls';
import type { ReadSetting } from '../data/read';
import { injectForm, recheck, rowStyles } from './setting-form';
import { SettingSave } from './setting-save';
import {
  days,
  describe,
  emptyEntry,
  type EntryDraft,
  type Schedule,
  scheduleDraft,
  scheduleValue,
} from './values';

/** Changes or removes the schedule of one worker. */
@Component({
  selector: 'app-schedule-form',
  imports: [
    HxButton,
    HxCheckbox,
    HxField,
    HxForm,
    HxInputNumber,
    HxSelect,
    HxTable,
    HxTimePicker,
    TimePickerRole,
    SettingSave,
  ],
  changeDetection: ChangeDetectionStrategy.OnPush,
  styles: [
    rowStyles,
    columnStyles,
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
      hx-input-number,
      hx-time-picker {
        width: 6.5rem;
        max-width: 100%;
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
      hxForm
      (focusout)="leave()"
      [attr.aria-label]="'Schedule of ' + worker()"
      novalidate
      (submit)="$event.preventDefault(); submit()"
    >
      @if (form.stale()) {
        <p role="status">
          The setting changed while you were typing. It is now: {{ current() }}
        </p>
      }
      @if (filled()) {
        <div class="columns">
          <hx-field label="Time zone" [error]="form.errors()['timeZone']">
            <hx-select
              filter
              [inputId]="'schedule-zone-' + worker()"
              optionLabel="label"
              optionValue="value"
              [options]="zones()"
              [value]="form.draft().timeZone"
              (valueChange)="form.edit({ timeZone: $any($event) })"
            />
          </hx-field>
        </div>
      }
      @if (form.draft().entries.length) {
        <table hx-table size="small" aria-label="Entries">
          <thead>
            <tr>
              <th scope="col">Days</th>
              <th scope="col">From</th>
              <th scope="col">To (00:00 ends the day)</th>
              <th scope="col">Slots</th>
              <th scope="col">Remove</th>
            </tr>
          </thead>
          <tbody>
            @for (entry of form.draft().entries; track $index; let i = $index) {
              <tr class="entry">
                <td data-label="Days">
                  <hx-field group [error]="form.errors()[i + '.days']">
                    <span class="days" role="group" [attr.aria-label]="'Days, entry ' + (i + 1)">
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
                </td>
                <td data-label="From">
                  <hx-field [error]="form.errors()[i + '.from']">
                    <hx-time-picker
                      appTimePickerRole
                      name="from"
                      [ariaLabel]="'From, entry ' + (i + 1)"
                      [value]="time(entry.from)"
                      (valueChange)="set(i, { from: clock($event) })"
                    />
                  </hx-field>
                </td>
                <td data-label="To (00:00 ends the day)">
                  <hx-field [error]="form.errors()[i + '.to']">
                    <!-- The picker knows no 24:00, which a person may still type. -->
                    <hx-time-picker
                      appTimePickerRole
                      name="to"
                      [ariaLabel]="'To, entry ' + (i + 1)"
                      [value]="time(entry.to)"
                      (input)="typedEnd(i, $any($event.target).value)"
                      (valueChange)="set(i, { to: end($event) })"
                    />
                  </hx-field>
                </td>
                <td data-label="Slots">
                  <hx-field [error]="form.errors()[i + '.slots']">
                    <hx-input-number
                      name="slots"
                      [min]="0"
                      [maxFractionDigits]="0"
                      [useGrouping]="false"
                      [ariaLabel]="'Slots, entry ' + (i + 1)"
                      [value]="number(entry.slots)"
                      (valueChange)="set(i, { slots: slotsText($event) })"
                    />
                  </hx-field>
                </td>
                <td>
                  <button
                    hx-button
                    variant="text"
                    severity="danger"
                    size="small"
                    type="button"
                    [attr.aria-label]="'Remove entry ' + (i + 1)"
                    (click)="removeEntry(i)"
                  >
                    Remove
                  </button>
                </td>
              </tr>
              @if (form.errors()[i + '.entry']; as message) {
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
      @if (form.errors()['']; as message) {
        <p class="error" role="alert">{{ message }}</p>
      }
      <div class="actions">
        <button hx-button severity="secondary" type="button" (click)="addEntry()">Add entry</button>
        @if (filled()) {
          <button hx-button type="submit" [loading]="save().sending()">Change schedule</button>
        }
        @if (setting().value) {
          <button hx-button variant="outlined" severity="danger" type="button" (click)="remove()">
            Remove schedule
          </button>
        }
      </div>
    </form>
    <app-setting-save
      [subject]="'the schedule of ' + worker()"
      removes="schedule"
      [setting]="setting()"
      (answered)="answered.emit($event)"
      (saved)="saved()"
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

  /** The parts have commas of their own, as in `Mon, Tue`. */
  protected readonly current = computed(() =>
    describe(this.setting().name, this.setting().value).join('; '),
  );

  /** A new schedule without an entry shows no more than the button that adds one. */
  protected readonly filled = computed(
    () => !!this.setting().value || this.form.draft().entries.length > 0,
  );

  private readonly hxForm = viewChild.required(HxForm);
  protected readonly zones = zonesFor(() => this.form.draft().timeZone);
  protected readonly time = timeOf;
  protected readonly clock = clockOf;
  protected readonly end = endOf;
  protected readonly number = numberOf;
  protected readonly slotsText = textOf;

  /** Whether something is typed that is neither saved nor on its way. */
  dirty(): boolean {
    const from = scheduleDraft(this.form.from() as Schedule | null, this.timeZone());
    return !this.save().sending() && JSON.stringify(from) !== JSON.stringify(this.form.draft());
  }

  discard(): void {
    this.saved();
  }

  protected typedEnd(index: number, raw: string): void {
    if (raw.trim() === '24:00') {
      this.set(index, { to: '24:00' });
    }
  }

  protected leave(): void {
    const result = scheduleValue(this.form.draft());
    recheck(this.hxForm().submitted(), 'errors' in result ? result.errors : {}, this.form.errors);
  }

  protected saved(): void {
    this.form.reset();
    this.hxForm().reset();
  }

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
    this.form.edit({
      entries: this.form.draft().entries.filter((_, i) => i !== index),
    });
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
