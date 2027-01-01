import { NgTemplateOutlet } from '@angular/common';
import {
  ChangeDetectionStrategy,
  Component,
  computed,
  input,
  output,
  signal,
  viewChild,
} from '@angular/core';
import { FormsModule } from '@angular/forms';
import {
  HxButton,
  HxField,
  HxForm,
  HxInput,
  HxInputNumber,
  HxSelectButton,
} from '@gravionlabs/helix-ui';
import type { ReadListedSetting } from '../data/read-key-set';
import { Ago } from '../room/ago';
import { injectNow } from '../room/page';
import { CompareLink } from './compare-link';
import { alone, FieldError } from './field-error';
import { columnStyles } from './form-columns';
import type { ReadSetting, ReadWorker } from '../data/read';
import { numberOf, textOf } from './controls';
import { injectInvalidFocus, recheck, rowStyles } from './setting-form';
import { type Refusal, SettingSave } from './setting-save';
import { slotCount } from './slots';
import type { FieldErrors } from './values';
import {
  applies,
  changed,
  type Changes,
  changesOf,
  heldHint,
  hiddenDefaultHint,
  inheritedOf,
  ownLine,
  type OwnValues,
  readable,
  refusedKey,
  unsetHint,
  unsetSlotsHint,
  type WorkerDraft,
  workerDraft,
  type WorkerKey,
  workerKeys,
  workerNotes,
  type WorkerValues,
  isSwitch,
} from './worker-values';

interface Row {
  key: WorkerKey;
  label: string;
  /** Whether the value is a default or one of its own, and what it is. */
  hint: string;
  help: string;
  set: boolean;
  /** What holds without a value of its own. */
  inherited: { value: string; source: string };
  /** What the worker says about it, as long as that differs from what is set. */
  applied: string[];
  /** Of the defaults: the workers the default does not hold for. */
  own: string;
}

/**
 * The settings of one worker, or without a worker the defaults for all of them: what is set, where
 * it comes from, what the worker applies, and the form that changes it.
 */
@Component({
  selector: 'app-worker-settings',
  imports: [
    Ago,
    CompareLink,
    FormsModule,
    FieldError,
    HxButton,
    HxField,
    HxForm,
    HxInput,
    HxInputNumber,
    HxSelectButton,
    NgTemplateOutlet,
    SettingSave,
  ],
  changeDetection: ChangeDetectionStrategy.OnPush,
  styles: [
    rowStyles,
    columnStyles,
    `
      /* The fields stand in a form, or for a reader alone. */
      input,
      textarea {
        box-sizing: border-box;
        width: 100%;
        max-width: 100%;
      }
      .applied {
        margin: var(--h-space-1) 0 0;
        font-weight: 600;
        overflow-wrap: anywhere;
      }
      .own {
        margin: var(--h-space-1) 0 0;
        overflow-wrap: anywhere;
      }
      .value {
        margin: 0;
        white-space: pre-line;
        overflow-wrap: anywhere;
      }
    `,
  ],
  template: `
    @for (line of general(); track $index) {
      <p role="status">{{ line }}</p>
    }
    @if (mayChange()) {
      <form
        hxForm
        [attr.aria-label]="formName()"
        novalidate
        (focusout)="leave()"
        (submit)="$event.preventDefault(); submit()"
      >
        <!-- With the injector of this place, so that each field knows its form. -->
        <ng-container [ngTemplateOutlet]="fields" ngTemplateOutletInjector="outlet" />
      </form>
    } @else {
      <ng-container [ngTemplateOutlet]="fields" />
    }
    <ng-template #fields>
      @if (stale()) {
        <p role="status">The setting changed while you were typing.</p>
      }
      <div class="columns">
        @for (row of rows(); track row.key) {
          <hx-field
            [class.wide]="row.key === 'shares'"
            [label]="row.label"
            [hint]="mayChange() && !row.set ? row.help : row.hint + '. ' + row.help"
            [inherited]="row.inherited"
            [inheritedMessage]="row.set ? 'Without a value of its own: {0} ({1})' : row.hint"
            [error]="errors()[row.key]"
            [group]="!mayChange() || isSwitch(row.key)"
          >
            @if (!mayChange()) {
              <p class="value">{{ text(row.key) || 'Not set here' }}</p>
            } @else if (isSwitch(row.key)) {
              <hx-select-button
                [ariaLabel]="row.label"
                [options]="onOffOptions"
                optionLabel="label"
                optionValue="value"
                [ngModel]="draft()[row.key]"
                [ngModelOptions]="alone"
                [appFieldError]="errors()[row.key]"
                (ngModelChange)="edit(row.key, $event ?? '')"
              />
            } @else if (row.key === 'shares') {
              <textarea
                hx-input
                rows="3"
                [attr.name]="row.key"
                [attr.aria-label]="row.label"
                [ngModel]="draft()[row.key]"
                [ngModelOptions]="alone"
                [appFieldError]="errors()[row.key]"
                (ngModelChange)="edit(row.key, $event ?? '')"
              ></textarea>
            } @else if (row.key === 'slots') {
              <hx-input-number
                name="slots"
                [ariaLabel]="row.label"
                [min]="1"
                [maxFractionDigits]="0"
                [useGrouping]="false"
                [ngModel]="number(draft().slots)"
                [ngModelOptions]="alone"
                [appFieldError]="errors()[row.key]"
                (ngModelChange)="edit('slots', asText($event))"
              />
            } @else {
              <input
                hx-input
                autocomplete="off"
                [attr.name]="row.key"
                [attr.aria-label]="row.label"
                [ngModel]="draft()[row.key]"
                [ngModelOptions]="alone"
                [appFieldError]="errors()[row.key]"
                (ngModelChange)="edit(row.key, $event ?? '')"
              />
            }
            @for (line of row.applied; track $index) {
              <p class="applied">{{ line }}</p>
            }
            @if (row.own) {
              <p class="own">{{ row.own }}</p>
            }
            @if (row.key === 'lean_sessions') {
              @if (leanSet(); as set) {
                <p class="source">Set by {{ set.by }}, <app-ago [at]="set.at" [now]="now()" /></p>
              }
              <app-compare-link setting="lean_sessions" [changedAt]="leanSet()?.at" />
            }
          </hx-field>
        }
      </div>
      @if (errors()['']; as message) {
        <p class="error" role="alert">{{ message }}</p>
      }
      @if (mayChange()) {
        <div class="actions">
          <button hx-button type="submit" [loading]="sending()">
            {{ name() ? 'Change settings' : 'Change defaults' }}
          </button>
        </div>
      }
    </ng-template>
    @if (why()) {
      <p>{{ why() }}</p>
    }
    <app-setting-save
      [subject]="name() ? 'the settings of ' + name() : 'the defaults of all workers'"
      [setting]="setting()"
      [notes]="notes"
      [fieldOf]="fieldOf"
      done="Saved. A worker applies it from its next exchange on; running sessions keep what they have."
      (answered)="take($event)"
      (saved)="saved()"
      (refused)="refused($event)"
    />
  `,
})
export class WorkerSettings {
  /** The setting of this worker, or that of the defaults. */
  readonly setting = input.required<ReadSetting>();
  /** The worker as `user / name`; `''` for the defaults. */
  readonly name = input('');
  /** The defaults for all; undefined when the person is not shown them. */
  readonly defaults = input<WorkerValues | null | undefined>(undefined);
  /** The worker of the state. */
  readonly worker = input<ReadWorker | undefined>(undefined);
  /** For the defaults: every worker with its own values. */
  readonly workers = input<OwnValues[] | undefined>(undefined);
  readonly mayChange = input.required<boolean>();
  /** Why the person may not change them. */
  readonly why = input('');
  readonly answered = output<ReadSetting>();

  private readonly save = viewChild.required(SettingSave);
  private readonly focusInvalid = injectInvalidFocus();
  /** What was typed and is not saved, by key, and the revision it was typed at. */
  private readonly typed = signal<Partial<WorkerDraft>>({});
  private readonly typedAt = signal(0);
  /** The keys of the change on its way. */
  private sent: string[] = [];
  /** The revision the last change of this form made. */
  private made = 0;
  protected readonly errors = signal<FieldErrors>({});
  protected readonly sending = computed(() => this.save().sending());
  protected readonly now = injectNow();
  protected readonly leanSet = computed(
    () => (this.setting() as ReadListedSetting).lean_sessions_set,
  );
  protected readonly alone = alone;
  protected readonly isSwitch = isSwitch;
  protected readonly onOffOptions = [
    { label: 'On', value: 'true' },
    { label: 'Off', value: 'false' },
  ];
  protected readonly fieldOf = refusedKey;

  private readonly own = computed(() => (this.setting().value ?? {}) as WorkerValues);
  protected readonly draft = computed<WorkerDraft>(() => ({
    ...workerDraft(this.own()),
    ...this.typed(),
  }));
  protected readonly stale = computed(
    () => Object.keys(this.typed()).length > 0 && this.typedAt() !== this.setting().revision,
  );
  protected readonly formName = computed(() =>
    this.name() ? `Settings of ${this.name()}` : 'Defaults of all workers',
  );

  /** What holds for the whole worker. */
  protected readonly general = computed(() => {
    const worker = this.worker();
    if (!worker) {
      return [];
    }
    if (!worker.follows_settings) {
      return [
        'This worker does not say that it follows settings of the dispatcher, so only its worker.yaml counts.',
      ];
    }
    return worker.settings_current === false
      ? ['The worker has not applied the latest settings yet.']
      : [];
  });

  protected readonly rows = computed<Row[]>(() =>
    workerKeys.map(({ key, label, help }) => {
      const set = this.own()[key] !== undefined;
      return {
        key,
        label,
        help,
        set,
        hint: this.hint(key, set),
        inherited: inheritedOf(key, this.name(), this.defaults()),
        applied: this.applied(key),
        own: ownLine(this.workers() ?? [], (values) => values[key]),
      };
    }),
  );

  /** What is set or else in force, and where it comes from. */
  private hint(key: WorkerKey, set: boolean): string {
    const { value: builtIn } = inheritedOf(key, '', undefined);
    if (!this.name()) {
      return set ? 'Default for all workers' : unsetHint(undefined, builtIn);
    }
    const worker = this.worker();
    if (set) {
      // The value stands in its field.
      const applied = applies(worker, key, this.own()[key]);
      return heldHint('', 'own value of the worker', applied);
    }
    const defaults = this.defaults();
    if (worker && key === 'slots' && defaults?.slots === undefined) {
      return unsetSlotsHint(worker, defaults === undefined);
    }
    if (defaults === undefined) {
      return hiddenDefaultHint(worker, applies(worker, key));
    }
    if (defaults?.[key] === undefined) {
      return unsetHint(worker, builtIn);
    }
    const applied = applies(worker, key, defaults[key]);
    return heldHint(readable(key, defaults), 'from the defaults for all workers', applied);
  }

  private applied(key: WorkerKey): string[] {
    const worker = this.worker();
    if (!worker) {
      return [];
    }
    const set = this.own()[key] ?? this.defaults()?.[key];
    if (!worker.follows_settings) {
      // Beside a number that is set and does not count.
      return key === 'slots' && set !== undefined
        ? [`In force: ${slotCount(worker.slots)}, from worker.yaml`]
        : [];
    }
    const refused = worker.refused_settings?.find((r) => r.key === key);
    // A refusal is of the revision the worker registered, which may no longer be the one that holds.
    const earlier = worker.settings_current === false;
    const lines: string[] = [];
    if (refused) {
      lines.push(
        earlier
          ? `The worker refused a value of earlier settings: ${refused.reason}.`
          : `The worker refused it: ${refused.reason}. It keeps the value before.`,
      );
    }
    // The state says the slots a worker applies; of the other keys only whether it is current.
    if (key === 'slots') {
      if (set !== undefined && set !== worker.slots) {
        lines.push(`The worker applies: ${slotCount(worker.slots)}`);
      }
    } else if (earlier && (set !== undefined || refused)) {
      lines.push('Not applied yet');
    }
    return lines;
  }

  /** Whether something is typed that is neither saved nor on its way. */
  dirty(): boolean {
    const had = workerDraft(this.own());
    const sent = this.sending() ? this.sent : [];
    return Object.entries(this.typed()).some(
      ([key, value]) => value !== had[key as WorkerKey] && !sent.includes(key),
    );
  }

  discard(): void {
    this.typed.set({});
    this.errors.set({});
    this.hxForm()?.reset();
  }

  protected text(key: WorkerKey): string {
    return this.own()[key] === undefined ? '' : readable(key, this.own());
  }

  protected edit(key: WorkerKey, value: string): void {
    if (!Object.keys(this.typed()).length) {
      this.typedAt.set(this.setting().revision);
    }
    this.typed.update((typed) => ({ ...typed, [key]: value }));
    this.errors.set({});
  }

  protected readonly notes = (current: unknown, next: unknown) =>
    workerNotes(current, next, this.name() ? undefined : this.workers());

  private readonly hxForm = viewChild(HxForm);
  protected readonly number = numberOf;
  protected readonly asText = textOf;

  /** What is typed and differs from the setting, as values or what is wrong with it. */
  private checked() {
    // What is as the setting has it is no change.
    const had = workerDraft(this.own());
    const typed = Object.fromEntries(
      Object.entries(this.typed()).filter(([key, value]) => value !== had[key as WorkerKey]),
    );
    return changesOf(typed);
  }

  protected leave(): void {
    const result = this.checked();
    recheck(this.hxForm()?.submitted(), 'errors' in result ? result.errors : {}, this.errors);
  }

  protected submit(): void {
    const result = this.checked();
    if ('errors' in result) {
      this.show(result.errors);
    } else if (!Object.keys(result.changes).length) {
      this.show({ '': 'Nothing is changed yet.' });
    } else {
      this.ask(result.changes);
    }
  }

  private ask(changes: Changes): void {
    const save = this.save();
    if (save.sending()) {
      return;
    }
    this.errors.set({});
    this.sent = Object.keys(changes);
    const over = (current: unknown) => changed(current, changes);
    save.ask(over(this.setting().value), over);
  }

  private show(errors: FieldErrors): void {
    this.errors.set(errors);
    this.focusInvalid();
  }

  protected take(setting: ReadSetting): void {
    this.made = setting.revision;
    this.answered.emit(setting);
  }

  /** What was saved is not typed any more; the rest stays, and the own save makes it not stale. */
  protected saved(): void {
    this.typed.update((typed) =>
      Object.fromEntries(Object.entries(typed).filter(([key]) => !this.sent.includes(key))),
    );
    this.typedAt.set(this.made);
    this.hxForm()?.reset();
  }

  protected refused({ field, message }: Refusal): void {
    // A refusal of a key that has no field here is said below the form.
    const shown = this.rows().some((r) => r.key === field);
    this.show({ [shown ? field : '']: message });
  }
}
