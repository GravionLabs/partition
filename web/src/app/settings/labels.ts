/** The labels of partition: those of the instance as a person types them, and those with a fixed name. */
import type { Repository } from './repository';
import type { FieldErrors } from './values';

/** What holds while a label of the instance is `null` (docs/configuration.md). */
export const defaultAcceptLabel = 'ready';
export const defaultSkipLabels = ['interactive', 'needs-decision'];

/** The renamed labels, the new and the old name of each (docs/configuration.md). */
const renamed = [
  ['partition:auto', 'agent:auto'],
  ['partition:plan', 'agent:plan'],
  ['partition:proposal', 'agent:proposal'],
];

/**
 * The names under which a label is in force: the old name of a renamed label counts too until the
 * changeover of a repository has ended.
 */
export function inForce(label: string, ended = false): string {
  const pair = renamed.find((names) => names.includes(label.toLowerCase()));
  if (!pair) {
    return label;
  }
  return ended ? pair[0] : pair.join(' or ');
}

/** The labels of the instance that hold for a repository without its own. */
export interface InstanceLabels {
  accept: string;
  skip: string[];
}

/** From the stored values; one never set is its default. */
export const instanceLabels = (
  accept: { value: unknown },
  skip: { value: unknown },
): InstanceLabels => ({
  accept: (accept.value as string | null) ?? defaultAcceptLabel,
  skip: (skip.value as string[] | null) ?? defaultSkipLabels,
});

export type LabelName = 'accept_label' | 'skip_labels';

/** `none` is only of the skip labels: an empty list, which is not the default. */
export interface LabelDraft {
  choice: 'default' | 'none' | 'own';
  text: string;
}

export function labelDraft(value: unknown): LabelDraft {
  if (value === null || value === undefined) {
    return { choice: 'default', text: '' };
  }
  if (Array.isArray(value)) {
    return value.length ? { choice: 'own', text: value.join(', ') } : { choice: 'none', text: '' };
  }
  return { choice: 'own', text: String(value) };
}

export function labelValue(
  name: LabelName,
  draft: LabelDraft,
): { value: string | string[] | null } | { errors: FieldErrors } {
  if (draft.choice === 'default') {
    return { value: null };
  }
  if (draft.choice === 'none') {
    return { value: [] };
  }
  if (name === 'accept_label') {
    const label = draft.text.trim();
    return label
      ? { value: label }
      : { errors: { text: 'Write the label, or choose the default.' } };
  }
  const labels = draft.text
    .split(',')
    .map((s) => s.trim())
    .filter(Boolean);
  return labels.length
    ? { value: labels }
    : {
        errors: {
          text: 'Write a label, or choose no skip label or the default.',
        },
      };
}

export function describeLabels(name: LabelName, value: unknown): string[] {
  if (value === null || value === undefined) {
    const labels = name === 'accept_label' ? defaultAcceptLabel : defaultSkipLabels.join(', ');
    return [`The default: ${labels}`];
  }
  if (Array.isArray(value)) {
    return [value.map((label) => inForce(String(label))).join(', ') || 'No skip label'];
  }
  return [inForce(String(value))];
}

/** What follows from another accept label of the instance. Labels are compared without case. */
export function acceptNotes(
  repositories: { repo: string; value: Repository }[],
  current: unknown,
  next: unknown,
): string[] {
  const label = (value: unknown) => (value as string | null) ?? defaultAcceptLabel;
  if (inForce(label(current).toLowerCase()) === inForce(label(next).toLowerCase())) {
    return [];
  }
  const own = repositories
    .filter((r) => r.value.accept_label !== null)
    .map((r) => `${r.repo} (${inForce(r.value.accept_label!, r.value.old_labels_ended)})`);
  return [
    `Open issues without the label ${inForce(label(next))} are not accepted any more.`,
    ...(own.length
      ? [`These repositories have a label of their own and stay as they are: ${own.join(', ')}.`]
      : []),
  ];
}

export const fixedLabels = [
  {
    name: 'agent:handover',
    use: 'Marks an issue handed to a person; it is taken off when the item goes on.',
  },
  {
    name: 'partition:proposal',
    use: 'Marks an issue that partition proposes; the label releases nothing. agent:proposal counts too until the changeover of a repository ends.',
  },
  {
    name: 'partition:plan',
    use: 'Asks for a planning session on an open issue of a repository with planning sessions, unless the repository names another label. agent:plan counts too until the changeover of the repository ends.',
  },
  {
    name: 'bug',
    use: 'Marks a fault: partition counts these issues and opens them itself, as for a flaky check or a red base.',
  },
  {
    name: 'dependencies',
    use: 'Marks an issue that partition opens for a red dependency update or a vulnerability alert.',
  },
  {
    name: 'needs:<tag>',
    use: 'Lets only a worker with that tag take the jobs of the issue.',
  },
  {
    name: 'feature',
    use: 'Marks a Feature, as [Feature] in the title does; its requirements hold for its sub-issues too.',
  },
  {
    name: 'pbi',
    use: 'Marks a backlog item, as [PBI] in the title does, to find when the release of a Feature holds its work.',
  },
];
