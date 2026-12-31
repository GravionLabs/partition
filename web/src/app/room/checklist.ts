import { ChangeDetectionStrategy, Component, computed, effect, inject, signal, untracked } from '@angular/core';
import { RouterLink } from '@angular/router';
import { Api } from '../data/api';
import { isAdmin, Me } from '../data/me';
import type { ReadReachable, ReadSetting } from '../data/read';
import { StateStore } from '../data/state.store';
import { DocLink } from '../doc-link';
import { defaultAcceptLabel } from '../settings/labels';
import type { Repository } from '../settings/repository';

/** A read of the checklist may take this long. */
const readWithin = 30_000;

/** `unseen` is what the app cannot see, `reading` what it has no answer about yet. */
type Mark = 'done' | 'open' | 'unseen' | 'reading';

const marks: Record<Mark, { words: string; icon: string }> = {
  done: { words: 'Done', icon: 'pi pi-check-circle' },
  open: { words: 'Not done', icon: 'pi pi-circle' },
  unseen: { words: 'The app cannot see this', icon: 'pi pi-eye-slash' },
  reading: { words: 'Reading …', icon: 'pi pi-hourglass' },
};

interface Step {
  id: 'worker' | 'repository' | 'grant' | 'app' | 'label' | 'ready';
  title: string;
  mark: Mark;
}

/** What GET /v1/github/repositories answered: the list, that there is no app, or nothing usable. */
type Reach = ReadReachable | 'no_github' | 'failed' | null;

/**
 * The steps from a new instance to its first delivery, each with what the app can read of it
 * (docs/web-app.md, "First steps"). The grant and the accept label are not readable.
 */
@Component({
  selector: 'app-checklist',
  imports: [DocLink, RouterLink],
  changeDetection: ChangeDetectionStrategy.OnPush,
  styles: `
    :host {
      display: block;
      max-width: 48rem;
      overflow-wrap: anywhere;
    }
    ol {
      margin: 0;
      padding: 0;
      list-style: none;
      counter-reset: step;
    }
    li {
      counter-increment: step;
      margin-bottom: var(--h-space-2);
      padding: var(--h-space-4);
      border: 1px solid var(--h-content-border-color);
      border-radius: var(--h-border-radius-md);
    }
    li.next {
      border: 2px solid var(--h-primary-color);
    }
    h3 {
      margin: 0 0 var(--h-space-2);
      font-size: var(--h-font-size-md);
    }
    h3::before {
      content: counter(step) '. ';
    }
    p {
      margin: var(--h-space-2) 0 0;
    }
    .mark {
      margin: 0;
      font-weight: 600;
    }
    a {
      color: var(--h-primary-color);
      text-decoration: underline;
    }
    .links {
      display: flex;
      flex-wrap: wrap;
      gap: var(--h-space-2) var(--h-space-4);
    }
  `,
  template: `
    <ol>
      @for (step of steps(); track step.id) {
        <li
          [class.next]="step.id === next()"
          [attr.aria-current]="step.id === next() ? 'step' : null"
          [attr.data-step]="step.id"
          [attr.data-mark]="step.mark"
        >
          <h3>{{ step.title }}</h3>
          <p class="mark">
            <i [class]="marks[step.mark].icon" aria-hidden="true"></i>
            {{ marks[step.mark].words }}
          </p>
          @switch (step.id) {
            @case ('worker') {
              <p>A worker runs the sessions on a machine of yours.</p>
              @if (known() && !admin()) {
                <p class="who">Only an admin adds a worker.</p>
              }
              <p class="links">
                @if (admin()) {
                  <a routerLink="/settings/workers">Add a worker</a>
                }
                <app-doc-link name="docs/running.md" section="6-start-the-workers" label="Guide: start the workers" />
              </p>
            }
            @case ('repository') {
              <p>A repository starts switched off, and its issues are taken once it is on.</p>
              @if (known() && !admin()) {
                <p class="who">
                  Only an admin adds a repository; an admin, or its user with the role operator,
                  switches it on.
                </p>
              }
              <p class="links">
                <a routerLink="/settings/repositories">Settings of the repositories</a>
                <app-doc-link
                  name="docs/running.md"
                  section="3-the-user-the-repository-and-the-tokens"
                  label="Guide: the user and the repository"
                />
              </p>
            }
            @case ('grant') {
              <p>
                The user of a repository needs the grant to work on it, which can also be taken away
                again. A person on <code>server</code> gives it with
                <code>{{ grant() }}</code>
              </p>
              <p class="links">
                <app-doc-link name="docs/running.md" section="take-a-right-away" label="Guide: rights of a user" />
              </p>
            }
            @case ('app') {
              @if (known() && !admin()) {
                <p class="who">Only an admin is shown what the GitHub App reaches: ask an admin.</p>
              } @else if (reach() === 'no_github') {
                <p>This instance has no GitHub App.</p>
              } @else if (reach() === 'failed') {
                <p>The list of the repositories of the GitHub App could not be read.</p>
              } @else if (step.mark === 'unseen') {
                <p>The repositories of some installations could not be read.</p>
              } @else {
                <p>The GitHub App has to be installed for the repository.</p>
              }
              <p class="links">
                @if (reach() === 'no_github') {
                  <app-doc-link name="docs/github-app.md" section="create-your-app" label="Guide: create your app" />
                } @else {
                  <app-doc-link name="docs/github-app.md" section="settings-of-the-app" label="Guide: the GitHub App" />
                }
              </p>
            }
            @case ('label') {
              <p>
                The repository on GitHub needs the accept label
                @if (labels().names) {
                  <code>{{ labels().names }}</code
                  >{{ labels().hidden ? ' or that of the instance.' : '.' }}
                } @else {
                  of the instance.
                }
              </p>
              <p>A person with write access to the repository creates it there.</p>
              @if (known() && !admin()) {
                <p class="who">Only an admin changes the name of the label of the instance.</p>
              }
              <p class="links">
                @if (admin()) {
                  <a routerLink="/settings/labels">Settings of the labels</a>
                }
                <app-doc-link name="docs/running.md" section="check-a-repository" label="Guide: check a repository" />
              </p>
            }
            @case ('ready') {
              <p>
                A person with write access to the repository gives an issue the accept label and the
                ready mark, with <code>partition issue ready &lt;owner/repo#n&gt;</code>.
              </p>
              @if (unread().length) {
                <p>Not read yet, so what waits there is unknown: {{ unread().join(', ') }}.</p>
              }
              <p class="links">
                <app-doc-link name="docs/items.md" section="mark-an-issue-as-ready" label="Guide: mark an issue as ready" />
              </p>
            }
          }
        </li>
      }
    </ol>
  `,
})
export class Checklist {
  private readonly api = inject(Api);
  private readonly me = inject(Me);
  private readonly store = inject(StateStore);
  protected readonly marks = marks;

  private readonly settings = signal<ReadSetting[] | 'failed' | null>(null);
  protected readonly reach = signal<Reach>(null);
  /** The reads of the settings: the last asked for, and the last one taken. */
  private asked = 0;
  private taken = 0;
  private reached = false;

  protected readonly known = computed(() => this.me.me() !== null);
  protected readonly admin = computed(() => isAdmin(this.me.me()));
  protected readonly unread = computed(() => this.store.state()?.unread_repos ?? []);

  private readonly repositories = computed(() => {
    const settings = this.settings();
    return Array.isArray(settings)
      ? settings
          .filter((s) => s.name === 'repository' && s.repo && s.value)
          .map((s) => ({ repo: s.repo!, value: s.value as Repository }))
      : [];
  });

  /** The command that gives the grant, for the first repository that is known. */
  protected readonly grant = computed(() => {
    const first = this.repositories()[0];
    return `partition user grant ${first?.value.user ?? '<user>'} ${first?.repo ?? '<owner/repo>'}`;
  });

  /**
   * The names of the accept label as far as the person is shown them, and whether the label of the
   * instance counts too, which only an admin is shown.
   */
  protected readonly labels = computed(() => {
    const settings = this.settings();
    const stored = Array.isArray(settings)
      ? (settings.find((s) => s.name === 'accept_label')?.value as string | null | undefined)
      : null;
    const instance = stored ?? (this.admin() ? defaultAcceptLabel : null);
    const each = this.repositories().map((r) => r.value.accept_label ?? instance);
    const all = each.length ? each : [instance];
    return {
      names: [...new Set(all.filter((name) => name !== null))].join(', '),
      hidden: all.includes(null),
    };
  });

  private readonly workerMark = computed<Mark>(() =>
    this.store.state()?.workers.some((w) => w.last_seen) ? 'done' : 'open',
  );

  private readonly repositoryMark = computed<Mark>(() => {
    const settings = this.settings();
    if (settings === null) {
      return 'reading';
    }
    if (settings === 'failed') {
      return 'unseen';
    }
    return this.repositories().some((r) => r.value.on) ? 'done' : 'open';
  });

  /** Of the repositories that are on, or of all added while none is. */
  private readonly appMark = computed<Mark>(() => {
    if (!this.known()) {
      return 'reading';
    }
    if (!this.admin()) {
      return 'unseen';
    }
    const reach = this.reach();
    if (reach === 'no_github') {
      return 'open';
    }
    if (reach === 'failed') {
      return 'unseen';
    }
    if (reach === null || this.settings() === null) {
      return 'reading';
    }
    if (this.settings() === 'failed') {
      return 'unseen';
    }
    const all = this.repositories();
    const on = all.filter((r) => r.value.on);
    const listed = new Set(reach.repositories.map((r) => r.repo.toLowerCase()));
    if ((on.length ? on : all).some((r) => listed.has(r.repo.toLowerCase()))) {
      return 'done';
    }
    // What is missing may be in an installation that was not read.
    return all.length && reach.unread.length ? 'unseen' : 'open';
  });

  protected readonly steps = computed<Step[]>(() => {
    const state = this.store.state();
    const ready = !!state && (state.items.length > 0 || !!state.blocked_issues?.length);
    return [
      { id: 'worker', title: 'A worker was seen', mark: this.workerMark() },
      { id: 'repository', title: 'A repository is added and switched on', mark: this.repositoryMark() },
      { id: 'grant', title: 'Its user may work on it', mark: 'unseen' },
      { id: 'app', title: 'The GitHub App reaches it', mark: this.appMark() },
      { id: 'label', title: 'The accept label exists', mark: 'unseen' },
      { id: 'ready', title: 'An issue is ready', mark: ready ? 'done' : 'open' },
    ];
  });

  /** The first step that is not done; none while a step before it is still read. */
  protected readonly next = computed(() => {
    const first = this.steps().find((s) => s.mark === 'open' || s.mark === 'reading');
    return first?.mark === 'open' ? first.id : null;
  });

  constructor() {
    // A change of a setting is an event, and the state is read anew for it.
    effect(() => {
      this.store.state();
      untracked(() => {
        void this.me.read();
        void this.readSettings();
      });
    });
    // Once, as soon as the person is known to be an admin: the dispatcher asks GitHub.
    effect(() => {
      if (this.admin() && !this.reached) {
        this.reached = true;
        untracked(() => void this.readReach());
      }
    });
  }

  private async readSettings(): Promise<void> {
    const number = ++this.asked;
    let read: ReadSetting[] | null = null;
    try {
      const response = await this.api.get('/v1/settings', AbortSignal.timeout(readWithin));
      if (response.ok) {
        read = ((await response.json()) as { settings?: ReadSetting[] }).settings ?? null;
      }
    } catch {
      // As an answer that is not one.
    }
    if (number < this.taken) {
      return;
    }
    this.taken = number;
    // A failed read keeps what was read before.
    this.settings.update((before) => read ?? (Array.isArray(before) ? before : 'failed'));
  }

  private async readReach(): Promise<void> {
    let reach: Reach = 'failed';
    try {
      const response = await this.api.get('/v1/github/repositories', AbortSignal.timeout(readWithin));
      const body = (await response.json()) as Partial<ReadReachable> & { error?: string };
      if (response.ok && body.repositories && body.unread) {
        reach = body as ReadReachable;
      } else if (response.status === 404 && body.error === 'no_github') {
        reach = 'no_github';
      }
    } catch {
      // As an answer that is not one.
    }
    this.reach.set(reach);
  }
}
