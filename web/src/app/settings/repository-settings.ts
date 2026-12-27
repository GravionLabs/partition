import {
  ChangeDetectionStrategy,
  Component,
  computed,
  input,
  output,
  signal,
  viewChild,
} from '@angular/core';
import { NgTemplateOutlet } from '@angular/common';
import { HxButton, HxCheckbox, HxField, HxInput, HxSwitch } from '@gravionlabs/helix-ui';
import type { ReadRhythm, ReadSetting } from '../data/read';
import { Ago } from '../room/ago';
import {
  consequences,
  describeRepository,
  missing,
  removal,
  type Repository,
  repositoryDraft,
  repositoryField,
  rhythmStatus,
  type Section,
  sectionChanges,
  sectionField,
  switches,
  withChanges,
} from './repository';
import { inForce } from './labels';
import { formStyles, injectForm } from './setting-form';
import { type Refusal, SettingSave } from './setting-save';

/**
 * The content of the dialog of one repository: switching it on or off, and its settings in one
 * form per section, whose fields are saved together.
 */
@Component({
  selector: 'app-repository-settings',
  imports: [Ago, HxButton, HxCheckbox, HxField, HxInput, HxSwitch, NgTemplateOutlet, SettingSave],
  changeDetection: ChangeDetectionStrategy.OnPush,
  styles: [
    formStyles,
    `
      :host {
        overflow-wrap: anywhere;
      }
      section {
        padding: var(--h-space-3) 0;
        border-top: 1px solid var(--h-content-border-color);
      }
      h3 {
        margin: 0 0 var(--h-space-2);
        font-size: var(--h-font-size-md);
      }
      ul {
        margin: 0 0 var(--h-space-2);
        padding: 0;
        list-style: none;
      }
      .changed,
      .why {
        color: var(--h-text-muted-color);
      }
      hx-field,
      input:not([type='checkbox']) {
        width: 100%;
      }
      label {
        display: flex;
        align-items: center;
        gap: var(--h-space-2);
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
      <section>
        <h3>State</h3>
        <label>
          <input
            hx-switch
            type="checkbox"
            role="switch"
            name="on"
            [attr.aria-label]="'Switched on: ' + repo()"
            [checked]="value().on"
            (click)="$event.preventDefault(); turn(!value().on)"
          />
          {{ value().on ? 'Switched on' : 'Switched off' }}
        </label>
        @if (!value().on) {
          <p class="why">{{ missingText() }}</p>
        }
        @if (switchError(); as message) {
          <p class="error" role="alert">{{ message }}</p>
        }
      </section>

      <section>
        <h3>Branch and user</h3>
        @if (admin()) {
          <form
            [attr.aria-label]="'Branch and user of ' + repo()"
            novalidate
            (submit)="$event.preventDefault(); submit('branch')"
          >
            @if (branch.stale()) {
              <ng-container [ngTemplateOutlet]="stale" />
            }
            <hx-field label="Base branch" [error]="branch.errors()['base']">
              <input
                hx-input
                name="base"
                autocomplete="off"
                [value]="branch.draft().base"
                (input)="branch.edit({ base: $any($event.target).value })"
              />
            </hx-field>
            <hx-field label="User" [error]="branch.errors()['user']">
              <input
                hx-input
                name="user"
                autocomplete="off"
                [value]="branch.draft().user"
                (input)="branch.edit({ user: $any($event.target).value })"
              />
            </hx-field>
            @if (branch.errors()['']; as message) {
              <p class="error" role="alert">{{ message }}</p>
            }
            <button hx-button type="submit" severity="secondary" [loading]="sending()">Save branch and user</button>
          </form>
        } @else {
          <ul>
            <li>Base {{ value().base }}</li>
            <li>User {{ value().user }}</li>
          </ul>
          <p class="why">Only an admin changes the base and the user.</p>
        }
      </section>

      <section>
        <h3>Labels</h3>
        <form
          [attr.aria-label]="'Labels of ' + repo()"
          novalidate
          (submit)="$event.preventDefault(); submit('labels')"
        >
          @if (labels.stale()) {
            <ng-container [ngTemplateOutlet]="stale" />
          }
          <hx-field
            label="Accept label"
            hint="Empty is that of the instance"
            [error]="labels.errors()['accept_label']"
          >
            <input
              hx-input
              name="accept_label"
              autocomplete="off"
              [value]="labels.draft().acceptLabel"
              (input)="labels.edit({ acceptLabel: $any($event.target).value })"
            />
          </hx-field>
          <label>
            <input
              hx-checkbox
              type="checkbox"
              name="instance_skip"
              [checked]="labels.draft().instanceSkip"
              (change)="labels.edit({ instanceSkip: $any($event.target).checked })"
            />
            Skip labels of the instance
          </label>
          @if (!labels.draft().instanceSkip) {
            <hx-field
              label="Skip labels"
              hint="Separated by commas; empty skips nothing"
              [error]="labels.errors()['skip_labels']"
            >
              <input
                hx-input
                name="skip_labels"
                autocomplete="off"
                [value]="labels.draft().skipLabels"
                (input)="labels.edit({ skipLabels: $any($event.target).value })"
              />
            </hx-field>
          }
          <hx-field
            label="Plan label"
            hint="Empty is partition:plan"
            [error]="labels.errors()['plan_label']"
          >
            <input
              hx-input
              name="plan_label"
              autocomplete="off"
              [value]="labels.draft().planLabel"
              (input)="labels.edit({ planLabel: $any($event.target).value })"
            />
          </hx-field>
          <hx-field
            label="Refine label"
            hint="Empty is partition:refine"
            [error]="labels.errors()['refine_label']"
          >
            <input
              hx-input
              name="refine_label"
              autocomplete="off"
              [value]="labels.draft().refineLabel"
              (input)="labels.edit({ refineLabel: $any($event.target).value })"
            />
          </hx-field>
          <hx-field
            label="Issues of a refine run"
            hint="1 to 50; empty is 10"
            [error]="labels.errors()['refine_limit']"
          >
            <input
              hx-input
              type="number"
              min="1"
              max="50"
              name="refine_limit"
              [value]="labels.draft().refineLimit"
              (input)="labels.edit({ refineLimit: $any($event.target).value })"
            />
          </hx-field>
          <hx-field
            label="Labels a refine release takes off"
            hint="Separated by commas, such as needs-refinement; empty is none"
            [error]="labels.errors()['refine_clears']"
          >
            <input
              hx-input
              name="refine_clears"
              autocomplete="off"
              [value]="labels.draft().refineClears"
              (input)="labels.edit({ refineClears: $any($event.target).value })"
            />
          </hx-field>
          <hx-field
            label="Open proposals of project reviews"
            hint="1 to 50; empty is 10"
            [error]="labels.errors()['review_proposals_limit']"
          >
            <input
              hx-input
              type="number"
              min="1"
              max="50"
              name="review_proposals_limit"
              [value]="labels.draft().reviewProposalsLimit"
              (input)="labels.edit({ reviewProposalsLimit: $any($event.target).value })"
            />
          </hx-field>
          <hx-field
            label="Items in work"
            hint="0 to 100; with this many in work no new one is started, 0 starts none; empty is no limit"
            [error]="labels.errors()['open_items_limit']"
          >
            <input
              hx-input
              type="number"
              min="0"
              max="100"
              name="open_items_limit"
              [value]="labels.draft().openItemsLimit"
              (input)="labels.edit({ openItemsLimit: $any($event.target).value })"
            />
          </hx-field>
          <hx-field
            label="Refine at"
            hint="A time and a time zone, such as 07:00 Europe/Berlin; empty is none"
            [error]="labels.errors()['refine_at']"
          >
            <input
              hx-input
              name="refine_at"
              autocomplete="off"
              [value]="labels.draft().refineAt"
              (input)="labels.edit({ refineAt: $any($event.target).value })"
            />
          </hx-field>
          @if (labelsInForce(); as names) {
            <p class="why">{{ names }}</p>
          }
          @if (labels.errors()['']; as message) {
            <p class="error" role="alert">{{ message }}</p>
          }
          <button hx-button type="submit" severity="secondary" [loading]="sending()">Save labels</button>
        </form>
      </section>

      <section>
        <h3>Switched on for it</h3>
        <form
          [attr.aria-label]="'Switched on for ' + repo()"
          novalidate
          (submit)="$event.preventDefault(); submit('switched')"
        >
          @if (switched.stale()) {
            <ng-container [ngTemplateOutlet]="stale" />
          }
          @for (s of switches; track s.key) {
            <label>
              <input
                hx-checkbox
                type="checkbox"
                [name]="s.key" [disabled]="s.key === 'sandbox' && !admin()"
                [checked]="switched.draft()[s.key]"
                (change)="toggle(s.key, $any($event.target).checked)"
              />
              {{ s.label }}
            </label>
          }
          @if (switched.errors()['']; as message) {
            <p class="error" role="alert">{{ message }}</p>
          }
          <button hx-button type="submit" severity="secondary" [loading]="sending()">Save switches</button>
        </form>
      </section>

      <section>
        <h3>Release</h3>
        <form
          [attr.aria-label]="'Release of ' + repo()"
          novalidate
          (submit)="$event.preventDefault(); submit('release')"
        >
          @if (release.stale()) {
            <ng-container [ngTemplateOutlet]="stale" />
          }
          <label>
            <input
              hx-checkbox
              type="checkbox"
              name="releases"
              [checked]="release.draft().releases"
              (change)="release.edit({ releases: $any($event.target).checked })"
            />
            Releases
          </label>
          @if (release.draft().releases) {
            <hx-field
              label="Candidate workflow"
              hint="A file name such as candidate.yml; empty takes the commit"
              [error]="release.errors()['candidate_workflow']"
            >
              <input
                hx-input
                name="candidate_workflow"
                autocomplete="off"
                [value]="release.draft().candidateWorkflow"
                (input)="release.edit({ candidateWorkflow: $any($event.target).value })"
              />
            </hx-field>
            <hx-field
              label="Release workflow"
              hint="A file name such as release.yml; empty ends at the merge"
              [error]="release.errors()['release_workflow']"
            >
              <input
                hx-input
                name="release_workflow"
                autocomplete="off"
                [value]="release.draft().releaseWorkflow"
                (input)="release.edit({ releaseWorkflow: $any($event.target).value })"
              />
            </hx-field>
            <hx-field
              label="Check after the release"
              hint="A file of the repository such as docs/release-check.md; empty checks nothing"
              [error]="release.errors()['release_check']"
            >
              <input
                hx-input
                name="release_check"
                autocomplete="off"
                [value]="release.draft().releaseCheck"
                (input)="release.edit({ releaseCheck: $any($event.target).value })"
              />
            </hx-field>
            <label>
              <input
                hx-checkbox
                type="checkbox"
                name="test"
                [checked]="release.draft().test"
                (change)="release.edit({ test: $any($event.target).checked })"
              />
              A session tries the candidate
            </label>
            <hx-field
              label="Tags of the worker that tries"
              hint="Separated by commas"
              [error]="release.errors()['test_needs']"
            >
              <input
                hx-input
                name="test_needs"
                autocomplete="off"
                [value]="release.draft().testNeeds"
                (input)="release.edit({ testNeeds: $any($event.target).value })"
              />
            </hx-field>
          }
          @if (release.errors()['']; as message) {
            <p class="error" role="alert">{{ message }}</p>
          }
          <button hx-button type="submit" severity="secondary" [loading]="sending()">Save release</button>
        </form>
      </section>
      <section>
        <h3>Review rhythm</h3>
        <form
          [attr.aria-label]="'Review rhythm of ' + repo()"
          novalidate
          (submit)="$event.preventDefault(); submit('rhythm')"
        >
          @if (rhythmForm.stale()) {
            <ng-container [ngTemplateOutlet]="stale" />
          }
          <hx-field
            label="Project review every so many weeks"
            hint="1 to 26; empty is no rhythm"
            [error]="rhythmForm.errors()['every_weeks']"
          >
            <input
              hx-input
              type="number"
              min="1"
              max="26"
              name="every_weeks"
              [value]="rhythmForm.draft().reviewEvery"
              (input)="rhythmForm.edit({ reviewEvery: $any($event.target).value })"
            />
          </hx-field>
          <hx-field label="Time of day" hint="Such as 02:00" [error]="rhythmForm.errors()['at']">
            <input
              hx-input
              name="at"
              autocomplete="off"
              [value]="rhythmForm.draft().reviewAt"
              (input)="rhythmForm.edit({ reviewAt: $any($event.target).value })"
            />
          </hx-field>
          <hx-field
            label="Time zone"
            hint="Such as Europe/Berlin"
            [error]="rhythmForm.errors()['time_zone']"
          >
            <input
              hx-input
              name="time_zone"
              autocomplete="off"
              [value]="rhythmForm.draft().reviewZone"
              (input)="rhythmForm.edit({ reviewZone: $any($event.target).value })"
            />
          </hx-field>
          @if (rhythmForm.errors()['']; as message) {
            <p class="error" role="alert">{{ message }}</p>
          }
          @for (line of rhythmLines(); track $index) {
            <p class="why">{{ line }}</p>
          }
          <button hx-button type="submit" severity="secondary" [loading]="sending()">Save rhythm</button>
        </form>
      </section>
      @if (admin()) {
        <section>
          <h3>Remove</h3>
          @for (line of removalText(); track $index) {
            <p class="why">{{ line }}</p>
          }
          @if (removalError(); as message) {
            <p class="error" role="alert">{{ message }}</p>
          }
          <button
            hx-button type="button"
            variant="outlined" severity="danger"
            name="remove"
            [loading]="removalSending()"
            (click)="remove()"
          >
            Remove
          </button>
          <app-setting-save
            #removal
            [removing]="true" removes="repository"
            [subject]="repo()"
            [key]="'remove ' + repo()"
            [setting]="setting()"
            [notes]="removalText"
            (answered)="answered.emit($event)"
            (refused)="removalError.set($event.message)"
          />
        </section>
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

    <ng-template #stale>
      <div role="status">
        The setting changed while you were typing. It is now:
        <ul class="value">
          @for (line of lines(); track $index) {
            <li>{{ line }}</li>
          }
        </ul>
      </div>
    </ng-template>
  `,
})
export class RepositorySettings {
  readonly setting = input.required<ReadSetting>();
  readonly admin = input.required<boolean>();
  readonly mayChange = input.required<boolean>();
  /** The accept label of the instance; null when the person is not shown it. */
  readonly instanceAccept = input.required<string | null>();
  readonly now = input.required<number>();
  /** When the dispatcher starts the next review; none without a rhythm that holds. */
  readonly rhythm = input<ReadRhythm>();
  readonly answered = output<ReadSetting>();

  protected readonly switches = switches;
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
  /**
   * The names that count now, empty when there is none to name: the accept label of the instance is
   * shown to an admin only.
   */
  protected readonly labelsInForce = computed(() => {
    const { accept_label, plan_issues, plan_label, refine_issues, refine_label, old_labels_ended } =
      this.value();
    const accept = accept_label ?? this.instanceAccept();
    const lines: string[] = [];
    if (accept !== null) {
      lines.push(`Accept label: ${inForce(accept, old_labels_ended)}.`);
    }
    if (plan_issues) {
      lines.push(`Plan label: ${inForce(plan_label ?? 'partition:plan', old_labels_ended)}.`);
    }
    if (refine_issues) {
      lines.push(`Refine label: ${refine_label ?? 'partition:refine'}.`);
    }
    return lines.length ? `In force: ${lines.join(' ')}` : '';
  });
  protected readonly missingText = computed(() => missing(this.repo(), this.value().user));
  protected readonly switchError = signal('');
  /** What is being sent: a section, or the switch. */
  private readonly sent = signal<Section | 'on'>('on');
  /** The revision the last change of this dialog made. */
  private made = 0;

  protected readonly branch = this.form();
  protected readonly labels = this.form();
  protected readonly switched = this.form();
  protected readonly release = this.form();
  protected readonly rhythmForm = this.form();
  private readonly forms = {
    branch: this.branch,
    labels: this.labels,
    switched: this.switched,
    release: this.release,
    rhythm: this.rhythmForm,
  };

  /** Whether something is typed that is neither saved nor on its way. */
  readonly dirty = computed(() => {
    const sending = this.sending() ? this.sent() : null;
    return (Object.keys(this.forms) as Section[]).some((section) => {
      const form = this.forms[section];
      const from = form.from() as Repository;
      return (
        section !== sending && Object.keys(sectionChanges(section, from, form.draft())).length > 0
      );
    });
  });

  protected readonly notes = (current: unknown, next: unknown) =>
    consequences(this.repo(), this.instanceAccept(), current as Repository, next as Repository);

  /** What the dialog says, and what it says again before it asks. */
  protected readonly removalText = () => removal(this.repo());

  protected remove(): void {
    this.removalError.set('');
    this.removeSave()!.ask(null);
  }

  protected toggle(key: (typeof switches)[number]['key'], on: boolean): void {
    this.switched.edit({ [key]: on });
  }

  protected turn(on: boolean): void {
    this.switchError.set('');
    this.ask('on', { on });
  }

  protected submit(section: Section): void {
    this.switchError.set('');
    const form = this.forms[section];
    const changes = sectionChanges(section, form.from() as Repository, form.draft());
    if (Object.keys(changes).length) {
      this.ask(section, changes);
    } else {
      form.show({ '': 'Nothing is changed yet.' });
    }
  }

  private ask(what: Section | 'on', changes: Partial<Repository>): void {
    const save = this.save()!;
    if (save.sending()) {
      return;
    }
    // Only what is refused now is marked, so that the focus goes there.
    Object.values(this.forms).forEach((form) => form.clear());
    const over = (current: unknown) => withChanges(current as Repository, changes);
    this.sent.set(what);
    save.ask(over(this.value()), over);
  }

  protected take(setting: ReadSetting): void {
    this.made = setting.revision;
    this.answered.emit(setting);
  }

  protected saved(): void {
    const sent = this.sent();
    if (sent !== 'on') {
      this.forms[sent].reset();
    }
    for (const form of Object.values(this.forms)) {
      form.seen(this.made - 1, this.made);
    }
  }

  protected refused(refusal: Refusal): void {
    const sent = this.sent();
    if (sent === 'on') {
      this.switchError.set(refusal.message);
    } else {
      this.forms[sent].refuse({
        ...refusal,
        field: sectionField(sent, refusal.field),
      });
    }
  }

  private form() {
    return injectForm(
      () => this.setting(),
      (value) => repositoryDraft(value as Repository),
    );
  }
}
