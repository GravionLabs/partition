/** What the page of a repository says about a change before it is made. */
import { inForce } from './labels';
import type { Repository } from './repository';

/** What a field that may be empty says: what is stored, or what holds without it. */
export const inForceHint = (stored: string | number | null | undefined, unset: string) =>
  stored === null || stored === undefined || stored === ''
    ? `In force: ${unset}, the default`
    : `In force: ${stored}, of this repository`;

/** What holds while a field is empty, for the inherited state of `hx-field`. */
export const inherited = (value: string | number, source = 'default') => ({
  value: String(value),
  source,
});

/** What is missing before the repository can be switched on. */
export const missing = (repo: string, user: string) =>
  `Before it can be switched on, ${user} needs the grant: on server, run ` +
  `partition user grant ${user} ${repo}. For a repository on GitHub the app has to be ` +
  `installed on it.`;

/** What follows from a change of the user or the base, and from switching on or off. */
export function consequences(
  repo: string,
  instanceAccept: string | null,
  current: Repository,
  next: Repository,
): string[] {
  const notes: string[] = [];
  if (next.base !== current.base) {
    notes.push(
      `New items are merged into ${next.base}. Items accepted before keep the base ${current.base}.`,
    );
  }
  if (next.user !== current.user) {
    notes.push(
      `The workers of ${next.user} take the jobs of new items, and ${current.user} manages the ` +
        `repository no more. Items accepted before stay with ${current.user}.`,
    );
    if (next.on) {
      notes.push(`It stays on only if ${next.user} has the grant.`);
    }
  }
  if (next.on && !current.on) {
    const label = next.accept_label ?? instanceAccept;
    notes.push(
      `partition accepts issues ` +
        `${label ? `with the label ${inForce(label, next.old_labels_ended)}` : 'with the accept label'} ` +
        `and starts agents on the workers of ${next.user}; their work is merged into ` +
        `${next.base} as the flow says.`,
    );
  }
  if (!next.on && current.on) {
    notes.push('It accepts no new item and starts no new task. Items in work go on.');
  }
  return notes;
}

/** What goes and what stays when a repository is removed (docs/configuration.md). */
export const removal = (repo: string) => [
  `partition forgets the settings of ${repo}: base, user, labels, switches and release. It accepts no issue of it and starts no task.`,
  'What stays: the repository on GitHub with its issues and pull requests, the events, merged items and figures partition recorded, the grants of its users and the clones of the workers. It can be added again and starts switched off.',
];
