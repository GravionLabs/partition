import {
  ChangeDetectionStrategy,
  Component,
  computed,
  input,
  output,
  signal,
  viewChild,
} from '@angular/core';
import { HxButton, HxForm, HxTab, HxTabList, HxTabs } from '@gravionlabs/helix-ui';
import type { ReadRhythm, ReadSetting } from '../data/read';
import { Ago } from '../room/ago';
import {
  describeRepository,
  type Repository,
  repositoryDraft,
  repositoryField,
  rhythmStatus,
  withChanges,
} from './repository';
import { RepositoryAutomation } from './repository-automation';
import { RepositoryBasics } from './repository-basics';
import { RepositoryDelivery } from './repository-delivery';
import {
  type Group,
  groups,
  groupTitle,
  type Section,
  sectionChanges,
  sectionField,
} from './repository-groups';
import { consequences, removal } from './repository-texts';
import type { InstanceLabels } from './labels';
import { formStyles, injectForm } from './setting-form';
import { type Refusal, SettingSave } from './setting-save';

/**
 * The page of one repository: its settings in groups, one of which is seen at a time, each with one
 * form whose fields are saved together. Which group is shown comes from the address.
 */
@Component({
  selector: 'app-repository-settings',
  imports: [
    Ago,
    HxButton,
    HxForm,
    HxTab,
    HxTabList,
    HxTabs,
    RepositoryAutomation,
    RepositoryBasics,
    RepositoryDelivery,
    SettingSave,
  ],
  changeDetection: ChangeDetectionStrategy.OnPush,
  styles: [
    formStyles,
    `
      :host {
        overflow-wrap: anywhere;
        max-width: 60rem;
      }
      h3 {
        margin: var(--h-space-3) 0;
        font-size: var(--h-font-size-md);
      }
      ul {
        margin: 0 0 var(--h-space-2);
        padding: 0;
        list-style: none;
      }
      /* The groups wrap, so that each is seen at 400 px; scroll buttons would cover one. */
      :host ::ng-deep .hx-tab-tabs {
        flex-wrap: wrap;
      }
      /* The danger red of the theme has too little contrast as text on a light page. */
      button[name='remove'] {
        --h-button-outlined-danger-color: var(--h-tag-danger-color);
      }
      form > :is(app-repository-basics, app-repository-delivery, app-repository-automation) {
        align-self: stretch;
      }
      .changed,
      .why {
        color: var(--h-text-muted-color);
      }
    `,
  ],
  template: `
    <p class="changed">
      @if (setting().at; as at) {
        Changed by {{ setting().by }}, <app-ago [at]="at" [now]="now()" />
      }
    </p>
    @if (mayChange()) {
      <hx-tabs [value]="shown()" (valueChange)="pick($event)">
        <hx-tab-list [attr.aria-label]="'Groups of the settings of ' + repo()">
          @for (g of offered(); track g.id) {
            <hx-tab [value]="g.id">{{ g.title }}</hx-tab>
          }
        </hx-tab-list>
        <section
          role="tabpanel"
          [id]="tabs().panelId(shown())"
          [attr.aria-labelledby]="tabs().tabId(shown())"
        >
          <h3>{{ title() }}</h3>
          @if (elsewhere(); as message) {
            <p class="error" role="alert">{{ message }}</p>
          }
          @if (section(); as section) {
            <form
              hxForm
              [attr.aria-label]="title() + ' of ' + repo()"
              novalidate
              (submit)="$event.preventDefault(); submit(section)"
            >
              @if (forms[section].stale()) {
                <div role="status">
                  The setting changed while you were typing. It is now:
                  <ul class="value">
                    @for (line of lines(); track $index) {
                      <li>{{ line }}</li>
                    }
                  </ul>
                </div>
              }
              @switch (section) {
                @case ('disturbances') {
                  <app-repository-automation
                    group="disturbances"
                    [form]="forms.disturbances"
                    [value]="value()"
                  />
                }
                @case ('planning') {
                  <app-repository-automation
                    group="planning"
                    [form]="forms.planning"
                    [value]="value()"
                  />
                }
                @case ('release') {
                  <app-repository-delivery
                    group="release"
                    [form]="forms.release"
                    [value]="value()"
                  />
                }
                @case ('review') {
                  <app-repository-delivery
                    group="review"
                    [form]="forms.review"
                    [value]="value()"
                    [rhythm]="rhythm()"
                  />
                }
                @default {
                  <app-repository-basics
                    [group]="$any(section)"
                    [form]="forms[section]"
                    [repo]="repo()"
                    [value]="value()"
                    [admin]="admin()"
                    [instanceAccept]="instance()?.accept ?? null"
                    [instanceSkip]="instance()?.skip ?? null"
                  />
                }
              }
              @if (forms[section].errors()['']; as message) {
                <p class="error" role="alert">{{ message }}</p>
              }
              <button hx-button type="submit" [loading]="sending()">Save</button>
            </form>
          } @else {
            @for (line of removalText(); track $index) {
              <p class="why">{{ line }}</p>
            }
            @if (removalError(); as message) {
              <p class="error" role="alert">{{ message }}</p>
            }
            <button
              hx-button
              type="button"
              variant="outlined"
              severity="danger"
              name="remove"
              [loading]="removalSending()"
              (click)="remove()"
            >
              Remove
            </button>
          }
        </section>
      </hx-tabs>
      @if (admin()) {
        <app-setting-save
          #removal
          [removing]="true"
          removes="repository"
          [subject]="repo()"
          [key]="'remove ' + repo()"
          [setting]="setting()"
          [notes]="removalText"
          (answered)="answered.emit($event)"
          (refused)="removalError.set($event.message)"
        />
      }
      <app-setting-save
        #change
        [subject]="repo()"
        [setting]="setting()"
        [notes]="notes"
        [fieldOf]="fieldOf"
        done="Saved. It holds at once."
        (answered)="take($event)"
        (saved)="saved()"
        (refused)="refused($event)"
      />
    } @else {
      <ul class="value">
        @for (line of lines(); track $index) {
          <li>{{ line }}</li>
        }
      </ul>
      @for (line of rhythmLines(); track $index) {
        <p class="why">{{ line }}</p>
      }
      <p class="why">Read-only: your account has neither the operator nor the admin role.</p>
    }
  `,
})
export class RepositorySettings {
  readonly setting = input.required<ReadSetting>();
  readonly group = input.required<Group>();
  readonly admin = input.required<boolean>();
  readonly mayChange = input.required<boolean>();
  /** The labels of the instance; null when the person is not shown them. */
  readonly instance = input.required<InstanceLabels | null>();
  readonly now = input.required<number>();
  /** When the dispatcher starts the next review; none without a rhythm that holds. */
  readonly rhythm = input<ReadRhythm>();
  readonly answered = output<ReadSetting>();
  /** The person picked another group; the page names it in the address. */
  readonly picked = output<Group>();

  protected readonly tabs = viewChild.required(HxTabs);
  protected readonly fieldOf = repositoryField;
  /** Not there for who may change nothing, and read before the view is made. */
  protected readonly save = viewChild<SettingSave>('change');
  protected readonly sending = computed(() => this.save()?.sending() ?? false);
  private readonly removeSave = viewChild<SettingSave>('removal');
  protected readonly removalSending = computed(() => this.removeSave()?.sending() ?? false);
  protected readonly removalError = signal('');
  protected readonly repo = computed(() => this.setting().repo!);
  protected readonly value = computed(() => this.setting().value as Repository);
  protected readonly lines = computed(() => describeRepository(this.value()));
  protected readonly rhythmLines = computed(() => rhythmStatus(this.rhythm()));
  protected readonly offered = computed(() =>
    groups.filter((g) => g.id !== 'remove' || this.admin()),
  );
  /** Only an admin is offered Remove; another who names it sees General. */
  protected readonly shown = computed<Group>(() =>
    this.group() === 'remove' && !this.admin() ? 'general' : this.group(),
  );
  protected readonly title = computed(() => groupTitle(this.shown()));
  protected readonly section = computed<Section | null>(() => {
    const shown = this.shown();
    return shown === 'remove' ? null : shown;
  });
  /** What is being sent. */
  private readonly sent = signal<Section>('general');
  /** A refusal that came after the person went to another group. */
  private readonly refusedElsewhere = signal<{
    section: Section;
    message: string;
  } | null>(null);
  protected readonly elsewhere = computed(() => {
    const refused = this.refusedElsewhere();
    return refused && refused.section !== this.section()
      ? `The change of ${groupTitle(refused.section)} was refused: ${refused.message}`
      : '';
  });
  /** The revision the last change of this page made. */
  private made = 0;

  protected readonly forms: Record<Section, ReturnType<typeof this.form>> = {
    general: this.form(),
    intake: this.form(),
    merge: this.form(),
    disturbances: this.form(),
    planning: this.form(),
    release: this.form(),
    review: this.form(),
  };

  /** Whether something is typed in the shown group that is neither saved nor on its way. */
  readonly dirty = computed(() => {
    const section = this.section();
    if (!section || (this.sending() && this.sent() === section)) {
      return false;
    }
    const form = this.forms[section];
    const changes = sectionChanges(section, form.from() as Repository, form.draft());
    return Object.keys(changes).length > 0;
  });

  protected readonly notes = (current: unknown, next: unknown) =>
    consequences(
      this.repo(),
      this.instance()?.accept ?? null,
      current as Repository,
      next as Repository,
    );

  /** What the group says, and what it says again before it asks. */
  protected readonly removalText = () => removal(this.repo());

  /** Drops what is typed in the shown group, before another one is shown. */
  discard(): void {
    const section = this.section();
    if (section && !(this.sending() && this.sent() === section)) {
      this.forms[section].reset();
    }
  }

  /** The tabs took the pick already; they go back until the address names it. */
  protected pick(value: string | null): void {
    if (value && value !== this.shown()) {
      this.tabs().value.set(this.shown());
      this.picked.emit(value as Group);
    }
  }

  protected remove(): void {
    this.removalError.set('');
    this.removeSave()!.ask(null);
  }

  protected submit(section: Section): void {
    const form = this.forms[section];
    const changes = sectionChanges(section, form.from() as Repository, form.draft());
    if (!Object.keys(changes).length) {
      form.show({ '': 'Nothing is changed yet.' });
      return;
    }
    const save = this.save()!;
    if (save.sending()) {
      return;
    }
    // Only what is refused now is marked, so that the focus goes there.
    Object.values(this.forms).forEach((f) => f.clear());
    this.refusedElsewhere.set(null);
    const over = (current: unknown) => withChanges(current as Repository, changes);
    this.sent.set(section);
    save.ask(over(this.value()), over);
  }

  protected take(setting: ReadSetting): void {
    this.made = setting.revision;
    this.answered.emit(setting);
  }

  protected saved(): void {
    this.forms[this.sent()].reset();
    for (const form of Object.values(this.forms)) {
      form.seen(this.made - 1, this.made);
    }
  }

  protected refused(refusal: Refusal): void {
    const sent = this.sent();
    this.forms[sent].refuse({
      ...refusal,
      field: sectionField(sent, refusal.field),
    });
    this.refusedElsewhere.set({ section: sent, message: refusal.message });
  }

  private form() {
    return injectForm(
      () => this.setting(),
      (value) => repositoryDraft(value as Repository),
    );
  }
}
