import type { Me } from '../data/me';
import type { ReadItem } from '../data/read';
import { mayGiveBack } from '../item/give-back';
import { issue, itemPage, needsPerson, poimenLink } from './view';

/** What solves a handover; `as_today` leaves the actions as they are without a code. */
export type HandoverStep =
  | 'review_merge'
  | 'open_pull'
  | 'solve_conflict'
  | 'open_checks'
  | 'last_findings'
  | 'last_session'
  | 'open_issue'
  | 'give_back'
  | 'advisory'
  | 'poimen'
  | 'as_today';

/**
 * The step of each code of a handover (HandoverCodes of the dispatcher, docs/handover.md);
 * codes.spec.ts holds the two lists to each other.
 */
export const handoverSteps: Record<string, HandoverStep> = {
  person_merges: 'review_merge',
  workflow_files: 'review_merge',
  protected_path: 'review_merge',
  merge_refused: 'open_pull',
  merge_failed: 'open_pull',
  criteria_unproven: 'open_pull',
  head_unknown: 'open_pull',
  repair_unexpected: 'open_pull',
  conflict_budget_used: 'solve_conflict',
  checks_timeout: 'open_checks',
  checks_not_started: 'open_checks',
  base_red: 'open_checks',
  wait_too_long: 'open_issue',
  cause_remains: 'open_pull',
  budget_used: 'last_findings',
  repair_escalated: 'last_findings',
  needs_person: 'last_session',
  nothing_fixed: 'last_findings',
  session_failed: 'last_session',
  sessions_cancelled: 'last_session',
  result_unusable: 'last_session',
  no_verdict: 'last_session',
  withdrawn: 'open_issue',
  cost_limit: 'open_issue',
  blocked: 'open_issue',
  pull_closed: 'give_back',
  report_withheld: 'advisory',
  taken_over: 'poimen',
  state_unreadable: 'as_today',
  no_prompt: 'as_today',
  unknown_session: 'as_today',
};

/** The fragments of the page of an item that name an entry by what it is. */
export const lastReview = 'last-review';
export const lastSession = 'last-session';

/** A button of a row that leads somewhere; `name` is what a screen reader reads. */
export type RowAction =
  /** A link that leaves the app. */
  | { kind: 'link'; label: string; name: string; href: string }
  /** A page of the app, with `fragment` an entry on it. */
  | { kind: 'entry'; label: string; name: string; route: string[]; fragment?: string };

/** The button of a link that leaves the app; its name begins with what it shows. */
export const githubAction = (label: string, of: string, href: string) => ({
  kind: 'link' as const,
  label,
  name: `${label}: ${of} on GitHub (opens in a new tab)`,
  href,
});

/** The main action of a handed-over item: a link or a dialog that exists; the app merges nothing. */
export type HandoverAction =
  | Extract<RowAction, { kind: 'link' }>
  /** An entry of the timeline of the item. */
  | { kind: 'entry'; label: string; name: string; route: string[]; fragment: string }
  | { kind: 'give_back' }
  | { kind: 'poimen' };

/**
 * The main action of the item by its handover code. None for an item that waits for no person,
 * for a code without a step of its own, and where the step is not the person's to take.
 */
export function handoverAction(item: ReadItem, me: Me): HandoverAction | undefined {
  const code = item.handover_code;
  if (!needsPerson(item) || !code || !Object.hasOwn(handoverSteps, code)) {
    return undefined;
  }
  const { repo, number, pull } = item;
  const toIssue = () => githubAction(`Open issue #${number}`, repo, issue(repo, number));
  const toPull = (label: (pull: number) => string, path = '') =>
    pull
      ? githubAction(label(pull), repo, `https://github.com/${repo}/pull/${pull}${path}`)
      : toIssue();
  const toEntry = (label: string, fragment: string): HandoverAction => ({
    kind: 'entry',
    label,
    name: `${label}: ${repo} #${number}`,
    route: itemPage(repo, number),
    fragment,
  });
  switch (handoverSteps[code]) {
    case 'review_merge':
      return toPull((n) => `Review and merge #${n}`);
    case 'open_pull':
      return toPull((n) => `Open pull request #${n}`);
    case 'solve_conflict':
      return toPull((n) => `Solve the conflict in #${n}`);
    case 'open_checks':
      return toPull((n) => `Open the checks of #${n}`, '/checks');
    case 'last_findings':
      return toEntry('Read the last findings', lastReview);
    case 'last_session':
      return toEntry('Open the last session', lastSession);
    case 'open_issue':
      return toIssue();
    case 'advisory':
      return githubAction(
        'Open a security advisory',
        `${repo} #${number}`,
        `https://github.com/${repo}/security/advisories/new`,
      );
    case 'give_back':
      return mayGiveBack(item, me) ? { kind: 'give_back' } : undefined;
    case 'poimen':
      return poimenLink(item) ? { kind: 'poimen' } : undefined;
    case 'as_today':
      return undefined;
  }
}
