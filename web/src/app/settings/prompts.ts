import {
  afterNextRender,
  ChangeDetectionStrategy,
  Component,
  computed,
  DestroyRef,
  effect,
  ElementRef,
  inject,
  Injector,
  input,
  linkedSignal,
  output,
  signal,
  untracked,
  viewChild,
} from '@angular/core';
import { RouterLink } from '@angular/router';
import { HxButton, HxTab, HxTabList, HxTabs } from '@gravionlabs/helix-ui';
import { Api, SessionEnded } from '../data/api';
import { injectDraft } from '../data/drafts';
import type { ReadPrompt, ReadPrompts, ReadPromptVersion } from '../data/read-prompts';
import { StateStore } from '../data/state.store';
import { Ago } from '../room/ago';
import { injectNow } from '../room/page';
import { type Answer, PromptChange } from './prompt-change';
import { PromptList } from './prompt-list';
import { PromptPlace } from './prompt-place';
import { PromptText } from './prompt-text';
import { current, sources, unstored } from './prompt-texts';
import { PromptVersions } from './prompt-versions';

/** Below this width of the page the list and the prompt do not fit beside each other. */
const narrowBelow = 480;

/** What the person typed for a role, and the revision they began at. */
interface Draft {
  role: string;
  text: string;
  revision: number;
}

/**
 * The prompts of the roles and the texts the flow adds to them: the list, and beside it the prompt
 * the address names with its text and versions; who has the role of its own changes it there
 * (docs/read.md, "Read and change prompts").
 */
@Component({
  selector: 'app-prompts',
  imports: [
    Ago,
    HxButton,
    HxTab,
    HxTabList,
    HxTabs,
    PromptChange,
    PromptList,
    PromptPlace,
    PromptText,
    PromptVersions,
    RouterLink,
  ],
  changeDetection: ChangeDetectionStrategy.OnPush,
  styles: `
    /* As high as the page of the settings, less its paddings and the title of the section; in a low
       window the page scrolls. The container is in settings-page.ts. */
    :host {
      display: flex;
      flex-direction: column;
      height: max(28rem, 100cqh - 6.5rem);
      overflow-wrap: anywhere;
    }
    p {
      margin: 0 0 var(--h-space-2);
    }
    p:empty {
      margin: 0;
    }
    .body {
      flex: 1;
      display: grid;
      grid-template-columns: clamp(11rem, 32%, 18rem) minmax(0, 1fr);
      grid-template-rows: minmax(0, 1fr);
      gap: var(--h-space-4);
      min-height: 0;
    }
    /* Room for the focus ring of what is at the edge. */
    app-prompt-list,
    .prompt {
      overflow-y: auto;
      padding: var(--h-space-1);
    }
    .prompt {
      display: flex;
      flex-direction: column;
      min-width: 0;
      padding-left: var(--h-space-4);
      border-left: 1px solid var(--h-content-border-color);
    }
    .prompt > * {
      flex: none;
    }
    .prompt > hx-tabs,
    section[role='tabpanel']:not([hidden]) {
      display: flex;
      flex: 1 0 auto;
      flex-direction: column;
      min-width: 0;
    }
    section[role='tabpanel'] {
      padding-top: var(--h-space-2);
    }
    h3 {
      margin: 0 0 var(--h-space-2);
      font-size: var(--h-font-size-md);
    }
    .changed {
      color: var(--h-text-muted-color);
    }
    .back {
      align-self: flex-start;
      margin-bottom: var(--h-space-2);
    }
    :host(.narrow) {
      display: block;
      height: auto;
    }
    :host(.narrow) .body {
      display: block;
    }
    :host(.narrow) .prompt {
      padding: 0;
      border: 0;
      overflow: visible;
    }
    :host(.narrow) app-prompt-list {
      padding: 0;
      overflow: visible;
    }
  `,
  host: { '[class.narrow]': 'oneColumn()' },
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
      <div class="body">
        @if (!oneColumn() || !role()) {
          <app-prompt-list [prompts]="list.prompts" [selected]="role()" />
        }
        @if (role(); as role) {
          <section class="prompt" [attr.aria-label]="'Prompt of ' + role">
            @if (oneColumn()) {
              <a
                hx-button
                class="back"
                variant="text"
                severity="secondary"
                routerLink="/settings/prompts"
              >
                <i class="pi pi-arrow-left" aria-hidden="true"></i> All prompts
              </a>
            }
            <h3 #heading tabindex="-1">{{ role }}</h3>
            @if (shown(); as p) {
              <p class="changed">
                {{ sources[p.source] }}
                @if (p.at) {
                  · changed by {{ p.by }}, <app-ago [at]="p.at" [now]="now()" />
                }
              </p>
              <app-prompt-place [prompt]="p" [all]="list.prompts" (picked)="picked.emit($event)" />
              <p role="status">{{ message() }}</p>
              <hx-tabs #tabs [value]="tab()" (valueChange)="tab.set($event)">
                <hx-tab-list [attr.aria-label]="'Views of the prompt of ' + role">
                  <hx-tab value="text">Text</hx-tab>
                  <hx-tab value="versions">Versions</hx-tab>
                </hx-tab-list>
                <!-- Hidden, not removed: the editor keeps its place and what can be undone. -->
                <section
                  role="tabpanel"
                  [id]="tabs.panelId('text')"
                  [attr.aria-labelledby]="tabs.tabId('text')"
                  [hidden]="tab() !== 'text'"
                >
                  <app-prompt-text
                    [prompt]="p"
                    [text]="draft()?.text ?? current(p)"
                    [mayChange]="list.may_change"
                    [refused]="refused()"
                    [sending]="sending()"
                    (edited)="edit(p, $event)"
                    (save)="askSave(p)"
                    (remove)="askRemove(p)"
                  />
                </section>
                @if (tab() === 'versions') {
                  <section
                    role="tabpanel"
                    [id]="tabs.panelId('versions')"
                    [attr.aria-labelledby]="tabs.tabId('versions')"
                  >
                    <app-prompt-versions
                      [prompt]="p"
                      [mayChange]="list.may_change"
                      [now]="now()"
                      (restore)="askRestore(p, $event)"
                    />
                  </section>
                }
              </hx-tabs>
            } @else if (unknown()) {
              <p role="alert">There is no prompt {{ role }}.</p>
            } @else if (!failed()) {
              <p role="status">Reading the prompt …</p>
            }
          </section>
        }
      </div>
      <app-prompt-change (answered)="take($event)" />
    } @else if (!failed()) {
      <p role="status">Reading the prompts …</p>
    }
  `,
})
export class Prompts {
  /** The prompt the address names, '' for none. */
  readonly role = input.required<string>();
  /** Whether the window has room for one column alone. */
  readonly narrow = input(false);
  /** A prompt to go to that the person picked. */
  readonly picked = output<string>();
  /** The prompt to show where the address names none. */
  readonly first = output<string>();

  private readonly api = inject(Api);
  private readonly store = inject(StateStore);
  private readonly host = inject<ElementRef<HTMLElement>>(ElementRef).nativeElement;
  private readonly injector = inject(Injector);
  private readonly heading = viewChild<ElementRef<HTMLElement>>('heading');
  protected readonly now = injectNow();
  protected readonly sources = sources;
  protected readonly current = current;

  protected readonly list = signal<ReadPrompts | null>(null);
  private readonly detail = signal<ReadPrompt | null>(null);
  protected readonly shown = computed(() =>
    this.detail()?.role === this.role() ? this.detail() : null,
  );
  protected readonly unknown = computed(
    () => !this.list()?.prompts.some((p) => p.role === this.role()),
  );
  /** Another prompt starts with its text. */
  protected readonly tab = linkedSignal<string, string | null>({
    source: this.role,
    computation: () => 'text',
  });
  private readonly small = signal(false);
  protected readonly oneColumn = computed(() => this.narrow() || this.small());
  protected readonly failed = signal(false);
  private readonly change = viewChild(PromptChange);
  protected readonly sending = computed(() => !!this.change()?.sending());
  /** What came of the last change. */
  private readonly answer = signal<Answer | null>(null);
  private readonly answerHere = computed(() =>
    this.answer()?.asked.role === this.role() ? this.answer() : null,
  );
  protected readonly message = computed(() => this.answerHere()?.message ?? '');
  protected readonly refused = computed(() => this.answerHere()?.refused ?? '');
  /** What is typed and not saved, of the prompt that is shown. */
  protected readonly draft = signal<Draft | null>(null);
  private reads = 0;

  constructor() {
    // The draft outlives its editor, so a new version of the app asks here too.
    injectDraft(() => this.dirty());
    // A change is an event, and the state is read anew for it.
    effect(() => {
      this.store.state();
      this.role();
      untracked(() => void this.read());
    });
    effect(() => {
      const first = this.list()?.prompts[0]?.role;
      if (first && !this.role() && !this.oneColumn()) {
        untracked(() => this.first.emit(first));
      }
    });
    let before: string | undefined;
    effect(() => {
      const role = this.role();
      untracked(() => {
        this.answer.set(null);
        if (before !== undefined && this.oneColumn()) {
          this.focus(before);
        }
      });
      before = role;
    });
    this.measure();
  }

  /** Whether something is typed that a change of the page would lose. */
  dirty(): boolean {
    return !!this.draft();
  }

  discard(): void {
    this.draft.set(null);
  }

  /** In one column the list and the prompt take turns: the focus goes to the heading, and back. */
  private focus(before: string): void {
    afterNextRender(
      () => {
        const row = [...this.host.querySelectorAll<HTMLElement>('[data-prompt]')].find(
          (e) => e.dataset['prompt'] === before,
        );
        (this.heading()?.nativeElement ?? row)?.focus();
      },
      { injector: this.injector },
    );
  }

  /** Beside the navigations a window of a middle width leaves the page one column too. */
  private measure(): void {
    const destroyed = inject(DestroyRef);
    afterNextRender(() => {
      if (typeof ResizeObserver === 'undefined') {
        return;
      }
      const observer = new ResizeObserver(() => {
        if (this.host.clientWidth) {
          this.small.set(this.host.clientWidth < narrowBelow);
        }
      });
      observer.observe(this.host);
      destroyed.onDestroy(() => observer.disconnect());
    });
  }

  protected edit(p: ReadPrompt, text: string): void {
    this.answer.set(null);
    this.draft.update((draft) =>
      text === current(p) ? null : { role: p.role, text, revision: draft?.revision ?? p.revision },
    );
  }

  protected askSave(p: ReadPrompt): void {
    const draft = this.draft();
    const text = draft?.text ?? current(p);
    this.ask(p, text, text, draft?.revision);
  }

  protected askRemove(p: ReadPrompt): void {
    this.ask(p, null, unstored(p));
  }

  protected askRestore(p: ReadPrompt, v: ReadPromptVersion): void {
    this.ask(p, v.text, v.text ?? '');
  }

  private ask(p: ReadPrompt, text: string | null, after: string, revision = p.revision): void {
    this.answer.set(null);
    this.change()?.ask({ role: p.role, revision, text, after, before: current(p) });
  }

  protected take(answer: Answer): void {
    const { asked, saved, prompt } = answer;
    this.answer.set(answer);
    if (prompt) {
      this.detail.update((p) => (p?.role === asked.role ? { ...p, ...prompt } : p));
      // What was typed beside the text that was sent stays, and a save goes from what holds now.
      this.draft.update((draft) => {
        if (draft?.role !== asked.role) {
          return draft;
        }
        return saved && draft.text === asked.text ? null : { ...draft, revision: prompt.revision };
      });
    }
    void this.read();
  }

  /** Reads the list and, for the role of the address, its versions. Only the last read counts. */
  private async read(): Promise<void> {
    const read = ++this.reads;
    const role = this.role();
    const get = async (path: string, mayLack = false): Promise<ReadPrompts | null> => {
      const response = await this.api.get(path, AbortSignal.timeout(10_000));
      // An address may name a prompt there is not.
      if (response.status === 404 && mayLack) {
        return null;
      }
      if (!response.ok) {
        throw new Error(`${path}: ${response.status}`);
      }
      return (await response.json()) as ReadPrompts;
    };
    try {
      const [list, one] = await Promise.all([
        get('/v1/prompts'),
        role ? get(`/v1/prompts?role=${encodeURIComponent(role)}`, true) : null,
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
