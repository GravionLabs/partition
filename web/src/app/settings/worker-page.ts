import {
  ChangeDetectionStrategy,
  Component,
  computed,
  effect,
  input,
  output,
  signal,
  untracked,
  viewChild,
} from '@angular/core';
import {
  HxButton,
  HxDialog,
  HxField,
  HxTab,
  HxTabList,
  HxTabs,
  HxTag,
} from '@gravionlabs/helix-ui';
import type { ReadSetting } from '../data/read';
import { Ago } from '../room/ago';
import { health } from '../room/view';
import { LastChange } from './last-change';
import { namedOn, subjectTab, tabAddress } from './limits-tabs';
import { ScheduleForm } from './schedule-form';
import { rowStyles } from './setting-form';
import type { WorkerCard } from './settings-view';
import { slotCount } from './slots';
import { WorkerFileKeys } from './worker-file-keys';
import { WorkerSettings } from './worker-settings';
import { WorkerSlots } from './worker-slots';
import { tabsFor, workerBase } from './worker-tabs';
import { WorkerTiers } from './worker-tiers';
import type { WorkerValues } from './worker-values';

/**
 * The page of one worker: its health above the tabs, each of which the address names. While
 * something is typed the tab stays, and the person is asked before another one takes it. It reads
 * and sends nothing itself but through its forms.
 */
@Component({
  selector: 'app-worker-page',
  imports: [
    Ago,
    HxButton,
    HxDialog,
    HxField,
    HxTab,
    HxTabList,
    HxTabs,
    HxTag,
    LastChange,
    ScheduleForm,
    WorkerFileKeys,
    WorkerSettings,
    WorkerSlots,
    WorkerTiers,
  ],
  changeDetection: ChangeDetectionStrategy.OnPush,
  styles: [
    rowStyles,
    `
      /* The danger red of the theme has too little contrast as text on a light page. */
      :host {
        --h-button-outlined-danger-color: var(--h-tag-danger-color);
      }
      .health {
        display: flex;
        flex-wrap: wrap;
        align-items: center;
        gap: var(--h-space-2);
        margin: 0 0 var(--h-space-3);
      }
      section {
        padding-top: var(--h-space-3);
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
      /* The tabs wrap, so that each is seen at 400 px; scroll buttons would cover one. */
      :host ::ng-deep .hx-tab-tabs {
        flex-wrap: wrap;
      }
    `,
  ],
  template: `
    @if (card().worker; as w) {
      <p class="health">
        <span class="heartbeat">
          @if (state(); as state) {
            <hx-tag [severity]="state.severity" [icon]="state.icon" [value]="state.value" />
          }
          @if (w.last_seen) {
            Last heartbeat <app-ago [at]="w.last_seen" [now]="now()" />
          } @else {
            Never seen
          }
        </span>
        <span>In use: {{ count(w.used) }}</span>
      </p>
    }
    <hx-tabs #tabs [value]="shown()" (valueChange)="pick($event)">
      <hx-tab-list [attr.aria-label]="'Parts of the page of ' + card().title">
        @for (tab of offered(); track tab.id) {
          <hx-tab [value]="tab.id">{{ tab.title }}</hx-tab>
        }
      </hx-tab-list>
      <section
        role="tabpanel"
        [id]="tabs.panelId(shown())"
        [attr.aria-labelledby]="tabs.tabId(shown())"
      >
        @switch (shown()) {
          @case ('slots') {
            <app-worker-slots
              [user]="card().user"
              [worker]="card().worker"
              [why]="card().limitWhy"
            />
          }
          @case ('settings') {
            <app-worker-settings
              [setting]="card().values"
              [name]="card().title"
              [defaults]="defaults()"
              [worker]="card().worker"
              [mayChange]="card().mayChange"
              [why]="card().why"
              (answered)="answered.emit($event)"
            />
            <app-last-change [setting]="card().values" [now]="now()" />
            <app-worker-file-keys />
          }
          @case ('models') {
            <app-worker-tiers
              [setting]="card().values"
              [name]="card().title"
              [defaults]="defaults()"
              [worker]="card().worker"
              [mayChange]="card().mayChange"
              (answered)="answered.emit($event)"
            />
            @if (card().why) {
              <p>{{ card().why }}</p>
            }
            <app-last-change [setting]="card().values" [now]="now()" />
          }
          @case ('schedule') {
            @if (card().next.length) {
              <hx-field label="Now and next" hint="As the dispatcher says it" group>
                <ul class="value next">
                  @for (line of card().next; track $index) {
                    <li>{{ line }}</li>
                  }
                </ul>
              </hx-field>
            }
            @if (!card().mayChange) {
              <hx-field label="In force" [hint]="card().why" group>
                <ul class="value">
                  @for (line of card().lines; track $index) {
                    <li>{{ line }}</li>
                  }
                </ul>
              </hx-field>
            } @else {
              <!-- A schedule that is set stands in the fields; without one there are none. -->
              @if (!card().setting.value) {
                @for (line of card().lines; track $index) {
                  <p>{{ line }}</p>
                }
              }
              <app-schedule-form
                [setting]="card().setting"
                [worker]="card().title"
                [timeZone]="timeZone()"
                (answered)="answered.emit($event)"
              />
            }
            <app-last-change [setting]="card().setting" [now]="now()" />
          }
          @case ('token') {
            <p>
              The worker is started on its machine: partition starts and stops no process there.
            </p>
            <p class="worker-actions">
              @if (card().worker) {
                <button hx-button severity="secondary" type="button" (click)="newToken.emit()">
                  New token
                </button>
              }
              <button
                hx-button
                variant="outlined"
                severity="danger"
                type="button"
                (click)="removal.emit()"
              >
                Remove worker
              </button>
            </p>
          }
        }
      </section>
    </hx-tabs>
    <hx-dialog
      header="Discard the changes?"
      size="sm"
      [visible]="asking()"
      (visibleChange)="$event || keep()"
      [closable]="false"
    >
      <p>What you typed is not saved.</p>
      <div hxDialogFooter>
        <button hx-button variant="text" severity="secondary" type="button" (click)="keep()">
          Keep editing
        </button>
        <button hx-button severity="danger" type="button" (click)="leaveTab()">Discard</button>
      </div>
    </hx-dialog>
  `,
})
export class WorkerPage {
  readonly card = input.required<WorkerCard>();
  readonly admin = input.required<boolean>();
  /** The defaults for all; undefined when the person is not shown them. */
  readonly defaults = input<WorkerValues | null | undefined>(undefined);
  readonly now = input.required<number>();
  readonly timeZone = input.required<string>();
  /** What the address names below `/settings`. */
  readonly address = input.required<string>();
  /** The address this page wants: that of a picked tab, or of the one that stays. */
  readonly picked = output<string>();
  readonly answered = output<ReadSetting>();
  readonly newToken = output<void>();
  readonly removal = output<void>();

  private readonly base = computed(() => workerBase(this.card().user, this.card().name));
  protected readonly offered = computed(() => tabsFor(this.admin()));
  private readonly ids = computed(() => this.offered().map((tab) => tab.id as string));
  private readonly named = computed(() => namedOn(this.base(), this.address()));
  /** The name of the address the page holds; it stays behind the address while asked. */
  private readonly held = signal('');
  protected readonly shown = computed(() => subjectTab(this.ids(), this.held()));
  /** Whether the person is asked, as the address names another tab than the one with input. */
  protected readonly asking = signal(false);
  private readonly tabs = viewChild(HxTabs);
  private readonly slots = viewChild(WorkerSlots);
  private readonly settings = viewChild(WorkerSettings);
  private readonly models = viewChild(WorkerTiers);
  private readonly schedule = viewChild(ScheduleForm);

  protected readonly count = slotCount;
  protected readonly state = computed(() => {
    const worker = this.card().worker;
    return worker && health(worker, this.now());
  });

  constructor() {
    effect(() => {
      const named = this.named();
      // Null: the address is of another page, and the settings page asks.
      if (named === null) {
        this.asking.set(false);
        return;
      }
      const another = subjectTab(this.ids(), named) !== this.shown();
      if (another && this.dirty()) {
        this.asking.set(true);
      } else {
        untracked(() => this.held.set(named));
        this.asking.set(false);
      }
    });
  }

  /** Whether something is typed in the shown tab. */
  dirty(): boolean {
    return !!this.form()?.dirty();
  }

  discard(): void {
    this.form()?.discard();
  }

  /** The address of the tab that is shown. */
  here(): string {
    return tabAddress(this.base(), this.shown());
  }

  private form() {
    return this.slots() ?? this.settings() ?? this.models() ?? this.schedule();
  }

  /** The tabs took the pick already; they go back until the address names it. */
  protected pick(value: string | null): void {
    if (value && value !== this.shown()) {
      this.tabs()?.value.set(this.shown());
      this.picked.emit(tabAddress(this.base(), value));
    }
  }

  protected keep(): void {
    if (this.asking()) {
      this.asking.set(false);
      this.picked.emit(this.here());
    }
  }

  protected leaveTab(): void {
    this.asking.set(false);
    this.discard();
    this.held.set(this.named() ?? '');
  }
}
