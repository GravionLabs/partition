import {
  ChangeDetectionStrategy,
  Component,
  computed,
  effect,
  inject,
  input,
  signal,
  viewChild,
} from '@angular/core';
import { HxButton, HxDialog } from '@gravionlabs/helix-ui';
import { Api } from '../data/api';
import { injectPolled } from '../data/poll';
import type { ReadSetting } from '../data/read';
import type { ReadLimits, ReadLimitSubject } from '../data/read-limits';
import { StateStore } from '../data/state.store';
import { LimitsForm } from './limits-form';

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
 * The page Flows, or Tasks and backup: its subjects in a list, of which one is open at a time.
 */
@Component({
  selector: 'app-limits-page',
  imports: [HxButton, HxDialog, LimitsForm],
  changeDetection: ChangeDetectionStrategy.OnPush,
  styles: `
    :host {
      display: block;
      min-width: 0;
      font-size: var(--h-font-size-sm);
      overflow-wrap: anywhere;
    }
    ul {
      margin: 0;
      padding: 0;
      list-style: none;
    }
    li {
      margin-bottom: var(--h-space-2);
    }
    h2 {
      margin: 0;
      font-size: inherit;
    }
    app-limits-form {
      margin: var(--h-space-3) 0 var(--h-space-4);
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
      <ul>
        @for (subject of subjects(); track subject.name) {
          <li>
            <h2>
              <button
                hx-button
                variant="text"
                severity="secondary"
                type="button"
                [attr.aria-expanded]="open() === subject.name"
                [attr.data-subject]="subject.name"
                (click)="pick(subject.name)"
              >
                <i
                  class="pi"
                  [class.pi-chevron-down]="open() === subject.name"
                  [class.pi-chevron-right]="open() !== subject.name"
                  aria-hidden="true"
                ></i>
                {{ title(subject) }}
              </button>
            </h2>
            @if (open() === subject.name) {
              <app-limits-form
                [subject]="subject"
                [mayChange]="limits.may_change"
                (answered)="take($event)"
              />
            }
          </li>
        }
      </ul>
    } @else if (!failed()) {
      <p role="status">Reading the limits …</p>
    }
    <hx-dialog
      header="Discard the changes?"
      size="sm"
      [visible]="next() !== null"
      (visibleChange)="$event || next.set(null)"
      [closable]="false"
    >
      <p>What you typed is not saved.</p>
      <div hxDialogFooter>
        <button
          hx-button
          variant="text"
          severity="secondary"
          type="button"
          (click)="next.set(null)"
        >
          Keep editing
        </button>
        <button hx-button severity="danger" type="button" (click)="leaveSubject()">Discard</button>
      </div>
    </hx-dialog>
  `,
})
export class LimitsPage {
  readonly page = input.required<'flows' | 'tasks'>();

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
  protected readonly open = signal('');
  /** The subject the person wants to open while something is typed. */
  protected readonly next = signal<string | null>(null);
  private readonly form = viewChild(LimitsForm);

  constructor() {
    // The first subject is open, and another when the open one is gone.
    effect(() => {
      const names = this.subjects().map((s) => s.name as string);
      if (names.length && !names.includes(this.open())) {
        this.open.set(names[0]);
      }
    });
  }

  dirty(): boolean {
    return !!this.form()?.dirty();
  }

  discard(): void {
    this.form()?.discard();
  }

  protected title(subject: ReadLimitSubject): string {
    if (subject.name === 'backup') {
      return 'Backup';
    }
    return subject.flow ? `${subject.title} (flow ${subject.flow})` : subject.title;
  }

  protected pick(name: string): void {
    if (name === this.open()) {
      return;
    }
    if (this.dirty()) {
      this.next.set(name);
    } else {
      this.open.set(name);
    }
  }

  protected leaveSubject(): void {
    this.discard();
    this.open.set(this.next()!);
    this.next.set(null);
  }

  protected take(setting: ReadSetting): void {
    this.own.update((all) => new Map(all).set(setting.name, setting));
  }
}
