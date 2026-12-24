import {
  ChangeDetectionStrategy,
  Component,
  computed,
  input,
  output,
  signal,
  viewChild,
} from "@angular/core";
import { HxButton, HxField, HxInput } from "@gravionlabs/helix-ui";
import type { ReadSetting } from "../data/read";
import {
  consequences,
  missing,
  nameErrors,
  newRepository,
  type Repository,
  repositoryField,
} from "./repository";
import { formStyles, injectInvalidFocus } from "./setting-form";
import { type Refusal, SettingSave } from "./setting-save";
import type { FieldErrors } from "./values";

/** Adds a repository, which an admin does. It starts switched off. */
@Component({
  selector: "app-repository-add-form",
  imports: [HxButton, HxField, HxInput, SettingSave],
  changeDetection: ChangeDetectionStrategy.OnPush,
  styles: [
    formStyles,
    `
      h3 {
        margin: 1.5rem 0 0.5rem;
        font-size: 1rem;
      }
    `,
  ],
  template: `
    <h3>Add a repository</h3>
    <p>
      A new repository starts switched off. Before it can be switched on, its
      user needs the grant (<code
        >partition user grant &lt;user&gt; &lt;owner/name&gt;</code
      >
      on server), and for a repository on GitHub the app has to be installed on
      it.
    </p>
    <form
      aria-label="Add a repository"
      novalidate
      (submit)="$event.preventDefault(); submit()"
    >
      <hx-field label="Repository" hint="owner/name" [error]="errors()['repo']">
        <input
          hx-input
          name="repo"
          autocomplete="off"
          [value]="draft().repo"
          (input)="edit({ repo: $any($event.target).value })"
        />
      </hx-field>
      <hx-field label="Base branch" [error]="errors()['base']">
        <input
          hx-input
          name="base"
          autocomplete="off"
          [value]="draft().base"
          (input)="edit({ base: $any($event.target).value })"
        />
      </hx-field>
      <hx-field label="User" [error]="errors()['user']">
        <input
          hx-input
          name="user"
          autocomplete="off"
          [value]="draft().user"
          (input)="edit({ user: $any($event.target).value })"
        />
      </hx-field>
      @if (errors()[""]; as message) {
        <p class="error" role="alert">{{ message }}</p>
      }
      <div class="actions">
        <button hx-button type="submit" [loading]="save().sending()">
          Add repository
        </button>
      </div>
    </form>
    <app-setting-save
      [subject]="name() || 'a repository'"
      key="add a repository"
      [setting]="setting()"
      [notes]="notes"
      [fieldOf]="fieldOf"
      [adding]="true"
      [done]="done()"
      (answered)="answered.emit($event)"
      (saved)="saved()"
      (refused)="refused($event)"
    />
  `,
})
export class RepositoryAddForm {
  /** The repositories that are there already. */
  readonly repositories = input.required<{ repo: string }[]>();
  readonly instanceAccept = input.required<string | null>();
  readonly answered = output<ReadSetting>();

  protected readonly fieldOf = repositoryField;
  protected readonly save = viewChild.required(SettingSave);
  protected readonly draft = signal({ repo: "", base: "", user: "" });
  protected readonly errors = signal<FieldErrors>({});
  protected readonly name = computed(() => this.draft().repo.trim());
  private readonly focusInvalid = injectInvalidFocus();
  private readonly added = signal({ repo: "", user: "" });
  protected readonly done = computed(
    () =>
      `Added ${this.added().repo}. It is switched off. ${missing(this.added().repo, this.added().user)}`,
  );
  protected readonly setting = computed<ReadSetting>(() => ({
    name: "repository",
    repo: this.name(),
    revision: 0,
    value: null,
  }));

  protected readonly notes = (current: unknown, next: unknown) =>
    consequences(
      this.name(),
      this.instanceAccept(),
      current as Repository | null,
      next as Repository,
    );

  protected edit(
    change: Partial<{ repo: string; base: string; user: string }>,
  ): void {
    this.draft.update((d) => ({ ...d, ...change }));
    this.errors.set({});
  }

  protected submit(): void {
    // What was added is said with the name that was sent, so it holds until the answer.
    if (this.save().sending()) {
      return;
    }
    const repo = this.name();
    const base = this.draft().base.trim();
    const user = this.draft().user.trim();
    const errors = nameErrors(repo, base, user);
    if (
      this.repositories().some(
        (r) => r.repo.toLowerCase() === repo.toLowerCase(),
      )
    ) {
      errors["repo"] = `${repo} is added already.`;
    }
    this.show(errors);
    if (!Object.keys(errors).length) {
      this.added.set({ repo, user });
      this.save().ask(newRepository(base, user));
    }
  }

  protected saved(): void {
    this.draft.set({ repo: "", base: "", user: "" });
  }

  protected refused({ field, message }: Refusal): void {
    this.show({ [field]: message });
  }

  private show(errors: FieldErrors): void {
    this.errors.set(errors);
    this.focusInvalid();
  }
}
