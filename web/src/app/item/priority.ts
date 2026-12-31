import {
  booleanAttribute,
  ChangeDetectionStrategy,
  Component,
  computed,
  effect,
  inject,
  input,
  signal,
  untracked,
  viewChild,
} from '@angular/core';
import { HxButton, HxMenu, type HxMenuItem, HxSelectButton } from '@gravionlabs/helix-ui';
import { Api, SessionEnded, TokenNotRenewed } from '../data/api';
import { StateStore } from '../data/state.store';
import { Follower } from '../data/follower';
import { Me } from '../data/me';
import type { Priority } from '../data/read';

/** A change without an answer after this long is taken as lost. */
export const setPriorityWithin = 30_000;

/** An issue whose priority can be shown and set: an item or a blocked issue. */
export interface PriorityTarget {
  repo: string;
  number: number;
  user: string;
  priority?: 'high' | 'low';
  /** The high issue that makes this one count as high. */
  raised_by?: string;
  /** Nothing can be changed, as for a merged issue. */
  fixed?: boolean;
}

const names: Record<Priority, string> = {
  high: 'High',
  normal: 'Normal',
  low: 'Low',
};

const unknownOutcome = 'it is not known whether the priority was changed. The state is read anew.';

/** What each refusal of POST /v1/priority says to the person (docs/read.md). */
export const priorityRefusals: Record<string, string> = {
  no_right:
    'You may not set the priority of this issue. It needs the operator role for an issue of ' +
    'your own repository, or the admin role.',
  account_not_linked: 'Your account is not linked to a user, so it may not set a priority.',
  no_repo: 'This repository is granted to no user, so its issues have no priority.',
};

/** The answer of POST /v1/priority. */
interface Answer {
  old: Priority;
  priority: Priority;
  changed: boolean;
  raised_by?: string;
  unreleased_blockers: string[];
}

/**
 * The priority of one issue: a choice for who may set it, else its value. What
 * it shows is always the value of the state of the dispatcher. In a row of a list
 * (`menu`) the choice is in a menu, and the row says the value with its mark.
 */
@Component({
  selector: 'app-priority',
  imports: [HxButton, HxMenu, HxSelectButton],
  changeDetection: ChangeDetectionStrategy.OnPush,
  host: { '[class.menu]': 'menu()' },
  styles: `
    :host {
      display: block;
    }
    /* In a list row the button is in the last column and what became of a change below. */
    :host(.menu) {
      display: contents;
    }
    .at {
      grid-column: -2 / -1;
      grid-row: 1;
      align-self: center;
      position: relative;
      z-index: 1;
    }
    :host(.menu) p:not(:empty) {
      grid-column: 2 / -1;
    }
    .choice {
      display: flex;
      flex-wrap: wrap;
      align-items: center;
      gap: 0.25rem 0.75rem;
    }
    p {
      margin: 0.25rem 0;
      padding: 0;
      font-size: var(--h-font-size-sm);
      overflow-wrap: anywhere;
    }
    p:empty {
      margin: 0;
    }
  `,
  template: `
    @if (menu()) {
      @if (offered()) {
        <div class="at" [attr.data-key]="key()">
          <button
            hx-button
            type="button"
            variant="text"
            severity="secondary"
            size="small"
            iconOnly
            aria-haspopup="menu"
            [attr.aria-expanded]="popup.open()"
            [attr.aria-busy]="sending()"
            [attr.aria-label]="'Priority of ' + name()"
            (click)="popup.toggle($event)"
          >
            <i class="pi pi-ellipsis-h" aria-hidden="true"></i>
          </button>
          <hx-menu #popup popup [model]="items()" [ariaLabel]="'Priority of ' + name()" />
        </div>
      }
    } @else if (offered()) {
      <div class="choice" [attr.data-key]="key()">
        <span aria-hidden="true">{{ tagged() ? 'Set priority' : 'Priority' }}</span>
        <hx-select-button
          size="small"
          [ariaLabel]="'Priority of ' + name()"
          [attr.aria-busy]="sending()"
          [options]="options"
          optionLabel="label"
          optionValue="value"
          [allowEmpty]="false"
          [value]="value()"
          (valueChange)="choose($event)"
        />
      </div>
    } @else if (!tagged()) {
      <p>Priority: {{ names[value()] }}</p>
    }
    <!-- The mark of a list row names the issue that raises it. -->
    @if (!menu() && target().raised_by; as by) {
      <p>Raised by {{ by }}, which is high.</p>
    }
    <p role="status">{{ message() }}</p>
  `,
})
export class PriorityChoice {
  private readonly api = inject(Api);
  private readonly follower = inject(Follower);
  private readonly store = inject(StateStore);
  private readonly me = inject(Me);
  private readonly select = viewChild(HxSelectButton);

  readonly target = input.required<PriorityTarget>();
  /** The place around it shows the value as a tag, so it is not said again. */
  readonly tagged = input(false, { transform: booleanAttribute });
  /** Stands in a list row: the choice is behind a menu. */
  readonly menu = input(false, { transform: booleanAttribute });

  protected readonly names = names;
  protected readonly options = (['high', 'normal', 'low'] as const).map((value) => ({
    value,
    label: names[value],
  }));
  protected readonly sending = signal(false);
  protected readonly message = signal('');
  protected readonly value = computed<Priority>(() => this.target().priority ?? 'normal');
  protected readonly items = computed<HxMenuItem[]>(() => [
    {
      label: 'Priority',
      items: this.options.map(({ value, label }) => ({
        label,
        active: value === this.value(),
        icon: value === this.value() ? 'pi pi-check' : undefined,
        command: () => void this.choose(value),
      })),
    },
  ]);
  protected readonly name = computed(() => `${this.target().repo} #${this.target().number}`);
  protected readonly key = computed(() => `${this.target().repo}#${this.target().number} priority`);
  protected readonly offered = computed(() => {
    const target = this.target();
    return !target.fixed && this.me.changes(target.user);
  });

  /** The value the person last saw, and the one their own change leads to. */
  private seen: Priority | undefined;
  private expected: unknown;
  /** What became of their last change, kept beside a change by someone else. */
  private outcome = '';

  constructor() {
    effect(() => {
      this.store.state();
      if (!this.target().fixed) {
        untracked(() => void this.me.read());
      }
    });
    // While a change is on its way its end is not known; afterwards it is compared.
    effect(() => {
      const value = this.value();
      if (!this.sending()) {
        untracked(() => this.see(value));
      }
    });
  }

  /** Says so when the value is another one than seen and than asked for. */
  private see(value: Priority): void {
    const before = this.seen;
    this.seen = value;
    if (before === undefined || before === value || value === this.expected) {
      return;
    }
    const change = this.target().raised_by
      ? 'It counts as high now, because of another issue.'
      : `The priority is now ${value}: it was changed elsewhere.`;
    this.message.set(this.outcome ? `${this.outcome} ${change}` : change);
    this.expected = undefined;
    this.outcome = '';
  }

  protected async choose(chosen: unknown): Promise<void> {
    const shown = this.value();
    if (chosen === shown) {
      return;
    }
    // The control shows what the dispatcher says, not what was pressed.
    this.select()?.value.set(shown);
    if (this.sending()) {
      return;
    }
    const { repo, number, raised_by } = this.target();
    // Kept without an answer: the change may have been taken.
    this.expected = chosen;
    this.sending.set(true);
    this.outcome = '';
    this.message.set('Sending …');
    const request = new AbortController();
    const unanswered = setTimeout(() => request.abort(), setPriorityWithin);
    try {
      const response = await this.api.post(
        '/v1/priority',
        { repo, number, priority: chosen },
        request.signal,
      );
      if (response.ok) {
        const answer = (await response.json()) as Answer;
        this.expected = answer.raised_by ? 'high' : answer.priority;
        // What a raised issue shows says nothing of what was set before.
        this.outcome = said(answer, raised_by ? answer.old : shown);
        this.message.set(this.outcome);
      } else {
        this.expected = undefined;
        this.outcome = await this.refusal(response);
        this.message.set(this.outcome);
      }
    } catch (error) {
      if (error instanceof TokenNotRenewed) {
        this.expected = undefined;
        this.outcome = 'Your sign-in could not be renewed. Nothing was changed; try again.';
        this.message.set(this.outcome);
      } else if (!(error instanceof SessionEnded)) {
        this.outcome = `No answer came, so ${unknownOutcome}`;
        this.message.set(this.outcome);
      }
    } finally {
      clearTimeout(unanswered);
      // Also ends the view for an ended session.
      await this.follower.reread();
      this.sending.set(false);
    }
  }

  private async refusal(response: Response): Promise<string> {
    const body = (await response.json().catch(() => ({}))) as {
      error?: string;
    };
    if (response.status === 403) {
      this.me.forget();
    }
    if (body.error && Object.hasOwn(priorityRefusals, body.error)) {
      return priorityRefusals[body.error];
    }
    if (response.status >= 500) {
      return `The dispatcher failed, so ${unknownOutcome}`;
    }
    return `The dispatcher refused the change (status ${response.status}).`;
  }
}

/** What the answer of the dispatcher tells the person, who saw `shown` before. */
function said(answer: Answer, shown: Priority): string {
  const parts = [
    answer.changed
      ? `The priority was set to ${answer.priority}.`
      : `It was set to ${answer.priority} already, so nothing changed.`,
  ];
  if (answer.changed && answer.old !== shown) {
    parts.push(`Someone else had set it to ${answer.old} meanwhile.`);
  }
  if (answer.raised_by && answer.priority !== 'high') {
    parts.push(`It still counts as high, because ${answer.raised_by} is high.`);
  }
  if (answer.unreleased_blockers.length) {
    parts.push(
      `Nobody released its blockers ${answer.unreleased_blockers.join(', ')}, ` +
        'so they are not worked on.',
    );
  }
  return parts.join(' ');
}
