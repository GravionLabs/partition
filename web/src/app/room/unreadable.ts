import type { ReadUnreadableRepo } from '../data/read';

interface Words {
  why: (branch: string) => string;
  todo: string;
  /** Whether a failure of this kind waits for a person: it gets a row and so a notification. */
  person: boolean;
}

/** Why a repository cannot be read and what to do, for each code of the read side (docs/read.md). */
export const unreadableSentences: Record<ReadUnreadableRepo['code'], Words> = {
  base_branch_missing: {
    why: (branch) => `The base branch ${branch} does not exist.`,
    todo: 'Create the branch again, or set another base in the settings of the repository.',
    person: true,
  },
  not_reachable: {
    why: () => 'The repository is gone or the GitHub App is not installed for it.',
    todo: 'Install the GitHub App for the repository, or remove the repository in the settings.',
    person: true,
  },
  no_permission: {
    why: () => 'The GitHub App may not read the repository.',
    todo: 'Give the GitHub App its permissions on GitHub and accept them for the installation.',
    person: true,
  },
  // One error of GitHub is no reason to ring anybody: the next read may be fine.
  read_failed: {
    why: () => 'The last read failed.',
    todo: 'The dispatcher reads again. If this stays, look at its log.',
    person: false,
  },
};

/** The words of an entry; a code the app does not know is shown as it is. */
export function unreadableWords(entry: ReadUnreadableRepo) {
  const known = Object.hasOwn(unreadableSentences, entry.code)
    ? unreadableSentences[entry.code]
    : undefined;
  return {
    why: known ? known.why(entry.branch ?? '') : entry.code,
    todo: known ? known.todo : 'Look at the log of the dispatcher.',
    person: known?.person ?? false,
  };
}

/** Names one failure: it stays while the repository keeps failing. */
export const unreadableKey = (entry: ReadUnreadableRepo) =>
  `unreadable ${entry.repo} ${entry.since}`;
