import {
  ChangeDetectionStrategy,
  Component,
  computed,
  effect,
  inject,
  input,
  output,
  signal,
  untracked,
  viewChild,
} from '@angular/core';
import { HxButton, HxDialog, HxTab, HxTabList, HxTabs } from '@gravionlabs/helix-ui';
import { Api } from '../data/api';
import { injectPolled } from '../data/poll';
import type { ReadSetting } from '../data/read';
import type { ReadLimits, ReadLimitSubject } from '../data/read-limits';
import { StateStore } from '../data/state.store';
import { LimitsForm } from './limits-form';
import { namedOn, subjectTab, tabAddress } from './limits-tabs';

/** How often the limits are read again beside the changes of the state. */
export const limitsEvery = 60_000;

/** What the page says when the dispatcher shows this person no limits. */
export const limitsRefused: Record<string, string> = {
  no_right:
    'Read-only: only an admin changes these limits, and they are shown with the operator or the admin role. Your account has neither.',
  account_not_linked: 'Your account is not linked to a user, so it is not shown the limits.',
};

/** The limits, or why they are not shown. */
type Answer = ReadLimits | { refused: string };

/**
 * The page Flows, or Tasks and backup: each of its subjects is a tab, which the address names. While
 * something is typed the tab stays, and the person is asked before another one takes it.
 */
@Component({
  selector: 'app-limits-page',
  imports: [HxButton, HxDialog, HxTab, HxTabList, HxTabs, LimitsForm],
  changeDetection: ChangeDetectionStrategy.OnPush,
  styles: `
    :host {
      display: block;
      min-width: 0;
      font-size: var(--h-font-size-sm);
      overflow-wrap: anywhere;
    }
    h2 {
      margin: var(--h-space-3) 0;
      font-size: var(--h-font-size-md);
    }
    /* The tabs wrap, so that each is seen at 400 px; scroll buttons would cover one. */
    :host ::ng-deep .hx-tab-tabs {
      flex-wrap: wrap;
    }
  `,
  template: `
    @if (failed()) {
      <p role="alert">The limits cannot be read. The app tries again with the next state.</p>
    }
    @if (refused()) {
      <p>{{ refused() }}</p>
    } @else if (limits(); as limits) {
      @if (!limits.may_change) {
        <p>Read-only: the admin role is missing, which a change of these limits needs.</p>
      }
      @if (page() === 'tasks' && limits.backup_command === false) {
        <p role="status">
          No backup runs: the partition.yaml of the dispatcher has no backup.command.
        </p>
      }
      @if (!subjects().length) {
        <p>partition.yaml of the dispatcher names no policy of flows.</p>
      }
      @if (subject(); as subject) {
        <hx-tabs #tabs [value]="shown()" (valueChange)="pick($event)">
          @if (subjects().length > 1) {
            <hx-tab-list>
              @for (s of subjects(); track s.name) {
                <hx-tab [value]="s.name" [attr.data-subject]="s.name">{{ title(s) }}</hx-tab>
              }
            </hx-tab-list>
          }
          <section
            [attr.role]="subjects().length > 1 ? 'tabpanel' : null"
            [id]="tabs.panelId(shown())"
            [attr.aria-labelledby]="subjects().length > 1 ? tabs.tabId(shown()) : null"
          >
            <h2>{{ title(subject) }}</h2>
            <!-- A form of its own for each subject, so that nothing typed goes to another. -->
            @for (one of [subject]; track one.name) {
              <app-limits-form
                [subject]="one"
                [mayChange]="limits.may_change"
                (answered)="take($event)"
              />
            }
          </section>
        </hx-tabs>
      }
    } @else if (!failed()) {
      <p role="status">Reading the limits …</p>
    }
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
        <button hx-button severity="danger" type="button" (click)="leaveSubject()">Discard</button>
      </div>
    </hx-dialog>
  `,
})
export class LimitsPage {
  readonly page = input.required<'flows' | 'tasks'>();
  /** What the address names below `/settings`. */
  readonly address = input.required<string>();
  /** The address this page wants: that of a picked tab, or of the one that stays. */
  readonly picked = output<string>();

  private readonly api = inject(Api);
  private readonly store = inject(StateStore);
  private readonly read = injectPolled<Answer>(limitsEvery, () => {
    this.store.state();
    return {
      // One key: what was read stays while it is read again.
      key: 'limits',
      read: async (signal) => {
        const response = await this.api.get('/v1/limits', signal);
        if (response.status === 403) {
          const body = (await response.json().catch(() => ({}))) as { error?: string };
          return { refused: limitsRefused[body.error ?? ''] ?? limitsRefused['no_right'] };
        }
        if (!response.ok) {
          throw new Error(`limits: ${response.status}`);
        }
        return (await response.json()) as ReadLimits;
      },
    };
  });
  /** What the answers to the person's own changes said, until a read knows it too. */
  private readonly own = signal<ReadonlyMap<string, ReadSetting>>(new Map());
  protected readonly failed = this.read.failed;
  protected readonly refused = computed(() => {
    const value = this.read.value();
    return value && 'refused' in value ? value.refused : '';
  });
  protected readonly limits = computed(() => {
    const value = this.read.value();
    return value && !('refused' in value) ? value : null;
  });
  protected readonly subjects = computed((): ReadLimitSubject[] => {
    const limits = this.limits();
    if (!limits) {
      return [];
    }
    const all = this.page() === 'flows' ? limits.policies : [...limits.tasks, limits.backup];
    return all.map((subject) => {
      const own = this.own().get(subject.name);
      return own && own.revision > subject.revision
        ? {
            ...subject,
            revision: own.revision,
            value: own.value as ReadLimitSubject['value'],
          }
        : subject;
    });
  });
  private readonly named = computed(() => namedOn(this.page(), this.address()));
  /** The name of the address the page holds; it stays behind the address while asked. */
  private readonly held = signal('');
  private readonly names = computed(() => this.subjects().map((s) => s.name as string));
  protected readonly shown = computed(() => subjectTab(this.names(), this.held()));
  protected readonly subject = computed(() => this.subjects().find((s) => s.name === this.shown()));
  /** Whether the person is asked, as the address names another tab than the one with input. */
  protected readonly asking = signal(false);
  private readonly form = viewChild(LimitsForm);
  private readonly tabs = viewChild(HxTabs);

  constructor() {
    effect(() => {
      const named = this.named();
      // Null: the address is of another page, and the settings page asks.
      if (named === null) {
        this.asking.set(false);
        return;
      }
      // What is typed is looked at only for another tab: a new form has no subject yet.
      const another = subjectTab(this.names(), named) !== this.shown();
      if (another && this.dirty()) {
        this.asking.set(true);
      } else {
        untracked(() => this.held.set(named));
        this.asking.set(false);
      }
    });
  }

  dirty(): boolean {
    return !!this.form()?.dirty();
  }

  discard(): void {
    this.form()?.discard();
  }

  /** The address of the tab that is shown. */
  here(): string {
    return tabAddress(this.page(), this.shown());
  }

  protected title(subject: ReadLimitSubject): string {
    if (subject.name === 'backup') {
      return 'Backup';
    }
    return subject.flow ? `${subject.title} (flow ${subject.flow})` : subject.title;
  }

  /** The tabs took the pick already; they go back until the address names it. */
  protected pick(value: string | null): void {
    const tabs = this.tabs();
    if (value && value !== this.shown()) {
      tabs?.value.set(this.shown());
      this.picked.emit(tabAddress(this.page(), value));
    }
  }

  protected keep(): void {
    if (this.asking()) {
      this.asking.set(false);
      this.picked.emit(this.here());
    }
  }

  protected leaveSubject(): void {
    this.asking.set(false);
    this.discard();
    this.held.set(this.named() ?? '');
  }

  protected take(setting: ReadSetting): void {
    this.own.update((all) => new Map(all).set(setting.name, setting));
  }
}
