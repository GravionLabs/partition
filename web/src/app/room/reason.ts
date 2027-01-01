import { ChangeDetectionStrategy, Component, computed, input } from '@angular/core';

/** The codes of a refused merge in plain words; docs/flow.md names what they mean. */
export const mergeRefusals: Record<string, string> = {
  head_changed: 'the pull request got new commits',
  checks_pending: 'the checks have not finished',
  checks_failed: 'the checks failed',
  conflict: 'the pull request conflicts with its base',
  closed: 'the pull request was closed',
  draft: 'the pull request is a draft',
  withdrawn: 'the issue was taken back',
  workflow_files: 'only a person may merge a change to workflow files',
  protected_path: 'only a person may merge a change to these protected paths',
  gates: 'a gate of the flow does not hold',
  not_the_sync: 'the pull request is not the one that was asked for to merge the branches',
  pictures_in_change: 'only a person may merge a change that carries the branch of the pictures',
};

/** A code of a refused merge in plain words; an unknown one as it is recorded. */
export const refusalWords = (code: string) =>
  Object.hasOwn(mergeRefusals, code) ? mergeRefusals[code] : code;

/** A reason of the event log as the app shows it (docs/running.md). */
export const plainReason = (reason: string) =>
  reason.replace(
    /^(the merge was refused: )(\w+)/,
    (_, start: string, code: string) => start + refusalWords(code),
  );

/**
 * The sentence of each code of a handover (HandoverCodes of the dispatcher, docs/handover.md);
 * codes.spec.ts holds the two lists to each other.
 */
export const handoverSentences: Record<string, string> = {
  workflow_files: 'The pull request changes a workflow file, so a person has to merge it.',
  protected_path: 'The pull request changes a protected path, so a person has to merge it.',
  merge_refused: 'The merge was refused.',
  merge_failed: 'The merge failed too often.',
  cost_limit: 'The cost limit of the issue is reached.',
  budget_used: 'The budget of worker sessions is used up.',
  conflict_budget_used: 'The sessions that solve conflicts are used up.',
  session_failed: 'A session failed.',
  sessions_cancelled: 'Sessions were cancelled too often.',
  result_unusable: 'The result of a session cannot be used.',
  blocked: 'A session says that it cannot deliver the issue.',
  criteria_unproven: 'The reviews did not show that every criterion is met.',
  nothing_fixed: 'Two fix sessions in a row changed nothing.',
  repair_escalated: 'A repair session says that a person has to decide.',
  needs_person: 'Only a person can solve this.',
  checks_timeout: 'The checks did not finish in time.',
  checks_not_started: 'GitHub did not start the checks.',
  base_red: 'The checks of the pull request and of its base are red.',
  wait_too_long: 'A cause ends later than an item waits.',
  cause_remains: 'A cause that ends by itself is still there after a wait.',
  pull_closed: 'The pull request was closed without a merge.',
  withdrawn: 'The issue was taken back.',
  taken_over: 'A person took the item over.',
  person_merges: 'This flow leaves the merge to a person.',
  state_unreadable: 'The state of the item cannot be read.',
  no_prompt: 'The policy has no prompt for a session.',
  no_verdict: 'A review gave no verdict.',
  unknown_session: 'The flow got the result of a session it does not know.',
  head_unknown: 'The pull request has a new head that the merge did not name.',
  repair_unexpected: 'A repair session ran with nothing to repair.',
  report_withheld: 'The report names a security flaw of a public repository and is withheld.',
};

/**
 * The codes of the handovers by rule: a person has to merge these, so they are no disturbance.
 * Their main action is "Review and merge" (handover-action.ts).
 */
export const ruleCodes: ReadonlySet<string> = new Set([
  'protected_path',
  'workflow_files',
  'person_merges',
]);

/** The step a session named, between the marks the flow puts around it (internal/flow/solve.go). */
function stepOfPerson(reason: string): string {
  const start = 'the step to take: ';
  const from = reason.indexOf(start);
  const to = reason.lastIndexOf('; handed over before because: ');
  return from >= 0 && to > from ? reason.slice(from + start.length, to) : '';
}

/**
 * A handover as the app shows it: `line` is the sentence of its code, and `detail` the recorded
 * reason, shown on demand. Without a code the app knows, the line is the recorded reason.
 * `coded` says which of the two the line is.
 */
export function handover(code: string | undefined, reason: string | undefined) {
  const recorded = reason ? plainReason(reason) : '';
  const step = code === 'needs_person' ? stepOfPerson(recorded) : '';
  if (step) {
    return { line: `Only a person can solve this: ${step}`, detail: recorded, coded: true };
  }
  if (code && Object.hasOwn(handoverSentences, code)) {
    return { line: handoverSentences[code], detail: recorded || undefined, coded: true };
  }
  return { line: recorded || 'No reason was recorded.', detail: undefined, coded: false };
}

/**
 * A text from GitHub or a session, with what stands between backticks as code.
 * It stays text: nothing in it is read as HTML.
 */
@Component({
  selector: 'app-prose',
  changeDetection: ChangeDetectionStrategy.OnPush,
  styles: `
    code {
      font-size: var(--h-font-size-sm);
    }
  `,
  template: `
    @for (part of parts(); track $index) {
      @if ($odd) {
        <code>{{ part }}</code>
      } @else {
        <span>{{ part }}</span>
      }
    }
  `,
})
export class Prose {
  readonly text = input.required<string>();
  /** The odd parts stood between backticks. */
  protected readonly parts = computed(() => this.text().split(/`([^`\n]+)`/));
}

/** A recorded text behind "more": closed at first, and opened by click, touch or keyboard. */
@Component({
  selector: 'app-more',
  imports: [Prose],
  changeDetection: ChangeDetectionStrategy.OnPush,
  styles: `
    :host {
      display: block;
      font-size: var(--h-font-size-sm);
      overflow-wrap: anywhere;
    }
    summary {
      width: fit-content;
      margin-inline: calc(-1 * var(--h-space-1));
      padding: 0.25rem var(--h-space-1);
      border-radius: var(--h-border-radius-md);
      color: var(--h-primary-color);
      cursor: pointer;
    }
    summary:hover {
      background: var(--h-content-hover-background);
    }
    summary:focus-visible {
      outline: 2px solid var(--h-primary-color);
      outline-offset: 2px;
    }
    p {
      margin: 0.25rem 0;
    }
  `,
  template: `
    <details>
      <summary [attr.aria-label]="label() || null">more</summary>
      <p><app-prose [text]="text()" /></p>
    </details>
  `,
})
export class More {
  readonly text = input.required<string>();
  /** The name of the control where "more" alone does not say of what; it begins with "more". */
  readonly label = input('');
}
