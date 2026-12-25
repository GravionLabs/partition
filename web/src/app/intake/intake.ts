/** What the page of the intake shows, from GET /v1/intake (docs/read.md). */
import type { ReadIntake, ReadIntakeIssue } from '../data/read';

/**
 * Why an issue is not accepted and what ends the wait, by the code of the dispatcher.
 * data/codes.spec.ts holds this to the codes of the Go code.
 */
export const intakeSentences: Record<string, string> = {
  proposal: 'It is a proposal: it waits until a person releases it.',
  no_mark: 'It has no ready mark: it waits until a person sets one.',
  mark_outdated:
    'Its ready mark is for another text: it waits until a person sets one for this text.',
  skip_label: 'It has a skip label: it waits until the label is removed.',
  blocked: 'It has an open blocker: it waits until every blocker is closed.',
  requires:
    'A Requires: line of it or of its Feature is not met: it waits until what the line names is there.',
  kind_refused:
    'Its kind of work is refused: it waits until a person corrects what the comment on the issue names.',
};

/** A code in words; one the app does not know as the dispatcher names it. */
export const reasonWords = (code: string) =>
  Object.hasOwn(intakeSentences, code) ? intakeSentences[code] : code;

/** The codes that `partition issue ready` ends the wait of. */
const byReadyMark: readonly string[] = ['proposal', 'no_mark', 'mark_outdated'];

/** The command that ends the wait, or none. */
export const readyCommand = (issue: ReadIntakeIssue) =>
  byReadyMark.includes(issue.code) ? `partition issue ready ${issue.repo}#${issue.number}` : null;

/** A repository with what waits in it. */
export interface RepoIntake {
  repo: string;
  issues: ReadIntakeIssue[];
  /** Not read completely yet: issues may be missing. */
  unread: boolean;
}

/** Every repository with an entry or not read yet, by name. `repo` narrows to one, "" is every one. */
export function repoIntake(intake: ReadIntake, repo: string): RepoIntake[] {
  const all = new Map<string, RepoIntake>();
  const of = (name: string) => {
    const key = name.toLowerCase();
    const found = all.get(key) ?? { repo: name, issues: [], unread: false };
    all.set(key, found);
    return found;
  };
  for (const name of intake.unread_repos) {
    of(name).unread = true;
  }
  for (const issue of intake.issues) {
    of(issue.repo).issues.push(issue);
  }
  return [...all.values()]
    .filter((r) => !repo || r.repo.toLowerCase() === repo.toLowerCase())
    .sort((a, b) => a.repo.localeCompare(b.repo));
}
