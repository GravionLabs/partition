import {
  ChangeDetectionStrategy,
  Component,
  computed,
  inject,
  input,
  output,
  signal,
  viewChild,
} from '@angular/core';
import { FormsModule } from '@angular/forms';
import { alone } from './field-error';
import { columnStyles } from './form-columns';
import { HxButton, HxField, HxForm, HxInput, HxSelect } from '@gravionlabs/helix-ui';
import type { ReadSetting, ReadWorker } from '../data/read';
import { StateStore } from '../data/state.store';
import { DocLink } from '../doc-link';
import { rowStyles } from './setting-form';
import { type Refusal, SettingSave } from './setting-save';
import {
  builtInTier,
  type Choice,
  chosenTiers,
  type TierField,
  type TierRow,
  tierRows,
  type Tiers,
  tierText,
} from './tier-values';
import {
  appliesTier,
  builtInSource,
  changed,
  heldHint,
  hiddenDefaultHint,
  type OwnValues,
  ownLine,
  unsetHint,
  type WorkerValues,
  workerNotes,
} from './worker-values';

const fields: { field: TierField; label: string }[] = [
  { field: 'model', label: 'Model' },
  { field: 'effort', label: 'Effort' },
];

/**
 * The model and effort per harness and tier of one worker, or without a worker the defaults, and
 * the form that changes them.
 */
@Component({
  selector: 'app-worker-tiers',
  imports: [FormsModule, DocLink, HxButton, HxField, HxForm, HxInput, HxSelect, SettingSave],
  changeDetection: ChangeDetectionStrategy.OnPush,
  styles: [
    rowStyles,
    columnStyles,
    `
      h3 {
        font-size: inherit;
        margin: var(--h-space-3) 0 0;
      }
      hx-field {
        max-width: 100%;
      }
      input,
      hx-select {
        box-sizing: border-box;
        width: 100%;
        max-width: 100%;
      }
      .own {
        margin: var(--h-space-1) 0 0;
        overflow-wrap: anywhere;
      }
      .applied {
        font-weight: 600;
        overflow-wrap: anywhere;
      }
    `,
  ],
  template: `
    <h3>Models</h3>
    @for (line of refused(); track $index) {
      <p class="applied">{{ line }}</p>
    }
    @if (rows().length) {
      <form
        hxForm
        [attr.aria-label]="formName()"
        novalidate
        (submit)="$event.preventDefault(); submit()"
      >
        @for (row of rows(); track row.harness + ' ' + row.tier) {
          <div class="columns">
            @for (f of fields; track f.field) {
              <hx-field
                [label]="f.label + ' of ' + row.harness + ', tier ' + row.tier"
                [hint]="mayChange() && !isOwn(row, f.field) ? undefined : hint(row, f.field)"
                [inherited]="inherited(row, f.field)"
                [inheritedMessage]="
                  isOwn(row, f.field) ? 'Without a value of its own: {0} ({1})' : hint(row, f.field)
                "
                [group]="!mayChange()"
              >
                @if (mayChange() && f.field === 'model') {
                  <input
                    hx-input
                    autocomplete="off"
                    spellcheck="false"
                    [id]="'model-' + row.harness + '-' + row.tier"
                    [attr.aria-label]="'Model of ' + row.harness + ', tier ' + row.tier"
                    [ngModel]="value(row, 'model')"
                    [ngModelOptions]="alone"
                    (ngModelChange)="choose(row, 'model', $event ?? '')"
                  />
                } @else if (mayChange()) {
                  <hx-select
                    [inputId]="f.field + '-' + row.harness + '-' + row.tier"
                    [ariaLabel]="f.label + ' of ' + row.harness + ', tier ' + row.tier"
                    optionLabel="label"
                    optionValue="value"
                    [options]="options(row)"
                    [ngModel]="value(row, f.field)"
                    [ngModelOptions]="alone"
                    (ngModelChange)="choose(row, f.field, $event ?? '')"
                  />
                } @else {
                  <p>
                    {{ own()?.[row.harness]?.[row.tier]?.[f.field] ?? 'Not set here' }}
                  </p>
                }
                @if (others(row, f.field); as line) {
                  <p class="own">{{ line }}</p>
                }
              </hx-field>
            }
          </div>
        }
        @if (error()) {
          <p class="error" role="alert">{{ error() }}</p>
        }
        @if (mayChange()) {
          <div class="actions">
            <button hx-button type="submit" [loading]="sending()">Change models</button>
          </div>
        }
      </form>
    } @else {
      <p>
        {{ name() ? 'The worker names' : 'No worker names' }} no harness whose model and effort the
        settings change. See the
        <app-doc-link
          name="docs/worker.md"
          section="model-and-effort"
          label="documentation of models"
        />.
      </p>
    }
    <app-setting-save
      [subject]="subject()"
      [setting]="setting()"
      [notes]="notes"
      [fieldOf]="fieldOf"
      done="Saved. A worker applies it from its next exchange on; running sessions keep what they have."
      (answered)="take($event)"
      (saved)="choices.set([])"
      (refused)="refuse($event)"
    />
  `,
})
export class WorkerTiers {
  private readonly store = inject(StateStore);

  readonly setting = input.required<ReadSetting>();
  /** The worker as `user / name`; `''` for the defaults. */
  readonly name = input('');
  readonly worker = input<ReadWorker | undefined>(undefined);
  /** The defaults for all; undefined when the person is not shown them. */
  readonly defaults = input<WorkerValues | null | undefined>(undefined);
  /** For the defaults: every worker with its own values. */
  readonly workers = input<OwnValues[]>([]);
  readonly mayChange = input.required<boolean>();
  readonly answered = output<ReadSetting>();

  private readonly save = viewChild.required(SettingSave);
  protected readonly fields = fields;
  protected readonly alone = alone;
  /** What was chosen and is not saved. */
  protected readonly choices = signal<Choice[]>([]);
  protected readonly error = signal('');
  protected readonly sending = computed(() => this.save().sending());
  protected readonly fieldOf = () => '';

  protected readonly own = computed(() => (this.setting().value as WorkerValues | null)?.tiers);
  private readonly next = computed<Tiers | undefined>(() =>
    chosenTiers(this.own(), this.choices()),
  );
  protected readonly subject = computed(() =>
    this.name() ? `the models of ${this.name()}` : 'the models of all workers',
  );
  protected readonly formName = computed(() =>
    this.name() ? `Models of ${this.name()}` : 'Models of all workers',
  );
  protected readonly rows = computed(() => {
    const offered = this.name()
      ? (this.worker()?.harnesses ?? [])
      : (this.store.state()?.workers ?? []).flatMap((w) => w.harnesses ?? []);
    return tierRows(offered, this.own(), this.defaults()?.tiers);
  });
  protected readonly refused = computed(() => {
    const worker = this.worker();
    const earlier = worker?.settings_current === false ? ' (of earlier settings)' : '';
    return (worker?.refused_settings ?? [])
      .filter((r) => r.key === 'tiers')
      .map((r) => `The worker refused${earlier}: ${r.reason}.`);
  });

  /** Whether something is chosen that is neither saved nor on its way. */
  dirty(): boolean {
    const chosen = this.choices().length > 0;
    return chosen && !this.sending() && JSON.stringify(this.next()) !== JSON.stringify(this.own());
  }

  discard(): void {
    this.choices.set([]);
    this.error.set('');
  }

  protected value(row: TierRow, field: TierField): string {
    return this.next()?.[row.harness]?.[row.tier]?.[field] ?? '';
  }

  /** The efforts the harness knows; one set before that it does not know can only be left. */
  protected options(row: TierRow): { label: string; value: string }[] {
    return row.efforts.map((value) => ({ label: value, value }));
  }

  /** The workers a default of a tier does not hold for. */
  protected others({ harness, tier }: TierRow, field: TierField): string {
    return ownLine(this.workers(), (values) => values.tiers?.[harness]?.[tier]?.[field]);
  }

  protected isOwn(row: TierRow, field: TierField): boolean {
    return !!this.own()?.[row.harness]?.[row.tier]?.[field];
  }

  protected inherited(row: TierRow, field: TierField): { value: string; source: string } {
    const defaults = this.defaults();
    if (this.name() && defaults === undefined) {
      return {
        value: 'the default for all workers, else the built-in one',
        source: 'not shown',
      };
    }
    const held = this.name() && defaults?.tiers?.[row.harness]?.[row.tier]?.[field];
    return held
      ? { value: held, source: 'defaults for all workers' }
      : { value: this.builtIn(row, field), source: builtInSource };
  }

  /** What holds where neither the worker nor the defaults have a value. */
  private builtIn({ harness, tier }: TierRow, field: TierField): string {
    const model =
      this.own()?.[harness]?.[tier]?.model ?? this.defaults()?.tiers?.[harness]?.[tier]?.model;
    return builtInTier(harness, tier, field, !!model);
  }

  protected hint(row: TierRow, field: TierField): string {
    const own = this.own()?.[row.harness]?.[row.tier]?.[field];
    const known = (value: string) => field === 'model' || row.efforts.includes(value);
    const left = (value: string) => (known(value) ? '' : ', which is not offered');
    // A value the field offers stands there, so the text does not repeat it.
    const apart = own && !known(own) ? own : '';
    if (!this.name()) {
      return own
        ? `Default for all workers${apart && `: ${apart}`}${left(own)}`
        : unsetHint(undefined, this.builtIn(row, field));
    }
    const worker = this.worker();
    const tier = appliesTier(worker, row.harness, row.tier, field);
    const applied = (value: string) => (known(value) || !worker ? tier : false);
    if (own) {
      return `${heldHint(apart, 'own value of the worker', applied(own))}${left(own)}`;
    }
    const defaults = this.defaults();
    if (defaults === undefined) {
      return hiddenDefaultHint(worker, tier);
    }
    const held = defaults?.tiers?.[row.harness]?.[row.tier]?.[field];
    return held
      ? heldHint(tierText({ [field]: held }), 'from the defaults for all workers', applied(held))
      : unsetHint(worker, this.builtIn(row, field));
  }

  protected choose(row: TierRow, field: TierField, value: string): void {
    const { harness, tier } = row;
    value = value.trim();
    this.choices.update((all) => [
      ...all.filter((c) => c.harness !== harness || c.tier !== tier || c.field !== field),
      { harness, tier, field, value },
    ]);
    this.error.set('');
  }

  protected readonly notes = (current: unknown, next: unknown) =>
    workerNotes(current, next, this.name() ? undefined : []);

  protected submit(): void {
    const save = this.save();
    if (save.sending()) {
      return;
    }
    if (JSON.stringify(this.next()) === JSON.stringify(this.own())) {
      this.error.set('Nothing is changed yet.');
      return;
    }
    const choices = this.choices();
    const over = (current: unknown) =>
      changed(current, {
        tiers: chosenTiers((current as WorkerValues | null)?.tiers, choices),
      });
    save.ask(over(this.setting().value), over);
  }

  protected take(setting: ReadSetting): void {
    this.answered.emit(setting);
  }

  protected refuse({ message }: Refusal): void {
    this.error.set(message);
  }
}
