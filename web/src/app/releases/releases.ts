/** What the page of the releases shows, from the state and the settings. */
import type { ReadRelease, ReadSetting, ReadTask } from '../data/read';
import { waitReason } from '../room/wait-reason';

/** A repository with its releases. */
export interface RepoReleases {
  repo: string;
  open?: ReadRelease;
  ended?: ReadRelease;
}

const needsPerson = (r: RepoReleases) => (r.open?.needs_person ? 0 : 1);

/**
 * Every repository with a `release` section and every one the state has a release of; those whose
 * release needs a person come first. `repo` narrows them to one, "" is every one.
 */
export function repoReleases(
  settings: ReadSetting[],
  releases: ReadRelease[],
  repo: string,
): RepoReleases[] {
  const all = new Map<string, RepoReleases>();
  const of = (name: string) => {
    const key = name.toLowerCase();
    const found = all.get(key) ?? { repo: name };
    all.set(key, found);
    return found;
  };
  for (const s of settings) {
    if (s.name === 'repository' && s.repo && (s.value as { release?: unknown } | null)?.release) {
      of(s.repo);
    }
  }
  for (const r of releases) {
    of(r.repo)[r.open ? 'open' : 'ended'] = r;
  }
  return [...all.values()]
    .filter((r) => !repo || r.repo.toLowerCase() === repo.toLowerCase())
    .sort((a, b) => needsPerson(a) - needsPerson(b) || a.repo.localeCompare(b.repo));
}

const steps: Record<string, string> = {
  new: 'Waits for the dispatcher',
  choosing: 'Choosing a commit',
  building: 'Building the candidate',
  testing: 'Testing the candidate',
  preparing: 'Preparing the pull request',
  fixing: 'Fixing faults',
  asking: 'Asking a person',
  approval: 'Waiting for approval',
  merging: 'Merging',
  releasing: 'Releasing',
};

/** A step of an open release in words; an unknown one as the dispatcher names it. */
export const stepWords = (step: string) => (Object.hasOwn(steps, step) ? steps[step] : step);

/** How a release ended, as the tag of its state (docs/STYLEGUIDE.md). */
export function outcome(step: string) {
  switch (step) {
    case 'released':
      return { severity: 'success', icon: 'pi pi-check', value: 'Released' } as const;
    case 'stopped':
      return { severity: 'secondary', icon: 'pi pi-stop-circle', value: 'Stopped' } as const;
    case 'failed':
      return { severity: 'danger', icon: 'pi pi-times-circle', value: 'Failed' } as const;
    case 'empty':
      return { severity: 'secondary', icon: 'pi pi-minus-circle', value: 'Nothing new' } as const;
    default:
      return { severity: 'secondary', icon: 'pi pi-circle', value: step } as const;
  }
}

/**
 * What an open release waits for, as the dispatcher says it. While the session that tries its
 * candidate has no worker, it is a worker for that test, with the reason of the waiting job.
 */
export function waitsFor(release: ReadRelease, tasks: ReadTask[]): string | undefined {
  const sentence = release.waiting;
  // The dispatcher names the task of the test at the end of its sentence.
  const job =
    release.step === 'testing'
      ? tasks.find((t) =>
          sentence?.toLowerCase().endsWith(` by ${t.repo}#task-${t.number}`.toLowerCase()),
        )?.waiting
      : undefined;
  return job ? `a worker for ${sentence}. ${waitReason(job)}` : sentence;
}

export const shortCommit = (commit: string) => commit.slice(0, 12);

export interface Part {
  text: string;
  /** Set for an address. */
  href?: string;
}

/** A sentence of the dispatcher, cut at its addresses; what ends a sentence is no part of one. */
export function linked(sentence: string): Part[] {
  return sentence
    .split(/(https?:\/\/[^\s<>"'`]*[^\s<>"'`.,;:!?)\]])/)
    .map((text, i) => (i % 2 ? { text, href: text } : { text }))
    .filter((part) => part.text);
}

/** A word of a command as a shell takes it literally. */
const word = (value: string) =>
  /^[\w.@+/][\w.@+/=:,-]*$/.test(value) ? value : `'${value.replaceAll("'", `'\\''`)}'`;

export interface Command {
  name: string;
  /** What it does, in words. */
  does: string;
  line: string;
}

/** The commands the dispatcher says apply to a release, ready to copy. */
export function commands(release: ReadRelease): Command[] {
  const repo = word(release.repo);
  const candidate = release.candidate?.version || release.candidate?.commit;
  return (release.commands ?? []).flatMap((name): Command[] => {
    switch (name) {
      case 'approve':
        return candidate
          ? [
              {
                name,
                does: 'Approve the candidate',
                line: `partition release approve ${word(release.user)} ${repo} ${word(candidate)}`,
              },
            ]
          : [];
      case 'continue':
        return [{ name, does: 'Go on', line: `partition release continue ${repo}` }];
      case 'stop':
        return [{ name, does: 'Stop the release', line: `partition release stop ${repo}` }];
      default:
        return [];
    }
  });
}
