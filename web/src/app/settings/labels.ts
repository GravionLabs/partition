/** The labels of partition: those of the instance as a person types them, and those with a fixed name. */
import type { Repository } from './repository';
import type { FieldErrors } from './values';

/** What holds while a label of the instance is `null` (docs/configuration.md). */
export const defaultAcceptLabel = 'ready';
export const defaultSkipLabels = ['interactive', 'needs-decision'];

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
    return [value.join(', ') || 'No skip label'];
  }
  return [String(value)];
}

/** What follows from another accept label of the instance. Labels are compared without case. */
export function acceptNotes(
  repositories: { repo: string; value: Repository }[],
  current: unknown,
  next: unknown,
): string[] {
  const label = (value: unknown) => (value as string | null) ?? defaultAcceptLabel;
  if (label(current).toLowerCase() === label(next).toLowerCase()) {
    return [];
  }
  const own = repositories
    .filter((r) => r.value.accept_label !== null)
    .map((r) => `${r.repo} (${r.value.accept_label})`);
  return [
    `Open issues without the label ${label(next)} are not accepted any more.`,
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
    name: 'agent:proposal',
    use: 'Marks an issue that partition proposes; the label releases nothing.',
  },
  {
    name: 'agent:plan',
    use: 'Asks for a planning session on an open issue of a repository with planning sessions, unless the repository names another label.',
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
