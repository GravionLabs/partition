import {
  ChangeDetectionStrategy,
  Component,
  computed,
  DestroyRef,
  inject,
  input,
  signal,
  viewChild,
} from '@angular/core';
import { HxButton, HxDialog, HxField, HxForm, HxInput, HxListbox } from '@gravionlabs/helix-ui';
import { Api } from '../data/api';
import { injectDraft } from '../data/drafts';
import type { ReadReachable } from '../data/read';
import { Additions, type Chosen } from './additions';
import { validName } from './repository';
import { formStyles, injectInvalidFocus, recheck } from './setting-form';
import { saveWithin } from './setting-save';
import type { FieldErrors } from './values';

type List = { read: ReadReachable } | { failed: string } | null;

/** Why the list was not given, by the value of `error` (docs/read.md). */
export const notListed: Record<string, string> = {
  no_github: 'This instance has no GitHub App.',
  github_read_failed: 'The dispatcher could not read GitHub.',
  no_right: 'Only an admin is given the list.',
  account_not_linked: 'Your account is not linked to a user.',
};

/**
 * The content of the dialog that adds repositories, which an admin does: chosen from those the
 * GitHub App can reach or typed by name, with one user and a base each. They start switched off.
 */
@Component({
  selector: 'app-repository-add-form',
  imports: [HxButton, HxDialog, HxField, HxForm, HxInput, HxListbox],
  changeDetection: ChangeDetectionStrategy.OnPush,
  styles: [
    formStyles,
    `
      :host {
        overflow-wrap: anywhere;
      }
      hx-listbox,
      hx-field,
      input:not([type='checkbox']) {
        width: 100%;
      }
      ul {
        padding: 0;
        list-style: none;
      }
      li {
        margin-bottom: var(--h-space-2);
      }
      .name {
        font-weight: 600;
      }
    `,
  ],
  template: `
    <p>
      New repositories start switched off. Before one can be switched on, its user needs the grant
      (<code>partition user grant &lt;user&gt; &lt;owner/name&gt;</code>
      on server), and for a repository on GitHub the app has to be installed on it.
    </p>
    @if (additions.outcomes().length) {
      <ul class="results" aria-label="Result" aria-live="polite">
        @for (result of additions.outcomes(); track result.repo) {
          <li [class.error]="result.state === 'refused'">
            <span class="name">{{ result.repo }}</span>: {{ result.message }}
          </li>
        }
      </ul>
    }
    @if (list(); as list) {
      @if ('failed' in list) {
        <p class="error" role="alert">
          The list of repositories cannot be read. {{ list.failed }} You can still type a name.
        </p>
      } @else {
        <!-- Not the filter of the listbox, which unmarks what it hid. -->
        <hx-field label="Search by name">
          <input
            hx-input
            type="search"
            name="search"
            autocomplete="off"
            [value]="query()"
            (input)="query.set($any($event.target).value)"
          />
        </hx-field>
        <hx-listbox
          ariaLabel="Repositories the GitHub App can reach"
          multiple
          checkmark
          emptyMessage="No repository has such a name."
          scrollHeight="14rem"
          [options]="options()"
          [value]="listed()"
          (valueChange)="choose($any($event))"
        />
        @for (unread of list.read.unread; track unread.account) {
          <p class="error" role="alert">
            The repositories of {{ unread.account }} are not in the list:
            {{ unread.error }}
          </p>
        }
        <p>
          {{ list.read.missing.note }}
          <a [href]="list.read.missing.install_url" target="_blank" rel="noopener noreferrer">
            Install the app
          </a>
          @for (selected of list.read.missing.selected; track selected.account) {
            ·
            <a [href]="selected.url" target="_blank" rel="noopener noreferrer">
              Choose repositories of {{ selected.account }}
            </a>
          }
        </p>
      }
      <button hx-button severity="secondary" type="button" (click)="read(true)">
        Read the list again
      </button>
    } @else {
      <p role="status">Reading the repositories the GitHub App can reach …</p>
    }
    <form
      hxForm
      aria-label="Add repositories"
      novalidate
      (focusout)="leave()"
      (submit)="$event.preventDefault(); submit()"
    >
      <hx-field
        label="Name"
        hint="owner/name, for one that is not listed"
        [error]="errors()['repo']"
      >
        <input
          hx-input
          name="repo"
          autocomplete="off"
          [value]="typed()"
          (input)="type($any($event.target).value)"
          (keydown.enter)="$event.preventDefault(); chooseTyped()"
        />
      </hx-field>
      <button hx-button severity="secondary" type="button" name="choose" (click)="chooseTyped()">
        Choose this name
      </button>
      @for (chosen of picked(); track chosen.repo) {
        <hx-field
          [label]="'Base branch of ' + chosen.repo"
          [error]="errors()['base ' + chosen.repo]"
        >
          <input
            hx-input
            autocomplete="off"
            [name]="'base ' + chosen.repo"
            [value]="chosen.base"
            (input)="rebase(chosen.repo, $any($event.target).value)"
          />
        </hx-field>
        <button
          hx-button
          severity="secondary"
          size="small"
          type="button"
          [attr.aria-label]="'Leave out ' + chosen.repo"
          (click)="leaveOut(chosen.repo)"
        >
          Leave out
        </button>
      }
      <hx-field label="User" hint="Whose workers take the jobs" [error]="errors()['user']">
        <input
          hx-input
          name="user"
          autocomplete="off"
          [value]="user()"
          (input)="name($any($event.target).value)"
        />
      </hx-field>
      @if (errors()['']; as message) {
        <p class="error" role="alert">{{ message }}</p>
      }
      <div class="actions">
        <button hx-button type="submit" [loading]="additions.running()">Add the chosen</button>
      </div>
    </form>
    <hx-dialog
      header="Add the chosen repositories"
      size="sm"
      [visible]="!!question()"
      (visibleChange)="$event || question.set(null)"
      [closable]="false"
    >
      @if (question(); as q) {
        <p class="follows">
          Each starts switched off. Before it can be switched on,
          {{ q.user }} needs the grant.
        </p>
        <p>User {{ q.user }}</p>
        <ul>
          @for (chosen of q.chosen; track chosen.repo) {
            <li class="new">{{ chosen.repo }}, base {{ chosen.base }}</li>
          }
        </ul>
      }
      <div hxDialogFooter>
        <button
          hx-button
          variant="text"
          severity="secondary"
          type="button"
          (click)="question.set(null)"
        >
          Cancel
        </button>
        <button hx-button type="button" (click)="confirm()">Add</button>
      </div>
    </hx-dialog>
  `,
})
export class RepositoryAddForm {
  /** The repositories that are there already. */
  readonly repositories = input.required<{ repo: string }[]>();

  private readonly api = inject(Api);
  protected readonly additions = inject(Additions);
  protected readonly list = signal<List>(null);
  protected readonly picked = signal<Chosen[]>([]);
  protected readonly typed = signal('');
  protected readonly query = signal('');
  protected readonly user = signal('');
  protected readonly errors = signal<FieldErrors>({});
  protected readonly question = signal<{
    chosen: Chosen[];
    user: string;
  } | null>(null);
  /** Whether the person changed something since they last sent. */
  private readonly touched = signal(false);
  private readonly focusInvalid = injectInvalidFocus();
  private gone = false;
  private reading = 0;

  private readonly hxForm = viewChild.required(HxForm);

  /** Whether something is typed that was not sent. */
  readonly dirty = computed(
    () => this.touched() && !!(this.picked().length || this.typed().trim() || this.user().trim()),
  );

  private readonly reachable = computed(() => {
    const list = this.list();
    return list && 'read' in list ? list.read.repositories : [];
  });

  private readonly held = computed(
    () => new Set(this.repositories().map((r) => r.repo.toLowerCase())),
  );

  /** Those of the list whose name the search has. */
  private readonly found = computed(() => {
    const query = this.query().trim().toLowerCase();
    return this.reachable().filter((r) => r.repo.toLowerCase().includes(query));
  });

  protected readonly options = computed(() =>
    this.found().map((r) => {
      const stored = this.has(r.repo, r.stored);
      const marks = [stored && 'added already', r.archived && 'archived'].filter(Boolean);
      return {
        value: r.repo,
        label: marks.length ? `${r.repo} (${marks.join(', ')})` : r.repo,
        disabled: stored,
      };
    }),
  );

  /** The chosen ones that the list shows. */
  protected readonly listed = computed(() => {
    const names = new Set(this.found().map((r) => r.repo));
    return this.picked()
      .map((c) => c.repo)
      .filter((repo) => names.has(repo));
  });

  constructor() {
    // A repository that was put to the chosen ones is in no field any more.
    injectDraft(this.dirty);
    inject(DestroyRef).onDestroy(() => {
      this.gone = true;
      // What was said is seen; what is still on its way is said on return.
      this.additions.clear();
    });
    void this.read(false);
  }

  private has(repo: string, stored = false): boolean {
    return stored || this.held().has(repo.toLowerCase());
  }

  protected async read(anew: boolean): Promise<void> {
    const number = ++this.reading;
    this.list.set(null);
    let list: List;
    try {
      const response = await this.api.get(
        `/v1/github/repositories${anew ? '?refresh=true' : ''}`,
        AbortSignal.timeout(saveWithin),
      );
      const body = (await response.json().catch(() => ({}))) as Partial<ReadReachable> & {
        error?: string;
      };
      list =
        response.ok && body.repositories && body.missing && body.unread
          ? { read: body as ReadReachable }
          : {
              failed:
                (body.error && Object.hasOwn(notListed, body.error) && notListed[body.error]) ||
                `The dispatcher answered with status ${response.status}.`,
            };
    } catch {
      list = { failed: 'No answer came.' };
    }
    if (number === this.reading && !this.gone) {
      this.list.set(list);
    }
  }

  private change(): void {
    this.touched.set(true);
    this.errors.set({});
  }

  protected type(text: string): void {
    this.typed.set(text);
    this.change();
  }

  protected name(text: string): void {
    this.user.set(text);
    this.change();
  }

  /** The choice in the list; what was typed beside it stays. */
  protected choose(repos: string[]): void {
    const listed = new Set(this.listed());
    const chosen = new Set(repos);
    this.picked.update((all) => [
      ...all.filter((c) => !listed.has(c.repo) || chosen.has(c.repo)),
      ...this.reachable()
        .filter((r) => chosen.has(r.repo) && !listed.has(r.repo))
        .map((r) => ({ repo: r.repo, base: r.default_branch })),
    ]);
    this.change();
  }

  /** The typed name, as the list has it where it does, and what is wrong with it. */
  private typedName() {
    const name = this.typed().trim();
    const found = this.reachable().find((r) => r.repo.toLowerCase() === name.toLowerCase());
    const repo = found?.repo ?? name;
    let error = '';
    if (!validName(repo)) {
      error = 'Write the repository as owner/name.';
    } else if (this.has(repo, found?.stored)) {
      error = `${repo} is added already.`;
    }
    return { repo, found, error };
  }

  /** Puts the typed name to the chosen ones; false when it cannot be. */
  protected chooseTyped(): boolean {
    const { repo, found, error } = this.typedName();
    if (error) {
      this.show({ repo: error });
      return false;
    }
    if (!this.picked().some((c) => c.repo.toLowerCase() === repo.toLowerCase())) {
      this.picked.update((all) => [...all, { repo, base: found?.default_branch ?? '' }]);
    }
    this.typed.set('');
    this.change();
    return true;
  }

  protected rebase(repo: string, base: string): void {
    this.picked.update((all) => all.map((c) => (c.repo === repo ? { ...c, base } : c)));
    this.change();
  }

  protected leaveOut(repo: string): void {
    this.picked.update((all) => all.filter((c) => c.repo !== repo));
    this.change();
  }

  protected submit(): void {
    if (this.additions.running() || (this.typed().trim() && !this.chooseTyped())) {
      return;
    }
    const { chosen, user, errors } = this.check();
    this.show(errors);
    if (!Object.keys(errors).length) {
      this.question.set({ chosen, user });
    }
  }

  protected leave(): void {
    recheck(this.hxForm().submitted(), this.check().errors, this.errors);
  }

  private check() {
    // One that partition got meanwhile is not sent.
    const chosen = this.picked()
      .filter((c) => !this.has(c.repo))
      .map((c) => ({ repo: c.repo, base: c.base.trim() }));
    const user = this.user().trim();
    const errors: FieldErrors = {};
    // A name that is typed counts: sending takes it first.
    const typed = this.typed().trim() ? this.typedName() : undefined;
    if (typed?.error) {
      errors['repo'] = typed.error;
    } else if (!typed && !chosen.length) {
      errors[''] = 'Choose a repository or type a name.';
    }
    for (const c of chosen) {
      if (!c.base) {
        errors[`base ${c.repo}`] = 'Write the branch the work is merged into.';
      }
    }
    if (!user) {
      errors['user'] = 'Write the user whose workers take the jobs.';
    }
    return { chosen, user, errors };
  }

  protected async confirm(): Promise<void> {
    const question = this.question();
    if (!question || this.additions.running()) {
      return;
    }
    this.question.set(null);
    this.picked.set([]);
    this.touched.set(false);
    this.hxForm().reset();
    await this.additions.add(question.chosen, question.user);
    // Those that were refused stay chosen, to be sent again.
    const left = this.additions.outcomes().filter((a) => a.state !== 'added');
    this.picked.update((all) => [
      ...left.map(({ repo, base }) => ({ repo, base })),
      ...all.filter((c) => !left.some((a) => a.repo === c.repo)),
    ]);
  }

  private show(errors: FieldErrors): void {
    this.errors.set(errors);
    this.focusInvalid();
  }
}
