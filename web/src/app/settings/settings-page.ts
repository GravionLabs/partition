import {
  ChangeDetectionStrategy,
  Component,
  computed,
  effect,
  inject,
  signal,
  untracked,
} from '@angular/core';
import { HelixPageHeader } from '@gravionlabs/helix-shell';
import { Api } from '../data/api';
import { DashboardStore } from '../data/dashboard.store';
import type { ReadMe, ReadSetting } from '../data/read';
import { Ago } from '../room/ago';
import { injectNow } from '../room/page';
import { CostLimitForm } from './cost-limit-form';
import { RepositoryAddForm } from './repository-add-form';
import { RepositoryCard } from './repository-card';
import type { Repository } from './repository';
import { ScheduleForm } from './schedule-form';
import { describe } from './values';

const keyOf = (s: { name: string; repo?: string; user?: string; worker?: string }) =>
  `${s.name} ${s.repo?.toLowerCase() ?? ''} ${s.user ?? ''} ${s.worker ?? ''}`;

interface Card {
  id: string;
  title: string;
  setting: ReadSetting;
  mayChange: boolean;
  lines: string[];
  /** Why the card is read-only. */
  why: string;
}

/**
 * The cost limit of the day, the schedules of the workers and the repositories, to read and to
 * change.
 */
@Component({
  selector: 'app-settings-page',
  imports: [Ago, CostLimitForm, HelixPageHeader, RepositoryCard, RepositoryAddForm, ScheduleForm],
  changeDetection: ChangeDetectionStrategy.OnPush,
  styles: `
    :host {
      display: block;
      min-width: 0;
      overflow-wrap: anywhere;
    }
    section {
      max-width: 48rem;
      margin-bottom: 2rem;
    }
    h2 {
      margin: 0 0 0.5rem;
      font-size: 1.125rem;
    }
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
  `,
  template: `
    <helix-page-header title="Settings" subtitle="What holds, and who set it?" />
    @if (failed()) {
      <p role="alert">The settings cannot be read. The app tries again with the next state.</p>
    }
    @if (cards(); as cards) {
      <section aria-labelledby="cost-limit">
        <h2 id="cost-limit">Cost limit of the day</h2>
        @if (cards.cost; as card) {
          <ul class="value">
            @for (line of card.lines; track $index) {
              <li>{{ line }}</li>
            }
          </ul>
          <p class="changed">
            @if (card.setting.at; as at) {
              Changed by {{ card.setting.by }}, <app-ago [at]="at" [now]="now()" />
            } @else {
              Never changed.
            }
          </p>
          <app-cost-limit-form
            [setting]="card.setting"
            [timeZone]="timeZone"
            (answered)="take($event)"
          />
        } @else {
          <ul class="value">
            @for (line of costRead(); track $index) {
              <li>{{ line }}</li>
            }
          </ul>
          <p class="why">
            Read-only: only an admin changes the cost limit, and only an admin is shown who changed
            it last.
          </p>
        }
      </section>
      <section aria-labelledby="schedules">
        <h2 id="schedules">Schedules of the workers</h2>
        @for (card of cards.schedules; track card.id) {
          <h3>{{ card.title }}</h3>
          <ul class="value">
            @for (line of card.lines; track $index) {
              <li>{{ line }}</li>
            }
          </ul>
          <p class="changed">
            @if (card.setting.at; as at) {
              Changed by {{ card.setting.by }}, <app-ago [at]="at" [now]="now()" />
            } @else {
              Never changed.
            }
          </p>
          @if (card.mayChange) {
            <app-schedule-form
              [setting]="card.setting"
              [worker]="card.title"
              [timeZone]="timeZone"
              (answered)="take($event)"
            />
          } @else {
            <p class="why">{{ card.why }}</p>
          }
        } @empty {
          <p>There is no worker whose schedule you may see.</p>
        }
      </section>
      <section aria-labelledby="repositories">
        <h2 id="repositories">Repositories</h2>
        <p>
          Settings that stay in the file, such as routes, flows and who releases the issues of
          faults, are not offered here: see
          <code>docs/configuration.md</code>.
        </p>
        @for (card of cards.repositories; track card.id) {
          <app-repository-card
            [setting]="card.setting"
            [admin]="cards.admin"
            [mayChange]="card.mayChange"
            [instanceAccept]="cards.instanceAccept"
            [now]="now()"
            (answered)="take($event)"
          />
        } @empty {
          <p>There is no repository you may see.</p>
        }
        @if (cards.admin) {
          <app-repository-add-form
            [repositories]="cards.repositories"
            [instanceAccept]="cards.instanceAccept"
            (answered)="take($event)"
          />
        }
      </section>
    } @else if (!failed()) {
      <p role="status">Reading the settings …</p>
    }
  `,
})
export class SettingsPage {
  private readonly api = inject(Api);
  protected readonly store = inject(DashboardStore);
  protected readonly now = injectNow();
  protected readonly timeZone = Intl.DateTimeFormat().resolvedOptions().timeZone;
  private readonly me = signal<ReadMe | null>(null);
  private readonly settings = signal<ReadSetting[] | null>(null);
  protected readonly failed = signal(false);
  private reading = false;
  private again = false;

  protected readonly costRead = computed(() => {
    const limit = this.store.state()?.cost_limit;
    return describe(
      'daily_cost_limit',
      limit ? { usd: limit.limit_usd, time_zone: limit.time_zone } : null,
    );
  });

  protected readonly cards = computed(() => {
    const me = this.me();
    const settings = this.settings();
    if (!me || !settings) {
      return null;
    }
    const admin = me.roles.includes('admin');
    const hasRole = admin || me.roles.includes('operator');
    const of = new Map(settings.map((s) => [keyOf(s), s]));
    const card = (name: ReadSetting['name'], user?: string, worker?: string): Card => {
      const id = keyOf({ name, user, worker });
      const setting = of.get(id) ?? { name, user, worker, revision: 0, value: null };
      const mayChange = hasRole && (admin || user === me.user);
      return {
        id,
        title: `${user} / ${worker}`,
        setting,
        mayChange,
        lines: describe(name, setting.value),
        why: mayChange
          ? ''
          : 'Read-only: your account has neither the operator nor the admin role.',
      };
    };
    // The workers of the state, and those of a schedule the state does not name.
    const workers = new Map<string, [string, string]>();
    for (const w of this.store.state()?.workers ?? []) {
      workers.set(`${w.user} / ${w.name}`, [w.user, w.name]);
    }
    for (const s of settings) {
      if (s.name === 'schedule' && s.value && s.user && s.worker) {
        workers.set(`${s.user} / ${s.worker}`, [s.user, s.worker]);
      }
    }
    // Only an admin is shown the label of the instance.
    const accept = of.get(keyOf({ name: 'accept_label' }))?.value;
    return {
      admin,
      instanceAccept: admin ? ((accept as string | null | undefined) ?? 'ready') : null,
      repositories: settings
        .filter((s) => s.name === 'repository' && s.repo && s.value)
        .filter((s) => admin || (s.value as Repository).user === me.user)
        .sort((a, b) => a.repo!.localeCompare(b.repo!))
        .map((setting) => ({
          id: keyOf(setting),
          repo: setting.repo!,
          setting,
          mayChange: hasRole && (admin || (setting.value as Repository).user === me.user),
        })),
      cost: admin ? card('daily_cost_limit') : null,
      schedules: [...workers.keys()].sort().map((key) => card('schedule', ...workers.get(key)!)),
    };
  });

  constructor() {
    // A change is an event, and the state is read anew for it.
    effect(() => {
      this.store.state();
      untracked(() => void this.read());
    });
  }

  /** A setting never goes back to an earlier revision, whatever answer comes last. */
  protected take(setting: ReadSetting): void {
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
      const [me, settings] = await Promise.all([
        this.api.get('/v1/me', signal),
        this.api.get('/v1/settings', signal),
      ]);
      if (!me.ok || !settings.ok) {
        throw new Error(`status ${me.status}, ${settings.status}`);
      }
      this.me.set((await me.json()) as ReadMe);
      const read = ((await settings.json()) as { settings: ReadSetting[] }).settings;
      // A repository that is not listed any more is not the person's to see.
      const listed = new Set(read.map(keyOf));
      this.settings.update((all) =>
        newest(
          (all ?? []).filter((s) => s.name !== 'repository' || listed.has(keyOf(s))),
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
