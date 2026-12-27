import {
  ChangeDetectionStrategy,
  Component,
  computed,
  DestroyRef,
  effect,
  ElementRef,
  inject,
  signal,
  TemplateRef,
  untracked,
  viewChild,
} from '@angular/core';
import { takeUntilDestroyed } from '@angular/core/rxjs-interop';
import { NavigationEnd, Router } from '@angular/router';
import { HxButton, HxDialog, HxField, HxInput, HxMessage, HxRadio, HxSelect, HxTooltip } from '@gravionlabs/helix-ui';
import { filter } from 'rxjs';
import { Api, SessionEnded, TokenNotRenewed } from '../data/api';
import { Follower } from '../data/follower';
import { isAdmin, isOperator, Me } from '../data/me';
import type { ReadPause, ReadSetting } from '../data/read';
import { StateStore } from '../data/state.store';
import { exact } from '../room/time';
import { PauseAction } from './pause-action';

/** A pause or unpause without an answer after this long is taken as lost. */
export const pauseWithin = 30_000;

/** The scope of the instance in the choice; a repository has a slash in its name. */
const instance = 'instance';

const unknownOutcome = 'it is not known whether the change was made. The state is read anew.';

/** What each refusal of POST /v1/pause and /v1/unpause says to the person (docs/read.md). */
export const pauseRefusals: Record<string, string> = {
  no_right:
    'You may not do this. The instance needs the admin role; a repository also takes the ' +
    'operator role of its user.',
  account_not_linked: 'Your account is not linked to a user, so it may not pause or unpause.',
  no_repo: 'This repository is granted to no user, so it cannot be paused.',
  invalid: 'The dispatcher could not read the request. Reload the page and try again.',
  too_large: 'The request is too large. Give a shorter reason.',
};

type Kind = 'new_items' | 'all';

/** What a pause stops, the milder one first. */
const kinds: { value: Kind; label: string; says: string }[] = [
  {
    value: 'new_items',
    label: 'New items only',
    says: 'No new item starts. Items in work go on: reviews, fixes and merges.',
  },
  {
    value: 'all',
    label: 'Everything',
    says: 'No new session starts and nothing is merged. Sessions that run go on.',
  },
];

/** Below this width the button of the top bar has its icon alone. */
const narrowQuery = '(width < 640px)';

/** A scope as a sentence names it; without a repository it is the instance. */
const named = (repo?: string) => repo || 'the instance';

/**
 * The pauses that hold, on every page, and the writes that set and lift one (docs/queue.md). The
 * button that sets one is in the top bar (`PauseAction`).
 */
@Component({
  selector: 'app-pause',
  imports: [HxButton, HxDialog, HxField, HxInput, HxMessage, HxRadio, HxSelect, HxTooltip],
  changeDetection: ChangeDetectionStrategy.OnPush,
  styles: `
    :host {
      display: block;
      overflow-wrap: anywhere;
    }
    hx-field {
      display: block;
      margin-bottom: 0.75rem;
    }
    hx-message {
      display: block;
      margin-bottom: 0.5rem;
    }
    .pause {
      display: flex;
      flex-wrap: wrap;
      align-items: center;
      justify-content: space-between;
      gap: 0.5rem;
    }
    .pause p {
      margin: 0;
    }
    [role='status']:empty {
      margin: 0;
    }
    fieldset {
      margin: 0 0 var(--h-space-3);
      padding: 0;
      border: 0;
    }
    legend {
      margin-bottom: var(--h-space-1);
      padding: 0;
    }
    .kind {
      display: flex;
      align-items: flex-start;
      gap: var(--h-space-2);
      padding: var(--h-space-1) 0;
    }
    .kind input {
      flex: none;
    }
    .kind small {
      display: block;
      color: var(--h-text-muted-color);
    }
    input:not([type='radio']) {
      box-sizing: border-box;
      width: 100%;
    }
  `,
  template: `
    <!-- Rendered in the top bar. -->
    <ng-template #action>
      @if (offered()) {
        <button
          hx-button
          class="pause-action"
          type="button"
          severity="secondary"
          size="small"
          hx-tooltip="Pause"
          [hxTooltipDisabled]="!narrow()"
          [iconOnly]="narrow()"
          [attr.aria-label]="narrow() ? 'Pause' : null"
          [loading]="!!sending()"
          (click)="askPause()"
        >
          <i class="pi pi-pause" aria-hidden="true"></i>
          @if (!narrow()) {
            Pause
          }
        </button>
      }
    </ng-template>

    <!-- Always there, so that a pause that appears is announced. -->
    <div class="pauses" aria-live="polite">
      @for (pause of pauses(); track pause.repo ?? '') {
        <hx-message severity="warn" icon="pi pi-pause">
          <div class="pause">
            <div>
              <p>
                <strong>{{ pause.kind === 'new_items' ? 'New items paused' : 'Everything paused' }}: {{ pause.repo ? 'repository ' + pause.repo : 'the instance' }}</strong>
              </p>
              <p>{{ pause.reason ? 'Reason: ' + pause.reason : 'No reason was given.' }}</p>
              <p>By {{ pause.by }}, since {{ since(pause) }}.</p>
            </div>
            @if (mayChange(pause.repo)) {
              <button
                hx-button
                type="button"
                severity="secondary"
                [attr.aria-label]="'Unpause ' + name(pause.repo)"
                [disabled]="!!sending()"
                [loading]="sending() === scopeOf(pause.repo)"
                (click)="askUnpause(pause)"
              >
                Unpause
              </button>
            }
          </div>
        </hx-message>
      }
    </div>
    <p #answer role="status" tabindex="-1">{{ message() }}</p>

    <hx-dialog
      [(visible)]="pausing"
      header="Pause new work"
      [closable]="false"
      size="sm"
    >
      @if (pausing()) {
        <form novalidate (submit)="$event.preventDefault(); confirmPause()">
          <fieldset>
            <legend>What stops</legend>
            @for (option of kinds; track option.value) {
              <label class="kind">
                <input
                  hx-radio
                  type="radio"
                  name="kind"
                  [value]="option.value"
                  [checked]="kind() === option.value"
                  (change)="choose(option.value)"
                />
                <span>
                  {{ option.label }}
                  <small>{{ option.says }}</small>
                </span>
              </label>
            }
          </fieldset>
          <hx-field label="Scope" [error]="scopeError()">
            <hx-select
              fluid
              placeholder="Choose what to pause"
              optionLabel="label"
              optionValue="value"
              [options]="scopes()"
              [value]="scope()"
              (valueChange)="scope.set($any($event)); scopeError.set('')"
            />
          </hx-field>
          @if (repositories() === 'failed') {
            <p role="alert">The repositories could not be read. Close this and try again.</p>
          } @else if (repositories() && !scopes().length) {
            <p>There is nothing you may pause that is not paused already.</p>
          }
          <hx-field label="Reason" [error]="reasonError()">
            <input
              hx-input
              name="reason"
              autocomplete="off"
              maxlength="1000"
              [value]="reason()"
              (input)="reason.set($any($event.target).value); reasonError.set('')"
            />
          </hx-field>
        </form>
      }
      <div hxDialogFooter>
        <button hx-button type="button" variant="text" (click)="pausing.set(false)">Cancel</button>
        <button hx-button type="button" severity="danger" (click)="confirmPause()">Pause</button>
      </div>
    </hx-dialog>

    <hx-dialog
      [visible]="!!unpausing()"
      (visibleChange)="$event || unpausing.set(null)"
      [header]="'Unpause ' + name(unpausing()?.repo) + '?'"
      [closable]="false"
      size="sm"
    >
      @if (unpausing(); as pause) {
        @if (pause.repo && instancePaused()) {
          <p>The instance stays paused, so no new work starts there yet.</p>
        } @else if (pause.repo && newItemsPaused()) {
          <p>New items stay paused in the instance. What was held back otherwise goes on.</p>
        } @else if (pause.kind === 'new_items') {
          <p>New items start again.</p>
        } @else {
          <p>New work starts again, and what was held back goes on.</p>
        }
      }
      <div hxDialogFooter>
        <button hx-button type="button" variant="text" (click)="unpausing.set(null)">Cancel</button>
        <button hx-button type="button" (click)="confirmUnpause()">Unpause</button>
      </div>
    </hx-dialog>
  `,
})
export class Pause {
  private readonly api = inject(Api);
  private readonly follower = inject(Follower);
  private readonly store = inject(StateStore);
  private readonly me = inject(Me);
  private readonly router = inject(Router);
  private readonly answer = viewChild.required<ElementRef<HTMLElement>>('answer');
  private readonly action = viewChild.required<TemplateRef<unknown>>('action');
  protected readonly narrow = signal(false);

  protected readonly pauses = computed(() => this.store.state()?.pauses ?? []);
  protected readonly instancePaused = computed(() => this.pauses().some((p) => !p.repo && !p.kind));
  protected readonly newItemsPaused = computed(() =>
    this.pauses().some((p) => !p.repo && p.kind === 'new_items'),
  );
  protected readonly offered = computed(() => {
    const me = this.me.me();
    return isAdmin(me) || isOperator(me);
  });

  /** The scope whose request is on its way, else empty. One at a time. */
  protected readonly sending = signal('');
  protected readonly message = signal('');
  protected readonly pausing = signal(false);
  protected readonly unpausing = signal<ReadPause | null>(null);
  protected readonly kinds = kinds;
  protected readonly kind = signal<Kind>('new_items');
  protected readonly scope = signal<string | null>(null);
  protected readonly reason = signal('');
  protected readonly scopeError = signal('');
  protected readonly reasonError = signal('');
  /** The repositories of the settings; null while they are read. */
  protected readonly repositories = signal<ReadSetting[] | 'failed' | null>(null);

  /** What the person may pause and is not paused; a pause of everything replaces one of new items. */
  protected readonly scopes = computed(() => {
    const all = this.kind() === 'all';
    const held = this.pauses().filter((p) => !(all && p.kind === 'new_items'));
    const paused = new Set(held.map((p) => this.scopeOf(p.repo).toLowerCase()));
    const read = this.repositories();
    const repos = Array.isArray(read)
      ? read.flatMap((s) =>
          s.name === 'repository' && s.repo && s.value && this.mayChange(s.repo, s.user)
            ? [s.repo]
            : [],
        )
      : [];
    return [
      ...(this.mayChange() ? [{ value: instance, label: 'The whole instance' }] : []),
      ...repos.sort().map((repo) => ({ value: repo, label: repo })),
    ].filter((o) => !paused.has(o.value.toLowerCase()));
  });

  constructor() {
    const topbar = inject(PauseAction);
    const destroyed = inject(DestroyRef);
    effect(() => topbar.template.set(this.action()));
    destroyed.onDestroy(() => topbar.template.set(undefined));
    const width = window.matchMedia(narrowQuery);
    const resized = () => this.narrow.set(width.matches);
    resized();
    width.addEventListener('change', resized);
    destroyed.onDestroy(() => width.removeEventListener('change', resized));
    // Who the person is; a failed read is tried again with the next state.
    effect(() => {
      this.store.state();
      untracked(() => void this.me.read());
    });
    // What was said belongs to the page it was said on.
    this.router.events
      .pipe(
        filter((e) => e instanceof NavigationEnd),
        takeUntilDestroyed(),
      )
      .subscribe(() => this.message.set(''));
  }

  protected name(repo?: string): string {
    return named(repo);
  }

  protected scopeOf(repo?: string): string {
    return repo || instance;
  }

  protected since(pause: ReadPause): string {
    return exact(Date.parse(pause.since));
  }

  /**
   * Whether the person may pause or unpause the instance, or a repository. The state and the
   * settings name an operator only repositories of their user.
   */
  protected mayChange(repo?: string, user?: string): boolean {
    const me = this.me.me();
    return isAdmin(me) || (!!repo && isOperator(me) && (user === undefined || user === me?.user));
  }

  protected askPause(): void {
    if (this.sending()) {
      return;
    }
    this.message.set('');
    this.kind.set('new_items');
    this.reason.set('');
    this.scopeError.set('');
    this.reasonError.set('');
    this.scope.set(null);
    this.repositories.set(null);
    this.pausing.set(true);
    void this.readRepositories();
  }

  protected choose(kind: Kind): void {
    this.kind.set(kind);
    if (!this.scopes().some((o) => o.value === this.scope())) {
      this.scope.set(null);
    }
  }

  protected askUnpause(pause: ReadPause): void {
    if (!this.sending()) {
      this.message.set('');
      this.unpausing.set(pause);
    }
  }

  protected async confirmPause(): Promise<void> {
    if (!this.pausing() || this.sending()) {
      return;
    }
    const scope = this.scopes().find((o) => o.value === this.scope())?.value;
    const reason = this.reason().trim();
    this.scopeError.set(scope ? '' : 'Choose what to pause.');
    this.reasonError.set(reason ? '' : 'Give a reason.');
    if (!scope || !reason) {
      return;
    }
    this.pausing.set(false);
    await this.send('pause', scope === instance ? undefined : scope, reason, this.kind());
  }

  protected async confirmUnpause(): Promise<void> {
    const pause = this.unpausing();
    if (!pause || this.sending()) {
      return;
    }
    this.unpausing.set(null);
    await this.send('unpause', pause.repo);
  }

  private async send(
    verb: 'pause' | 'unpause',
    repo?: string,
    reason?: string,
    kind?: Kind,
  ): Promise<void> {
    this.sending.set(this.scopeOf(repo));
    const request = new AbortController();
    const unanswered = setTimeout(() => request.abort(), pauseWithin);
    try {
      const response = await this.api.post(`/v1/${verb}`, { repo, kind, reason }, request.signal);
      const body = (await response.json().catch(() => ({}))) as {
        error?: string;
        changed?: boolean;
        replaced?: boolean;
        pauses?: ReadPause[];
      };
      if (!response.ok) {
        this.say(this.refusal(verb, response.status, body.error));
      } else if (verb === 'pause') {
        this.say(
          body.changed === false
            ? `Nothing was changed: ${named(repo)} was paused already, and that pause stays.`
            : kind === 'new_items'
              ? `Paused new items of ${named(repo)}. Items in work go on.`
              : `Paused ${named(repo)}. Sessions that run go on.` +
                (body.replaced ? ' This replaces the pause of new items.' : ''),
        );
      } else {
        const done =
          body.changed === false
            ? `Nothing was changed: ${named(repo)} was not paused.`
            : `Unpaused ${named(repo)}.`;
        const held = repo ? body.pauses?.find((p) => !p.repo) : undefined;
        const rest = held?.kind
          ? 'New items stay paused in the instance.'
          : 'The instance stays paused.';
        this.say(held ? `${done} ${rest}` : done);
      }
    } catch (error) {
      if (error instanceof TokenNotRenewed) {
        this.say('Your sign-in could not be renewed. Nothing was changed; try again.');
      } else if (!(error instanceof SessionEnded)) {
        this.say(`No answer came, so ${unknownOutcome}`);
      }
    } finally {
      clearTimeout(unanswered);
      this.sending.set('');
      // Also ends the view for an ended session.
      void this.follower.reread();
    }
  }

  private refusal(verb: string, status: number, code?: string): string {
    if (status === 403) {
      // The roles may have changed.
      this.me.forget();
    }
    if (code && Object.hasOwn(pauseRefusals, code)) {
      return pauseRefusals[code];
    }
    if (status >= 500) {
      return `The dispatcher failed, so ${unknownOutcome}`;
    }
    const why = code ? `, code ${code}` : '';
    return `The dispatcher refused the ${verb} (status ${status}${why}).`;
  }

  private say(message: string): void {
    this.message.set(message);
    // The button may be gone; the focus goes to what says why.
    this.answer().nativeElement.focus();
  }

  private async readRepositories(): Promise<void> {
    let read: ReadSetting[] | 'failed' = 'failed';
    try {
      const response = await this.api.get('/v1/settings', AbortSignal.timeout(10_000));
      if (response.ok) {
        read = ((await response.json()) as { settings: ReadSetting[] }).settings;
      }
    } catch {
      // Said in the dialog.
    }
    this.repositories.set(read);
    // The repository of the filter, or the only scope there is.
    const scopes = this.scopes();
    const shown = this.router.parseUrl(this.router.url).queryParams['repo'];
    if (this.scope() === null) {
      const only = scopes.length === 1 ? scopes[0].value : undefined;
      this.scope.set(scopes.find((o) => o.value === shown)?.value ?? only ?? null);
    }
  }
}
