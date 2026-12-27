import { DocLink } from '../doc-link';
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
  linkedSignal,
  signal,
  untracked,
  viewChild,
} from '@angular/core';
import { toSignal } from '@angular/core/rxjs-interop';
import { ActivatedRoute, Router } from '@angular/router';
import {
  HX_SETTINGS_GROUP_GENERAL,
  HxSettingItemTemplate,
  HxSettingsRegistry,
  HxSettingsView,
  type HxSettingsPage,
} from '@gravionlabs/helix-app';
import { HxButton, HxDialog, HxField } from '@gravionlabs/helix-ui';
import { map } from 'rxjs';
import { Additions } from './additions';
import { Api } from '../data/api';
import { changes, isAdmin, isOperator, Me, operates } from '../data/me';
import { StateStore } from '../data/state.store';
import { PageTitle } from '../page-title';
import type { ReadMe, ReadSetting, ReadWorker } from '../data/read';
import { Ago } from '../room/ago';
import { injectNow } from '../room/page';
import { CostLimitForm } from './cost-limit-form';
import { LabelForm } from './label-form';
import { Prompts } from './prompts';
import { browserZone } from '../room/format';
import { defaultAcceptLabel, fixedLabels } from './labels';
import { RepositoryAddForm } from './repository-add-form';
import { RepositorySettings } from './repository-settings';
import { RepositoryTable } from './repository-table';
import { type Repository, reviewKind } from './repository';
import { ScheduleForm } from './schedule-form';
import { rowStyles } from './setting-form';
import { Sends } from './setting-save';
import { nowAndNext } from './slots';
import { describe, type Schedule } from './values';
import { WorkerFileKeys } from './worker-file-keys';
import { WorkerSettings } from './worker-settings';
import { WorkerSlots } from './worker-slots';
import { WorkerTable } from './worker-table';
import type { WorkerValues } from './worker-values';
import { Workers, type WorkerName } from './workers';

/** Below this width the view shows one column: first the list, then the page. */
export const narrowBelow = '(max-width: 640px)';

/** The titles of the pages of the view that are not of one worker. */
const titles = {
  'cost-limit': 'Cost limit',
  repositories: 'Repositories',
  labels: 'Labels',
  prompts: 'Prompts',
  'all-workers': 'All workers',
  workers: 'Add a worker',
} as const;

const workersGroup = 'workers';
const addWorkerPage = 'workers';
const allWorkersPage = 'all-workers';
const costPage = 'cost-limit';
const repositoriesPage = 'repositories';
const labelsPage = 'labels';
const promptsPage = 'prompts';

/** The address of the dialog of a repository below `/settings`. A name may have a dot, so one
 * more segment follows it, as for a worker. */
const repositoryDialog = (repo: string) => `${repositoriesPage}/${repo}/settings`;

const repositoryAddress = /^repositories\/([^/]+\/[^/]+)\/settings$/;

/** The item of the slots on the page of the worker whose schedule item is `item`. */
const slotsItem = (item: string) => `slots ${item}`;

/** The item of the settings on the page of the worker whose schedule item is `item`. */
const settingsItem = (item: string) => `settings ${item}`;

/** The item of the actions on the page of the worker whose schedule item is `item`. */
const actionsItem = (item: string) => `actions ${item}`;

/** The id of the page of a worker, which is also its path below `/settings`. A worker name may
 * have a dot, and the dispatcher takes a last segment with a dot for a file, so one more follows. */
const workerPage = (user: string, worker: string) => `workers/${user}/${worker}/schedule`;

const keyOf = (s: { name: string; repo?: string; user?: string; worker?: string }) =>
  `${s.name} ${s.repo?.toLowerCase() ?? ''} ${s.user ?? ''} ${s.worker ?? ''}`;

interface Card {
  id: string;
  page: string;
  title: string;
  setting: ReadSetting;
  mayChange: boolean;
  lines: string[];
  /** Why the card is read-only. */
  why: string;
}

/** The page of a worker: its schedule, its slots as the state has them and its limit by hand. */
interface WorkerCard extends Card {
  user: string;
  name: string;
  /** Absent for a worker only its schedule names. */
  worker?: ReadWorker;
  /** Why the person may not set a limit; empty when they may. */
  limitWhy: string;
  /** What applies now and what comes next. */
  next: string[];
  /** The settings of this worker in the store. */
  values: ReadSetting;
}

/** Which role the limit of a worker lacks (docs/read.md, "Limit the slots of a worker"). */
function limitWhy(me: ReadMe, user: string): string {
  if (operates(me, user)) {
    return '';
  }
  const operator = isOperator(me);
  const admin = isAdmin(me);
  if (user === me.user) {
    return admin
      ? 'Read-only: the operator role is missing; the admin role alone sets no limit.'
      : 'Read-only: the operator role is missing.';
  }
  if (operator) {
    return "Read-only: the admin role is missing, which another user's worker needs too.";
  }
  return admin
    ? 'Read-only: the operator role is missing; the admin role alone sets no limit.'
    : "Read-only: the operator and admin roles are missing, which another user's worker needs.";
}

/** A page of the view; what it shows is rendered by the item template of the settings page. */
function page(
  entry: {
    id: string;
    group: string;
    title: string;
    order?: number;
    wide?: boolean;
  },
  ...parts: [section: string, item: string, label: string][]
): HxSettingsPage {
  const sections = parts.map(([title, item, label]) => ({
    id: title.toLowerCase(),
    title,
    items: [{ id: item, label, kind: 'readonly' as const, value: () => '' }],
  }));
  return { ...entry, sections: () => sections };
}

/**
 * The cost limit of the day, the settings, slots and schedules of the workers, the workers themselves, the repositories and the labels
 * of the instance, to read and to change, in the settings view of Helix. The address names the page
 * of the view.
 */
@Component({
  selector: 'app-settings-page',
  imports: [DocLink, 
    Ago,
    CostLimitForm,
    HxButton,
    HxDialog,
    HxField,
    HxSettingItemTemplate,
    HxSettingsView,
    LabelForm,
    Prompts,
    RepositoryAddForm,
    RepositorySettings,
    RepositoryTable,
    ScheduleForm,
    WorkerFileKeys,
    WorkerSettings,
    WorkerSlots,
    WorkerTable,
    Workers,
  ],
  providers: [Additions, Sends],
  changeDetection: ChangeDetectionStrategy.OnPush,
  styles: [
    rowStyles,
    `
      :host {
        display: flex;
        flex-direction: column;
        height: 100%;
        min-height: 0;
        overflow-wrap: anywhere;
      }
      .add {
        margin: 0 0 var(--h-space-3);
      }
      .back {
        align-self: flex-start;
      }
      .worker-actions {
        display: flex;
        flex-wrap: wrap;
        gap: var(--h-space-2);
      }
      ul {
        margin: 0;
        padding: 0;
        list-style: none;
      }
      h3 {
        margin: var(--h-space-4) 0 var(--h-space-1);
        font-size: var(--h-font-size-sm);
      }
      dt {
        margin-top: var(--h-space-2);
        font-weight: 600;
      }
      dd {
        margin: 0;
      }
    `,
  ],
  template: `
    @if (failed()) {
      <p role="alert">The settings cannot be read. The app tries again with the next state.</p>
    }
    @if (cards(); as cards) {
      @if (narrow() && shown()) {
        <button hx-button variant="text" severity="secondary" class="back" type="button" (click)="open('')">
          <i class="pi pi-arrow-left" aria-hidden="true"></i> All settings
        </button>
      }
      <hx-settings-view
        [narrow]="narrow()"
        [page]="shown()"
        (pageChange)="open($event)"
        [(collapsed)]="collapsed"
      >
        <ng-template hxSettingItem let-item>
          @if (item.id === 'cost') {
            @if (cards.cost; as card) {
              <hx-field label="In force" hint="What holds now" group>
                <ul class="value">
                  @for (line of card.lines; track $index) {
                    <li>{{ line }}</li>
                  }
                </ul>
              </hx-field>
              <hx-field label="Last change" hint="Who set it, and when" group>
                <span class="changed">
                  @if (card.setting.at; as at) {
                    Changed by {{ card.setting.by }},
                    <app-ago [at]="at" [now]="now()" />
                  } @else {
                    Never changed.
                  }
                </span>
              </hx-field>
              <app-cost-limit-form
                [setting]="card.setting"
                [timeZone]="timeZone"
                (answered)="take($event)"
              />
            } @else {
              <hx-field
                label="In force"
                hint="Read-only: only an admin changes the cost limit, and only an admin is shown who changed it last."
                group
              >
                <ul class="value">
                  @for (line of costRead(); track $index) {
                    <li>{{ line }}</li>
                  }
                </ul>
              </hx-field>
            }
          } @else if (item.id === 'labels') {
            @if (cards.labels; as labels) {
              @for (card of labels; track card.name) {
                <app-label-form
                  [setting]="card"
                  [repositories]="cards.instanceRepositories"
                  [now]="now()"
                  (answered)="take($event)"
                />
              }
            } @else {
              <p>
                Read-only: only an admin is shown the accept label and the skip labels of the
                instance, and only an admin changes them.
              </p>
            }
            <h3>Labels with a fixed name</h3>
            <p>
              Whatever the accept label is, an issue also needs the ready mark for its current text
              (<code>partition issue ready</code>).
            </p>
            <dl>
              @for (label of fixedLabels; track label.name) {
                <dt>
                  <code>{{ label.name }}</code>
                </dt>
                <dd>{{ label.use }}</dd>
              }
            </dl>
          } @else if (item.id === 'prompts') {
            <app-prompts />
          } @else if (item.id === 'repositories') {
            <p>
              Settings that stay in the file, such as routes, flows and who releases the issues of
              faults, are not offered here: see
              <app-doc-link name="docs/configuration.md" />.
            </p>
            @if (cards.admin) {
              <p class="add">
                <button #add hx-button type="button" (click)="adding.set(true)">
                  Add repositories
                </button>
              </p>
            }
            <p class="removed" role="status">{{ removed() }}</p>
            <app-repository-table
              [settings]="cards.repositorySettings"
              [open]="opened()"
              (opened)="openRepository($event)"
            />
          } @else if (item.id === 'worker-table') {
            <app-worker-table [workers]="store.state()?.workers ?? []" [now]="now()" />
          } @else if (item.id === 'worker-defaults') {
            @if (cards.defaults; as defaults) {
              <p>A default holds for each worker without a value of its own.</p>
              <app-worker-settings
                [setting]="defaults"
                [workers]="cards.ownValues"
                [mayChange]="true"
                (answered)="take($event)"
              />
            } @else {
              <p>
                Read-only: only an admin is shown the defaults for all workers, and only an admin
                changes them.
              </p>
            }
            <app-worker-file-keys />
          } @else if (item.id === 'add-worker') {
            <p>
              A worker is started on its machine: partition starts no process there, and installs
              nothing. Adding one gives you its token once, with the steps for that machine.
            </p>
            <p class="add">
              <button hx-button type="button" (click)="workers().askAdd(cards.user)">
                Add worker
              </button>
            </p>
          } @else {
            @for (card of cards.schedules; track card.id) {
              @if (actionsItem(card.id) === item.id && cards.admin) {
                <p>
                  The worker is started on its machine: partition starts and stops no process there.
                </p>
                <p class="add worker-actions">
                  @if (card.worker) {
                    <button hx-button severity="secondary" type="button" (click)="workers().askNewToken(nameOf(card))">
                      New token
                    </button>
                  }
                  <button
                    hx-button
                    variant="outlined" severity="danger"
                    type="button"
                    (click)="workers().askRemove(nameOf(card))"
                  >
                    Remove worker
                  </button>
                </p>
              }
              @if (settingsItem(card.id) === item.id) {
                <app-worker-settings
                  [setting]="card.values"
                  [name]="card.title"
                  [defaults]="cards.defaults ? $any(cards.defaults.value) : undefined"
                  [worker]="card.worker"
                  [mayChange]="card.mayChange"
                  [why]="card.why"
                  (answered)="take($event)"
                />
                <app-worker-file-keys />
              }
              @if (slotsItem(card.id) === item.id) {
                <app-worker-slots
                  [user]="card.user"
                  [worker]="card.worker"
                  [why]="card.limitWhy"
                  [now]="now()"
                />
              }
              @if (card.id === item.id) {
                @if (card.next.length) {
                  <hx-field label="Now and next" hint="As the dispatcher says it" group>
                    <ul class="value next">
                      @for (line of card.next; track $index) {
                        <li>{{ line }}</li>
                      }
                    </ul>
                  </hx-field>
                }
                <hx-field label="In force" [hint]="card.why || 'The schedule that is set'" group>
                  <ul class="value">
                    @for (line of card.lines; track $index) {
                      <li>{{ line }}</li>
                    }
                  </ul>
                </hx-field>
                <hx-field label="Last change" hint="Who set it, and when" group>
                  <span class="changed">
                    @if (card.setting.at; as at) {
                      Changed by {{ card.setting.by }},
                      <app-ago [at]="at" [now]="now()" />
                    } @else {
                      Never changed.
                    }
                  </span>
                </hx-field>
                @if (card.mayChange) {
                  <app-schedule-form
                    [setting]="card.setting"
                    [worker]="card.title"
                    [timeZone]="timeZone"
                    (answered)="take($event)"
                  />
                }
              }
            }
          }
        </ng-template>
      </hx-settings-view>
      <app-workers (removed)="workerRemoved($event)" />

      <hx-dialog
        [visible]="!!opened() && !reopening()"
        (visibleChange)="$event || repositoryClosed()"
        [canClose]="mayClose"
        [header]="opened()"
        (hidden)="focusRow()"
      >
        @for (repo of opened() ? [opened()] : []; track repo) {
          @if (repository(); as card) {
            <app-repository-settings
              [setting]="card.setting"
              [admin]="cards.admin"
              [mayChange]="card.mayChange"
              [instanceAccept]="cards.instanceAccept"
              [now]="now()"
              [rhythm]="rhythmOf(repo)"
              (answered)="take($event)"
            />
          } @else {
            <p>There is no repository {{ repo }} that you may see.</p>
          }
        }
      </hx-dialog>
      <hx-dialog
        header="Add repositories"
        [visible]="adding() && !reopening()"
        (visibleChange)="$event || addClosed()"
        [canClose]="mayClose"
      >
        @if (adding() && cards.admin) {
          <app-repository-add-form [repositories]="cards.repositories" />
        }
      </hx-dialog>
      <hx-dialog
        header="Discard the changes?"
        size="sm"
        [visible]="asking() && !reopening()"
        (visibleChange)="$event || questionClosed()"
        [canClose]="mayKeep"
        [closable]="false"
      >
        <p>What you typed is not saved.</p>
        <div hxDialogFooter>
          <button hx-button variant="text" severity="secondary" type="button" (click)="keep()">Keep editing</button>
          <button hx-button severity="danger" type="button" (click)="discard()">Discard</button>
        </div>
      </hx-dialog>
    } @else if (!failed()) {
      <p role="status">Reading the settings …</p>
    }
  `,
})
export class SettingsPage {
  protected readonly slotsItem = slotsItem;
  protected readonly settingsItem = settingsItem;
  protected readonly actionsItem = actionsItem;
  protected readonly workers = viewChild.required(Workers);
  private readonly api = inject(Api);
  protected readonly store = inject(StateStore);
  protected readonly now = injectNow();
  protected readonly fixedLabels = fixedLabels;
  protected readonly timeZone = browserZone();
  private readonly me = inject(Me);
  /** Who the person is; a refusal of a write elsewhere does not take the settings away. */
  private readonly person = linkedSignal<ReadMe | null, ReadMe | null>({
    source: this.me.me,
    computation: (me, previous) => me ?? previous?.value ?? null,
  });
  private readonly settings = signal<ReadSetting[] | null>(null);
  protected readonly failed = signal(false);
  private reading = false;
  private again = false;

  private readonly router = inject(Router);
  private readonly registry = inject(HxSettingsRegistry);
  /** What the address names below `/settings`, `''` for nothing. */
  private readonly address = toSignal(
    inject(ActivatedRoute).url.pipe(
      map((url) =>
        url
          .slice(1)
          .map((s) => s.path)
          .join('/'),
      ),
    ),
    { initialValue: '' },
  );
  /** The page of the view; the dialog of a repository is over that of the repositories. */
  protected readonly shown = computed(() =>
    repositoryAddress.test(this.address()) ? repositoriesPage : this.address(),
  );
  /** The repository the address names, `''` for none. */
  private readonly named = computed(() => repositoryAddress.exec(this.address())?.[1] ?? '');
  /** The repository whose dialog is shown. It follows the address, unless something is typed. */
  protected readonly opened = signal('');
  protected readonly adding = signal(false);
  /** What is said after a repository was removed. */
  protected readonly removed = signal('');
  private readonly addButton = viewChild<ElementRef<HTMLButtonElement>>('add');
  /** Whether the person is asked to discard what they typed. */
  protected readonly asking = signal(false);
  /** For a moment, to open again a dialog that the back button closed. */
  protected readonly reopening = signal(false);
  private byPerson = false;
  private readonly injector = inject(Injector);
  /** Answers a navigation away from the settings that waits for that. */
  private leaving: ((leave: boolean) => void) | null = null;
  private readonly repositoryForm = viewChild(RepositorySettings);
  private readonly addForm = viewChild(RepositoryAddForm);
  private readonly host = inject<ElementRef<HTMLElement>>(ElementRef);
  private lastOpened = '';
  protected readonly collapsed = signal<string[]>([]);
  private readonly media = window.matchMedia(narrowBelow);
  protected readonly narrow = signal(this.media.matches);

  protected readonly costRead = computed(() => {
    const limit = this.store.state()?.cost_limit;
    return describe(
      'daily_cost_limit',
      limit ? { usd: limit.limit_usd, time_zone: limit.time_zone } : null,
    );
  });

  /** The state of the rhythm of project reviews of a repository. */
  protected rhythmOf(repo: string) {
    return this.store
      .state()
      ?.rhythms?.find((r) => r.repo.toLowerCase() === repo.toLowerCase() && r.kind === reviewKind);
  }

  protected readonly cards = computed(() => {
    const me = this.person();
    const settings = this.settings();
    if (!me || !settings) {
      return null;
    }
    const admin = isAdmin(me);
    const hasRole = admin || isOperator(me);
    const of = new Map(settings.map((s) => [keyOf(s), s]));
    const card = (name: ReadSetting['name'], user?: string, worker?: string): Card => {
      const id = keyOf({ name, user, worker });
      const setting = of.get(id) ?? {
        name,
        user,
        worker,
        revision: 0,
        value: null,
      };
      const mayChange = changes(me, user);
      return {
        id,
        page: workerPage(user ?? '', worker ?? ''),
        title: `${user} / ${worker}`,
        setting,
        mayChange,
        lines: describe(name, setting.value),
        why: mayChange
          ? ''
          : hasRole
            ? "Read-only: the admin role is missing, which another user's worker needs."
            : 'Read-only: your account has neither the operator nor the admin role.',
      };
    };
    // The workers of the state, and those of a schedule the state does not name.
    const workers = new Map<string, [string, string]>();
    for (const w of this.store.state()?.workers ?? []) {
      workers.set(`${w.user} / ${w.name}`, [w.user, w.name]);
    }
    for (const s of settings) {
      if ((s.name === 'schedule' || s.name === 'worker') && s.value && s.user && s.worker) {
        workers.set(`${s.user} / ${s.worker}`, [s.user, s.worker]);
      }
    }
    // Only an admin is shown the labels of the instance; one never set is not listed.
    const label = (name: 'accept_label' | 'skip_labels'): ReadSetting =>
      of.get(keyOf({ name })) ?? { name, revision: 0, value: null };
    const accept = of.get(keyOf({ name: 'accept_label' }))?.value;
    // Only an admin is shown the defaults for all workers.
    const defaults: ReadSetting | null = admin
      ? (of.get(keyOf({ name: 'worker_defaults' })) ?? {
          name: 'worker_defaults',
          revision: 0,
          value: null,
        })
      : null;
    return {
      admin,
      defaults,
      ownValues: [...workers.keys()].sort().map((title) => {
        const [user, worker] = workers.get(title)!;
        const own = of.get(keyOf({ name: 'worker', user, worker }))?.value;
        return { title, values: (own ?? null) as WorkerValues | null };
      }),
      user: me.user,
      instanceAccept: admin ? ((accept as string | null | undefined) ?? defaultAcceptLabel) : null,
      labels: admin ? [label('accept_label'), label('skip_labels')] : null,
      // Those of an admin are all, switched off ones too.
      instanceRepositories: settings
        .filter((s) => s.name === 'repository' && s.repo && s.value)
        .sort((a, b) => a.repo!.localeCompare(b.repo!))
        .map((s) => ({ repo: s.repo!, value: s.value as Repository })),
      ...repositoriesOf(
        settings
          .filter((s) => s.name === 'repository' && s.repo && s.value)
          .filter((s) => admin || (s.value as Repository).user === me.user)
          .sort((a, b) => a.repo!.localeCompare(b.repo!)),
        (value) => changes(me, value.user),
      ),
      cost: admin ? card('daily_cost_limit') : null,
      schedules: [...workers.keys()].sort().map((key): WorkerCard => {
        const [user, name] = workers.get(key)!;
        const schedule = card('schedule', user, name);
        const worker = this.store.state()?.workers.find((w) => w.user === user && w.name === name);
        return {
          ...schedule,
          user,
          name,
          worker,
          limitWhy: limitWhy(me, user),
          next: worker ? nowAndNext(worker, schedule.setting.value as Schedule | null) : [],
          values: card('worker', user, name).setting,
        };
      }),
    };
  });

  /** The repository of the open dialog. */
  protected readonly repository = computed(() => {
    const name = this.opened().toLowerCase();
    return this.cards()?.repositories.find((r) => r.repo.toLowerCase() === name);
  });

  /** The pages of the view; they change only with the workers that are listed. */
  private readonly pages = computed(
    () => {
      const cards = this.cards();
      return cards
        ? {
            admin: cards.admin,
            // Without the admin role and without a worker the group is not there.
            all: cards.admin || cards.schedules.length > 0,
            workers: cards.schedules.map((c) => ({
              id: c.page,
              item: c.id,
              title: c.title,
            })),
          }
        : null;
    },
    { equal: (a, b) => JSON.stringify(a) === JSON.stringify(b) },
  );

  constructor() {
    inject(Additions).answered = (setting) => this.take(setting);
    const resize = () => this.narrow.set(this.media.matches);
    this.media.addEventListener('change', resize);
    inject(DestroyRef).onDestroy(() => this.media.removeEventListener('change', resize));
    this.registerPages();
    this.nameInBreadcrumb();

    // The dialog follows the address, also with the back button; what is typed is not lost.
    effect(() => {
      const named = this.named();
      untracked(() => {
        if (named === this.opened()) {
          this.asking.set(false);
        } else if (this.repositoryForm()?.dirty()) {
          this.asking.set(true);
        } else {
          this.show(named);
        }
      });
    });

    // A change is an event, and the state is read anew for it.
    effect(() => {
      this.store.state();
      untracked(() => void this.read());
    });
  }

  /**
   * Names what the address shows at the end of the breadcrumb: the repository of an open dialog,
   * else the page. An address that names no page the person has adds nothing to "Settings".
   */
  private nameInBreadcrumb(): void {
    const title = inject(PageTitle);
    effect(() => {
      const shown = this.shown();
      const pages = this.pages();
      const has =
        shown !== addWorkerPage && shown !== allWorkersPage
          ? true
          : shown === addWorkerPage
            ? pages?.admin
            : pages?.all;
      title.thing.set(
        this.named() ||
          (has && Object.hasOwn(titles, shown) ? titles[shown as keyof typeof titles] : '') ||
          (pages?.workers.find((w) => w.id === shown)?.title ?? ''),
      );
    });
    inject(DestroyRef).onDestroy(() => title.thing.set(''));
  }

  /** Puts the pages into the registry of the view, and takes them out again with this page. */
  private registerPages(): void {
    effect((onCleanup) => {
      const pages = this.pages();
      if (!pages) {
        return;
      }
      untracked(() => {
        const general = HX_SETTINGS_GROUP_GENERAL;
        const remove = [
          this.registry.registerGroup({
            id: workersGroup,
            title: 'Workers',
            order: 1100,
          }),
          this.registry.registerPage(
            page({ id: costPage, group: general, title: titles[costPage], order: 1 }, [
              'Cost limit of the day',
              'cost',
              'Limit in USD a day',
            ]),
          ),
          this.registry.registerPage(
            page(
              {
                id: repositoriesPage,
                group: general,
                title: titles[repositoriesPage],
                order: 2,
                wide: true,
              },
              ['Listed repositories', 'repositories', 'Repositories'],
            ),
          ),
          this.registry.registerPage(
            page({ id: labelsPage, group: general, title: titles[labelsPage], order: 3 }, [
              'Labels of the instance',
              'labels',
              'Accept label and skip labels',
            ]),
          ),
          this.registry.registerPage(
            page(
              {
                id: promptsPage,
                group: general,
                title: titles[promptsPage],
                order: 4,
                wide: true,
              },
              ['Prompts of the roles', 'prompts', 'Prompts of the roles'],
            ),
          ),
          ...(pages.all
            ? [
                this.registry.registerPage(
                  page(
                    {
                      id: allWorkersPage,
                      group: workersGroup,
                      title: titles[allWorkersPage],
                      order: -1,
                      wide: true,
                    },
                    ['Workers', 'worker-table', 'All workers'],
                    ['Defaults', 'worker-defaults', 'Defaults for all workers'],
                  ),
                ),
              ]
            : []),
          // Only an admin adds and removes workers.
          ...(pages.admin
            ? [
                this.registry.registerPage(
                  page(
                    {
                      id: addWorkerPage,
                      group: workersGroup,
                      title: titles[addWorkerPage],
                      order: 0,
                    },
                    ['New worker', 'add-worker', 'Add a worker'],
                  ),
                ),
              ]
            : []),
          ...pages.workers.map((w) =>
            this.registry.registerPage(
              page(
                // Wide: an entry of the table takes one line.
                { id: w.id, group: workersGroup, title: w.title, wide: true },
                ['Slots', slotsItem(w.item), 'Slots and limit by hand'],
                ['Settings', settingsItem(w.item), 'Paths, slots and limits'],
                ['Schedule', w.item, 'Schedule'],
                ...(pages.admin
                  ? [
                      ['Token and removal', actionsItem(w.item), 'New token and removal'] as [
                        string,
                        string,
                        string,
                      ],
                    ]
                  : []),
              ),
            ),
          ),
        ];
        onCleanup(() => remove.forEach((unregister) => unregister()));
      });
    });
  }

  protected nameOf(card: WorkerCard): WorkerName {
    return { user: card.user, worker: card.name };
  }

  /** The page of a removed worker is gone with it. */
  protected workerRemoved({ user, worker }: WorkerName): void {
    if (this.address() === workerPage(user, worker)) {
      this.open(addWorkerPage);
    }
  }

  /** Goes to a page of the view, so that the address names it. */
  protected open(id: string): void {
    void this.router.navigate(['/settings', ...id.split('/').filter(Boolean)]);
  }

  protected openRepository(repo: string): void {
    this.open(repositoryDialog(repo));
  }

  protected closeRepository(): void {
    if (this.opened()) {
      this.show('');
      this.open(repositoriesPage);
    }
  }

  /** Asked before Escape or the close button close a dialog. */
  protected readonly mayClose = (): boolean => {
    const dirty = this.dirty();
    this.asking.set(dirty);
    this.byPerson = !dirty;
    return !dirty;
  };

  /** Escape on the question keeps what is typed. */
  protected readonly mayKeep = (): boolean => {
    this.keep();
    return false;
  };

  /*
   * A dialog is closed by the person, who is asked first (`mayClose`), or by the back button,
   * which the CDK answers by closing every dialog. Then the address says what is shown, and a
   * dialog with something typed comes back.
   */
  protected repositoryClosed(): void {
    if (this.byPerson) {
      this.byPerson = false;
      this.closeRepository();
    } else if (this.dirty()) {
      this.reopen();
    }
  }

  protected addClosed(): void {
    this.byPerson = false;
    if (this.dirty()) {
      this.reopen();
    } else {
      this.adding.set(false);
    }
  }

  protected questionClosed(): void {
    if (this.asking()) {
      this.reopen();
    }
  }

  private reopen(): void {
    this.reopening.set(true);
    afterNextRender(() => this.reopening.set(false), {
      injector: this.injector,
    });
  }

  /** Asked before the settings are left, which closes a dialog too. */
  mayLeave(): boolean | Promise<boolean> {
    if (!this.dirty()) {
      return true;
    }
    this.leaving?.(false);
    this.asking.set(true);
    return new Promise((resolve) => (this.leaving = resolve));
  }

  protected keep(): void {
    if (!this.asking()) {
      return;
    }
    this.asking.set(false);
    if (this.leaving) {
      this.leaving(false);
      this.leaving = null;
    } else if (this.opened() && this.named() !== this.opened()) {
      this.openRepository(this.opened());
    }
  }

  protected discard(): void {
    this.asking.set(false);
    const leaving = this.leaving;
    this.leaving = null;
    this.adding.set(false);
    if (leaving) {
      this.show('');
      leaving(true);
    } else if (this.named() !== this.opened()) {
      this.show(this.named());
    } else {
      this.closeRepository();
    }
  }

  /** Puts the focus on the row of the dialog that was closed, also one a link opened. */
  protected focusRow(): void {
    const rows = this.host.nativeElement.querySelectorAll<HTMLElement>('[data-repo]');
    const name = [...rows].find((e) => e.dataset['repo'] === this.lastOpened);
    // A removed one has its row until the table is drawn again.
    const there = this.cards()?.repositories.some((r) => r.repo === this.lastOpened);
    const row = there ? name?.closest('tr') : null;
    (row ?? this.addButton()?.nativeElement)?.focus();
  }

  private dirty(): boolean {
    return !!(this.repositoryForm()?.dirty() || this.addForm()?.dirty());
  }

  private show(repo: string): void {
    this.asking.set(false);
    if (repo) {
      this.removed.set('');
      this.lastOpened = repo;
      // The back button may have closed the dialog of the one before.
      if (this.opened()) {
        this.reopen();
      }
    }
    this.opened.set(repo);
  }

  /**
   * A setting never goes back to an earlier revision, whatever answer comes last. A repository
   * without a value was removed: it leaves the list, and its dialog closes.
   */
  protected take(setting: ReadSetting): void {
    if (setting.name === 'repository' && setting.value === null) {
      const key = keyOf(setting).toLowerCase();
      this.settings.update((all) => (all ?? []).filter((s) => keyOf(s).toLowerCase() !== key));
      if (this.opened().toLowerCase() === setting.repo!.toLowerCase()) {
        this.closeRepository();
        this.removed.set(`Removed ${setting.repo}.`);
      }
      return;
    }
    this.settings.update((all) => newest(all ?? [], [setting]));
  }

  private async read(): Promise<void> {
    if (this.reading) {
      this.again = true;
      return;
    }
    this.reading = true;
    try {
      const signal = AbortSignal.timeout(10_000);
      // Who the person is may change with their roles, so it is read each time.
      const [, settings] = await Promise.all([
        this.me.load(signal),
        this.api.get('/v1/settings', signal),
      ]);
      if (!settings.ok) {
        throw new Error(`status ${settings.status}`);
      }
      const read = ((await settings.json()) as { settings: ReadSetting[] }).settings;
      // A repository that is not listed any more is not the person's to see, and the schedule of
      // a removed worker is gone.
      const listed = new Set(read.map(keyOf));
      this.settings.update((all) =>
        newest(
          (all ?? []).filter(
            (s) => !['repository', 'schedule', 'worker'].includes(s.name) || listed.has(keyOf(s)),
          ),
          read,
        ),
      );
      this.failed.set(false);
    } catch {
      this.failed.set(true);
    } finally {
      this.reading = false;
      if (this.again) {
        this.again = false;
        void this.read();
      }
    }
  }
}

/** The listed repositories as their settings, and with what the person may do with each. */
function repositoriesOf(settings: ReadSetting[], mayChange: (value: Repository) => boolean) {
  return {
    repositorySettings: settings,
    repositories: settings.map((setting) => ({
      repo: setting.repo!,
      setting,
      mayChange: mayChange(setting.value as Repository),
    })),
  };
}

function newest(had: ReadSetting[], read: ReadSetting[]): ReadSetting[] {
  const all = new Map(had.map((s) => [keyOf(s), s]));
  for (const setting of read) {
    const old = all.get(keyOf(setting));
    if (!old || setting.revision >= old.revision) {
      all.set(keyOf(setting), setting);
    }
  }
  return [...all.values()];
}
