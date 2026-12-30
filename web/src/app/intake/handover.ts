/** What a handover of an issue says (ADR 0014, docs/read.md, "Hand an issue over"). */
import type { ReadSetting } from '../data/read';

/**
 * The text of an issue with its control characters and invisible format characters written as
 * `\u{…}`, as `partition issue ready` shows it (`visible` in cmd/partition/issue.go). Printable
 * are letters, marks, numbers, punctuation, symbols and the plain space.
 */
export const visible = (text: string): string =>
  text
    .replaceAll('\r\n', '\n')
    .replace(
      /[^\p{L}\p{M}\p{N}\p{P}\p{S} \n\t]/gu,
      (c) => `\\u{${c.codePointAt(0)!.toString(16).toUpperCase().padStart(4, '0')}}`,
    );

const notAllowed =
  'You may not hand over this issue. It needs the operator role for an issue of your own ' +
  'repository, or the admin role.';

/**
 * What each refusal of GET /v1/open-issue, POST /v1/ready and POST /v1/refine says to the person.
 * data/codes.spec.ts holds this to the codes of the Go code.
 */
export const handoverRefusals: Record<string, string> = {
  no_right: notAllowed,
  account_not_linked: 'Your account is not linked to a user, so it may not hand over an issue.',
  no_repo: 'This repository takes no new items, or you may not see it.',
  no_github: 'This dispatcher has no GitHub App, so nothing can be handed over.',
  no_issue: 'There is no such issue to hand over, or it moved.',
  already_item: 'partition has this issue as an item already.',
  pull_request: 'This is a pull request, not an issue.',
  issue_closed: 'This issue is closed.',
  collecting_issue: 'This is the collecting issue of a refine run.',
  issue_changed: 'The title or text changed on GitHub meanwhile.',
  repository_off: 'This repository is switched off.',
  refinement_off: 'The refinement is not switched on for this repository.',
  release_ended:
    'The issue was closed, moved or edited while it was handed over. The release is recorded, ' +
    'and nothing was written to GitHub.',
  github_read_failed: 'GitHub could not be read.',
  github_write_failed: 'GitHub refused the label of the refinement.',
};

/** The answer of POST /v1/ready. */
export interface ReadyAnswer {
  mark: 'written' | 'pending';
  skip_labels: string[];
  blockers: string[];
  requires: string[];
}

/** The answer of POST /v1/refine. */
export interface RefineAnswer {
  label: string;
  added: boolean;
}

/** Whether the mark is written, and what still holds the issue back, in words. */
export function readyWords(answer: ReadyAnswer): string {
  const parts = [
    answer.mark === 'written'
      ? 'The ready mark is written.'
      : 'The release is recorded, but the ready mark is not written yet: the dispatcher writes it later.',
  ];
  const holds: string[] = [];
  if (answer.skip_labels.length) {
    holds.push(
      `It has a skip label (${visible(answer.skip_labels.join(', '))}): it waits until the label is removed.`,
    );
  }
  if (answer.blockers.length) {
    holds.push(
      `It has an open blocker (${answer.blockers.join(', ')}): it waits until every blocker is closed.`,
    );
  }
  if (answer.requires.length) {
    holds.push(
      `A Requires: line is not met (${visible(answer.requires.join(', '))}): it waits until what the line names is there.`,
    );
  }
  return [
    ...parts,
    ...(holds.length
      ? holds
      : ['No skip label, open blocker or unmet Requires: line holds it back.']),
  ].join(' ');
}

/** What became of a request that hands an issue over. */
export type HandOutcome =
  | { kind: 'ready'; answer: ReadyAnswer }
  | { kind: 'refused'; status: number; error: string }
  /** The sign-in could not be renewed, so nothing was sent. */
  | { kind: 'signed_out' }
  | { kind: 'unanswered' };

const unknownOutcome = 'it is not known whether the issue was handed over.';

/** A refusal or failure with the status and the code of the answer, in words. */
export function refusedWords(status: number, error: string): string {
  if (Object.hasOwn(handoverRefusals, error)) {
    return handoverRefusals[error];
  }
  if (status >= 500) {
    return `The dispatcher failed, so ${unknownOutcome}`;
  }
  return `The dispatcher refused the change (status ${status}).`;
}

/** What became of one issue of a handover, in words. */
export function outcomeWords(outcome: HandOutcome): string {
  switch (outcome.kind) {
    case 'ready':
      return readyWords(outcome.answer);
    case 'refused':
      return outcome.error === 'issue_changed'
        ? `${handoverRefusals[outcome.error]} Nothing was handed over.`
        : refusedWords(outcome.status, outcome.error);
    case 'signed_out':
      return 'Your sign-in could not be renewed. Nothing was handed over; try again.';
    case 'unanswered':
      return `No answer came, so ${unknownOutcome}`;
  }
}

export const countIssues = (count: number): string =>
  `${count} ${count === 1 ? 'issue' : 'issues'}`;

/** The button that releases the texts of a number of issues. */
export const markLabel = (count: number): string => `Mark ${countIssues(count)} as ready`;

/** What the settings of the store say about when refine runs of a repository start. */
interface Trigger {
  refine_at?: string | null;
  refine_on_label?: boolean;
}

/** When the next refine run may take an issue of the repository (docs/flow.md, "Refine runs"). */
export function refineWhen(settings: ReadSetting[] | null, repo: string): string {
  const found = settings?.find(
    (s) => s.name === 'repository' && s.repo?.toLowerCase() === repo.toLowerCase(),
  );
  const trigger = found?.value as Trigger | null | undefined;
  if (!trigger) {
    return 'When a refine run takes it is not known here.';
  }
  const command = `by the command partition refine start`;
  const ways: string[] = [];
  if (trigger.refine_on_label) {
    ways.push('10 minutes after the last refine label was set in the repository');
  }
  if (trigger.refine_at) {
    ways.push(`at ${trigger.refine_at}, once a day`);
  }
  return ways.length
    ? `The next refine run may take it ${ways.join(', or ')}, or earlier ${command}.`
    : `No refine run starts by itself: the next one takes it when started ${command}.`;
}
