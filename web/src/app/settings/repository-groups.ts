/** The groups of the page of a repository: their address, their keys and the fields of each. */
import { type Repository, repositoryChanges, type RepositoryDraft } from './repository';

/** In the order of the page. Each key that the web app sets is in exactly one. */
export const groups = [
  { id: 'general', title: 'General', keys: ['on', 'base', 'user', 'item_user', 'sandbox'] },
  {
    id: 'intake',
    title: 'Intake',
    keys: [
      'accept_label',
      'skip_labels',
      'accept_by_label',
      'accepted_label',
      'open_items_limit',
    ],
  },
  { id: 'merge', title: 'After the merge', keys: ['close_issues', 'delete_branches'] },
  {
    id: 'disturbances',
    title: 'Disturbances',
    keys: [
      'flaky_issues',
      'red_base_issues',
      'red_base_repairs',
      'dependency_issues',
      'observe_patterns',
      'proposals',
    ],
  },
  {
    id: 'planning',
    title: 'Planning and refinement',
    keys: [
      'plan_issues',
      'plan_label',
      'breakdown_issues',
      'breakdown_label',
      'refine_issues',
      'refine_label',
      'refine_limit',
      'refine_at',
      'refine_clears',
      'refine_write',
      'refine_split',
      'refine_on_label',
      'refine_proposals',
    ],
  },
  { id: 'release', title: 'Release', keys: ['release'] },
  { id: 'review', title: 'Project review', keys: ['rhythms', 'review_proposals_limit'] },
  /** For an admin; it saves no key. */
  { id: 'remove', title: 'Remove', keys: [] },
] as const satisfies readonly {
  id: string;
  title: string;
  keys: readonly (keyof Repository)[];
}[];

export type Group = (typeof groups)[number]['id'];
/** A group with a form. */
export type Section = Exclude<Group, 'remove'>;

/** A repository and the group of its page that is shown. */
export interface Place {
  repo: string;
  group: Group;
}

const keysOf = (group: Group): readonly string[] => groups.find((g) => g.id === group)!.keys;
export const groupTitle = (group: Group): string => groups.find((g) => g.id === group)!.title;

/**
 * The address of a group below `/settings`. A name may have a dot, and the dispatcher takes a last
 * segment with a dot for a file, so one more segment always follows it: `settings` for General.
 */
export const repositoryPath = ({ repo, group }: Place) =>
  `repositories/${repo}/${group === 'general' ? 'settings' : group}`;

export function repositoryPlace(address: string): Place | null {
  const found = /^repositories\/([^/]+\/[^/]+)\/([a-z]+)$/.exec(address);
  if (!found) {
    return null;
  }
  const [, repo, last] = found;
  if (last === 'settings') {
    return { repo, group: 'general' };
  }
  const group = groups.find((g) => g.id === last && g.id !== 'general');
  return group ? { repo, group: group.id } : null;
}

/** What the person changed of one group. */
export function sectionChanges(
  section: Section,
  from: Repository,
  draft: RepositoryDraft,
): Partial<Repository> {
  const keys = keysOf(section);
  return Object.fromEntries(
    Object.entries(repositoryChanges(from, draft)).filter(([key]) => keys.includes(key)),
  );
}

/** The fields of release and rhythm, which the dispatcher names one by one. */
const releaseFields = ['candidate_workflow', 'release_workflow', 'release_check', 'test_needs'];
const rhythmFields = ['every_weeks', 'at', 'time_zone'];

/** The field of a form a refusal is shown at; none when that form does not have it. */
export function sectionField(section: Section, field: string): string {
  const fields = [
    ...keysOf(section),
    ...(section === 'release' ? releaseFields : section === 'review' ? rhythmFields : []),
  ];
  return fields.includes(field) ? field : '';
}

/** Whether both are the same page of the same repository, or none. */
export const samePlace = (a: Place | null, b: Place | null) =>
  a?.repo === b?.repo && a?.group === b?.group;
