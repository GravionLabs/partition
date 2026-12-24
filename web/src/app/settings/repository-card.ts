import {
  ChangeDetectionStrategy,
  Component,
  computed,
  input,
  output,
  signal,
  viewChild,
} from "@angular/core";
import { HxButton, HxCheckbox, HxField, HxInput } from "@gravionlabs/helix-ui";
import type { ReadSetting } from "../data/read";
import { Ago } from "../room/ago";
import {
  consequences,
  describeRepository,
  missing,
  type Repository,
  repositoryChanges,
  repositoryDraft,
  repositoryField,
  switches,
} from "./repository";
import { formStyles, injectForm } from "./setting-form";
import { type Refusal, SettingSave } from "./setting-save";

/** One repository: what holds, switching it on or off, and its settings. */
@Component({
  selector: "app-repository-card",
  imports: [Ago, HxButton, HxCheckbox, HxField, HxInput, SettingSave],
  changeDetection: ChangeDetectionStrategy.OnPush,
  styles: [
    formStyles,
    `
      h3 {
        margin: 1.5rem 0 0.5rem;
        font-size: 1rem;
      }
      ul {
        margin: 0 0 0.5rem;
        padding: 0;
        list-style: none;
      }
      .changed,
      .why {
        opacity: 0.8;
      }
      summary {
        cursor: pointer;
        margin: 0.75rem 0;
      }
      label {
        display: flex;
        align-items: center;
        gap: 0.25rem;
      }
    `,
  ],
  template: `
    <h3>{{ repo() }}</h3>
    <ul class="value">
      @for (line of lines(); track $index) {
        <li>{{ line }}</li>
      }
    </ul>
    <p class="changed">
      @if (setting().at; as at) {
        Changed by {{ setting().by }}, <app-ago [at]="at" [now]="now()" />
      }
    </p>
    @if (mayChange()) {
      @if (!value().on) {
        <p class="why">{{ missingText() }}</p>
      }
      <div class="actions">
        <button
          hx-button
          type="button"
          severity="secondary"
          [attr.aria-label]="
            (value().on ? 'Switch off ' : 'Switch on ') + repo()
          "
          (click)="turn(!value().on)"
        >
          {{ value().on ? "Switch off" : "Switch on" }}
        </button>
      </div>
      @if (switchError(); as message) {
        <p class="error" role="alert">{{ message }}</p>
      }
      <details>
        <summary>Change the settings of {{ repo() }}</summary>
        <form
          [attr.aria-label]="'Settings of ' + repo()"
          novalidate
          (submit)="$event.preventDefault(); submit()"
        >
          @if (form.stale()) {
            <p role="status">
              The setting changed while you were typing. The current value is
              shown above.
            </p>
          }
          @if (admin()) {
            <hx-field label="Base branch" [error]="form.errors()['base']">
              <input
                hx-input
                name="base"
                autocomplete="off"
                [value]="form.draft().base"
                (input)="form.edit({ base: $any($event.target).value })"
              />
            </hx-field>
            <hx-field label="User" [error]="form.errors()['user']">
              <input
                hx-input
                name="user"
                autocomplete="off"
                [value]="form.draft().user"
                (input)="form.edit({ user: $any($event.target).value })"
              />
            </hx-field>
          } @else {
            <p class="why">Only an admin changes the base and the user.</p>
          }
          <hx-field
            label="Accept label"
            hint="Empty is that of the instance"
            [error]="form.errors()['accept_label']"
          >
            <input
              hx-input
              name="accept_label"
              autocomplete="off"
              [value]="form.draft().acceptLabel"
              (input)="form.edit({ acceptLabel: $any($event.target).value })"
            />
          </hx-field>
          <label>
            <input
              hx-checkbox
              type="checkbox"
              name="instance_skip"
              [checked]="form.draft().instanceSkip"
              (change)="
                form.edit({ instanceSkip: $any($event.target).checked })
              "
            />
            Skip labels of the instance
          </label>
          @if (!form.draft().instanceSkip) {
            <hx-field
              label="Skip labels"
              hint="Separated by commas; empty skips nothing"
              [error]="form.errors()['skip_labels']"
            >
              <input
                hx-input
                name="skip_labels"
                autocomplete="off"
                [value]="form.draft().skipLabels"
                (input)="form.edit({ skipLabels: $any($event.target).value })"
              />
            </hx-field>
          }
          @for (s of switches; track s.key) {
            <label>
              <input
                hx-checkbox
                type="checkbox"
                [name]="s.key"
                [checked]="form.draft()[s.key]"
                (change)="toggle(s.key, $any($event.target).checked)"
              />
              {{ s.label }}
            </label>
          }
          <hx-field
            label="Plan label"
            hint="Empty is agent:plan"
            [error]="form.errors()['plan_label']"
          >
            <input
              hx-input
              name="plan_label"
              autocomplete="off"
              [value]="form.draft().planLabel"
              (input)="form.edit({ planLabel: $any($event.target).value })"
            />
          </hx-field>
          <label>
            <input
              hx-checkbox
              type="checkbox"
              name="releases"
              [checked]="form.draft().releases"
              (change)="form.edit({ releases: $any($event.target).checked })"
            />
            Releases
          </label>
          @if (form.draft().releases) {
            <hx-field
              label="Candidate workflow"
              hint="A file name such as candidate.yml; empty takes the commit"
              [error]="form.errors()['candidate_workflow']"
            >
              <input
                hx-input
                name="candidate_workflow"
                autocomplete="off"
                [value]="form.draft().candidateWorkflow"
                (input)="
                  form.edit({ candidateWorkflow: $any($event.target).value })
                "
              />
            </hx-field>
            <hx-field
              label="Release workflow"
              hint="A file name such as release.yml; empty ends at the merge"
              [error]="form.errors()['release_workflow']"
            >
              <input
                hx-input
                name="release_workflow"
                autocomplete="off"
                [value]="form.draft().releaseWorkflow"
                (input)="
                  form.edit({ releaseWorkflow: $any($event.target).value })
                "
              />
            </hx-field>
            <label>
              <input
                hx-checkbox
                type="checkbox"
                name="test"
                [checked]="form.draft().test"
                (change)="form.edit({ test: $any($event.target).checked })"
              />
              A session tries the candidate
            </label>
            <hx-field
              label="Tags of the worker that tries"
              hint="Separated by commas"
              [error]="form.errors()['test_needs']"
            >
              <input
                hx-input
                name="test_needs"
                autocomplete="off"
                [value]="form.draft().testNeeds"
                (input)="form.edit({ testNeeds: $any($event.target).value })"
              />
            </hx-field>
          }
          @if (form.errors()[""]; as message) {
            <p class="error" role="alert">{{ message }}</p>
          }
          <div class="actions">
            <button hx-button type="submit" [loading]="save().sending()">
              Change repository
            </button>
          </div>
        </form>
      </details>
      <app-setting-save
        [subject]="repo()"
        [setting]="setting()"
        [notes]="notes"
        [fieldOf]="fieldOf"
        done="Saved. It holds at once."
        (answered)="answered.emit($event)"
        (saved)="saved()"
        (refused)="refused($event)"
      />
    } @else {
      <p class="why">
        Read-only: your account has neither the operator nor the admin role.
      </p>
    }
  `,
})
export class RepositoryCard {
  readonly setting = input.required<ReadSetting>();
  readonly admin = input.required<boolean>();
  readonly mayChange = input.required<boolean>();
  /** The accept label of the instance; null when the person is not shown it. */
  readonly instanceAccept = input.required<string | null>();
  readonly now = input.required<number>();
  readonly answered = output<ReadSetting>();

  protected readonly switches = switches;
  protected readonly fieldOf = repositoryField;
  protected readonly save = viewChild.required(SettingSave);
  protected readonly repo = computed(() => this.setting().repo!);
  protected readonly value = computed(() => this.setting().value as Repository);
  protected readonly lines = computed(() => describeRepository(this.value()));
  protected readonly missingText = computed(() =>
    missing(this.repo(), this.value().user),
  );
  protected readonly switchError = signal("");
  /** Whether what is being sent is the switch and not the form. */
  private switching = false;
  protected readonly form = injectForm(
    () => this.setting(),
    (value) => repositoryDraft(value as Repository),
  );

  protected readonly notes = (current: unknown, next: unknown) =>
    consequences(
      this.repo(),
      this.instanceAccept(),
      current as Repository,
      next as Repository,
    );

  protected toggle(key: (typeof switches)[number]["key"], on: boolean): void {
    this.form.edit({ [key]: on });
  }

  protected turn(on: boolean): void {
    this.switching = true;
    this.switchError.set("");
    this.ask({ on });
  }

  protected submit(): void {
    this.switching = false;
    this.switchError.set("");
    const changes = repositoryChanges(
      this.form.from() as Repository,
      this.form.draft(),
    );
    if (Object.keys(changes).length) {
      this.ask(changes);
    } else {
      this.form.show({ "": "Nothing is changed yet." });
    }
  }

  private ask(changes: Partial<Repository>): void {
    const over = (current: unknown) => ({
      ...(current as Repository),
      ...changes,
    });
    this.save().ask(over(this.value()), over);
  }

  protected saved(): void {
    // What was typed stays when only the switch was sent.
    if (!this.switching) {
      this.form.reset();
    }
  }

  protected refused(refusal: Refusal): void {
    if (this.switching) {
      this.switchError.set(refusal.message);
    } else {
      this.form.refuse(refusal);
    }
  }
}
