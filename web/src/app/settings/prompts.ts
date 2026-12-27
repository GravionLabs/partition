import {
  ChangeDetectionStrategy,
  Component,
  computed,
  effect,
  inject,
  signal,
  untracked,
} from '@angular/core';
import { HxButton, HxDialog, HxField, HxForm, HxInput } from '@gravionlabs/helix-ui';
import { Api, SessionEnded, TokenNotRenewed } from '../data/api';
import type { ReadPrompt, ReadPrompts, ReadPromptText, ReadPromptVersion } from '../data/read';
import { StateStore } from '../data/state.store';
import { Ago } from '../room/ago';
import { injectNow } from '../room/page';
import { PromptDiff } from './prompt-diff';

/** What the person typed for a role, and the revision they began at. */
interface Draft {
  text: string;
  revision: number;
}

/** A change the person is asked to confirm. `text` is null for a removal. */
interface Question {
  role: string;
  revision: number;
  text: string | null;
  before: string;
  after: string;
}

/** What each refusal of POST /v1/prompts says to the person (docs/read.md). */
export const promptRefusals: Record<string, string> = {
  no_right: 'You may not change a prompt.',
  account_not_linked: 'Your account is not linked to a user, so it may not change a prompt.',
};

const sources: Record<ReadPrompt['source'], string> = {
  default: 'Default',
  file: 'File of the configuration',
  stored: 'Stored text',
};

/**
 * The prompts of the roles: what is in force and where it is from, every version, and for who has
 * the role of its own the form that stores one (docs/read.md, "Read and change prompts").
 */
@Component({
  selector: 'app-prompts',
  imports: [HxForm, Ago, HxButton, HxDialog, HxField, HxInput, PromptDiff],
  changeDetection: ChangeDetectionStrategy.OnPush,
  styles: `
    :host {
      display: block;
      overflow-wrap: anywhere;
    }
    table {
      border-collapse: collapse;
    }
    th,
    td {
      padding: var(--h-space-1) var(--h-space-3) var(--h-space-1) 0;
      text-align: start;
    }
    pre {
      max-height: 20rem;
      overflow: auto;
      white-space: pre-wrap;
      font-size: var(--h-font-size-sm);
    }
    textarea {
      width: 100%;
      min-height: 16rem;
      font-family: var(--h-font-family-mono, monospace);
    }
    .actions {
      display: flex;
      flex-wrap: wrap;
      gap: var(--h-space-2);
    }
    ol {
      padding: 0;
      list-style: none;
    }
    li.version {
      margin-bottom: var(--h-space-4);
    }
    p:empty {
      margin: 0;
    }
  `,
  template: `
    @if (failed()) {
      <p role="alert">The prompts cannot be read. The app tries again with the next state.</p>
    }
    @if (list(); as list) {
      @if (!list.may_change) {
        <p>
          Read-only: your account lacks the role
          <code>{{ list.required_role }}</code>, which alone changes a prompt.
        </p>
      }
      <p>A stored prompt holds for the whole instance, for the jobs made after it.</p>
      <table>
        <thead>
          <tr>
            <th scope="col">Role</th>
            <th scope="col">In force</th>
            <th scope="col">Last change</th>
          </tr>
        </thead>
        <tbody>
          @for (p of list.prompts; track p.role) {
            <tr>
              <th scope="row">
                <button
                  hx-button
                  severity="secondary"
                  size="small"
                  type="button"
                  [attr.aria-pressed]="p.role === selected()"
                  (click)="select(p.role)"
                >
                  {{ p.role }}
                </button>
              </th>
              <td>{{ sources[p.source] }}</td>
              <td>
                @if (p.at) {
                  {{ p.by }}, <app-ago [at]="p.at" [now]="now()" />
                }
              </td>
            </tr>
          }
        </tbody>
      </table>
      <p role="status">{{ message() }}</p>
      @if (shown(); as p) {
        <section [attr.aria-label]="'Prompt of ' + p.role">
          <h3>{{ p.role }}</h3>
          @for (t of p.texts; track $index) {
            <h4>{{ label(t) }}</h4>
            <pre class="inforce" tabindex="0">{{ t.text }}</pre>
          }
          @if (list.may_change) {
            <form
              hxForm
              [attr.aria-label]="'Change the prompt of ' + p.role"
              novalidate
              (submit)="$event.preventDefault(); askSave(p)"
            >
              <hx-field
                label="Stored text"
                [hint]="'It must hold ' + (p.placeholders.join(', ') || 'no placeholder')"
                [error]="refused()"
              >
                <textarea
                  hx-input
                  name="prompt"
                  spellcheck="false"
                  [value]="draftText(p)"
                  (input)="edit(p, $any($event.target).value)"
                ></textarea>
              </hx-field>
              <div class="actions">
                <button hx-button type="submit" [loading]="sending()">Save prompt</button>
                @if (p.source === 'stored') {
                  <button
                    hx-button
                    variant="outlined"
                    severity="danger"
                    type="button"
                    (click)="askRemove(p)"
                  >
                    Remove stored prompt
                  </button>
                }
              </div>
            </form>
          }
          <h4>Versions</h4>
          <ol>
            @for (v of p.versions; track v.version; let i = $index) {
              <li class="version">
                <strong>Version {{ v.version }}</strong> by {{ v.by }},
                <app-ago [at]="v.at" [now]="now()" />
                @if (v.text === null) {
                  : removed the stored text
                }
                <details>
                  <summary>What changed</summary>
                  <app-prompt-diff [before]="before(p, i)" [after]="v.text ?? unstored(p)" />
                </details>
                @if (list.may_change && v.text !== null && v.text !== current(p)) {
                  <button
                    hx-button
                    severity="secondary"
                    size="small"
                    type="button"
                    (click)="askRestore(p, v)"
                  >
                    Bring back version {{ v.version }}
                  </button>
                }
              </li>
            } @empty {
              <li>Nobody stored a text for this role.</li>
            }
          </ol>
        </section>
      }
      <hx-dialog
        header="Change the prompt?"
        [visible]="!!question()"
        (visibleChange)="$event || question.set(null)"
        [closable]="false"
      >
        @if (question(); as q) {
          <p>
            A prompt steers sessions that can push. Jobs made from now on get this text,
            {{ q.role }} of the whole instance.
          </p>
          <app-prompt-diff [before]="q.before" [after]="q.after" />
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
          <button
            hx-button
            type="button"
            [severity]="question()?.text === null ? 'danger' : 'primary'"
            (click)="confirm()"
          >
            {{ question()?.text === null ? 'Remove stored prompt' : 'Change' }}
          </button>
        </div>
      </hx-dialog>
    } @else if (!failed()) {
      <p role="status">Reading the prompts …</p>
    }
  `,
})
export class Prompts {
  private readonly api = inject(Api);
  private readonly store = inject(StateStore);
  protected readonly now = injectNow();
  protected readonly sources = sources;

  protected readonly list = signal<ReadPrompts | null>(null);
  protected readonly selected = signal('');
  private readonly detail = signal<ReadPrompt | null>(null);
  protected readonly shown = computed(() =>
    this.detail()?.role === this.selected() ? this.detail() : null,
  );
  protected readonly failed = signal(false);
  protected readonly message = signal('');
  protected readonly refused = signal('');
  protected readonly sending = signal(false);
  protected readonly question = signal<Question | null>(null);
  private readonly drafts = signal<Record<string, Draft>>({});
  private reads = 0;

  constructor() {
    // A change is an event, and the state is read anew for it.
    effect(() => {
      this.store.state();
      untracked(() => void this.read());
    });
  }

  protected select(role: string): void {
    this.selected.set(role);
    this.message.set('');
    this.refused.set('');
    void this.read();
  }

  protected label(t: ReadPromptText): string {
    return t.where?.length ? `${sources[t.source]}: ${t.where.join(', ')}` : sources[t.source];
  }

  /** The text a removal leaves: that of the configuration or the default. */
  protected unstored(p: ReadPrompt): string {
    return (p.otherwise ?? p.texts)[0]?.text ?? '';
  }

  protected current(p: ReadPrompt): string {
    return p.texts[0]?.text ?? '';
  }

  /** What was in force before the version at `index`, the newest first. */
  protected before(p: ReadPrompt, index: number): string {
    return p.versions?.[index + 1]?.text ?? this.unstored(p);
  }

  protected draftText(p: ReadPrompt): string {
    return this.drafts()[p.role]?.text ?? this.current(p);
  }

  protected edit(p: ReadPrompt, text: string): void {
    this.refused.set('');
    this.drafts.update((all) => ({
      ...all,
      [p.role]: { text, revision: all[p.role]?.revision ?? p.revision },
    }));
  }

  protected askSave(p: ReadPrompt): void {
    const draft = this.drafts()[p.role];
    const text = draft?.text ?? this.current(p);
    this.ask(p, text, text, draft?.revision);
  }

  protected askRemove(p: ReadPrompt): void {
    this.ask(p, null, this.unstored(p));
  }

  protected askRestore(p: ReadPrompt, v: ReadPromptVersion): void {
    this.ask(p, v.text, v.text ?? '');
  }

  private ask(p: ReadPrompt, text: string | null, after: string, revision = p.revision): void {
    if (this.sending()) {
      return;
    }
    this.message.set('');
    this.refused.set('');
    this.question.set({
      role: p.role,
      revision,
      text,
      after,
      before: this.current(p),
    });
  }

  protected async confirm(): Promise<void> {
    const q = this.question();
    if (!q || this.sending()) {
      return;
    }
    this.question.set(null);
    this.sending.set(true);
    try {
      const response = await this.api.post(
        '/v1/prompts',
        { role: q.role, revision: q.revision, text: q.text },
        AbortSignal.timeout(30_000),
      );
      const body = (await response.json().catch(() => ({}))) as {
        error?: string;
        message?: string;
        prompt?: ReadPrompt;
      };
      if (response.ok && body.prompt) {
        this.forget(q.role);
        this.message.set('Saved. It holds for the jobs made from now on.');
      } else if (response.status === 409 && body.prompt) {
        // What was typed stays; a second save goes from the state that is shown now.
        const revision = body.prompt.revision;
        this.drafts.update((all) =>
          all[q.role] ? { ...all, [q.role]: { ...all[q.role], revision } } : all,
        );
        this.message.set(
          `${body.prompt.by ?? 'Someone else'} changed this prompt meanwhile. Nothing was changed; check the text in force and save again.`,
        );
      } else if (body.error === 'invalid_value' && body.message) {
        this.refused.set(body.message);
      } else if (body.error && Object.hasOwn(promptRefusals, body.error)) {
        this.message.set(promptRefusals[body.error]);
      } else {
        this.message.set(`The dispatcher refused the change (status ${response.status}).`);
      }
    } catch (error) {
      if (error instanceof TokenNotRenewed) {
        this.message.set('Your sign-in could not be renewed. Nothing was changed; try again.');
      } else if (!(error instanceof SessionEnded)) {
        this.message.set('No answer came, so it is not known whether the change was made.');
      }
    } finally {
      this.sending.set(false);
      void this.read();
    }
  }

  private forget(role: string): void {
    this.drafts.update((all) =>
      Object.fromEntries(Object.entries(all).filter(([r]) => r !== role)),
    );
  }

  /** Reads the list and, for a role that is selected, its versions. Only the last read counts. */
  private async read(): Promise<void> {
    const read = ++this.reads;
    const role = this.selected();
    const get = async (path: string) => {
      const response = await this.api.get(path, AbortSignal.timeout(10_000));
      if (!response.ok) {
        throw new Error(`${path}: ${response.status}`);
      }
      return (await response.json()) as ReadPrompts;
    };
    try {
      const [list, one] = await Promise.all([
        get('/v1/prompts'),
        role ? get(`/v1/prompts?role=${encodeURIComponent(role)}`) : null,
      ]);
      if (read === this.reads) {
        this.list.set(list);
        this.detail.set(one?.prompts[0] ?? null);
        this.failed.set(false);
      }
    } catch (error) {
      if (read === this.reads && !(error instanceof SessionEnded)) {
        this.failed.set(true);
      }
    }
  }
}
