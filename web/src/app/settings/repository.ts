/** A repository of the settings (docs/read.md): its value, what a person types, and both as text. */
import type { ReadRhythm } from '../data/read';
import { exact } from '../room/time';
import { inForce } from './labels';

export interface Release {
  candidate_workflow: string;
  release_workflow: string;
  /** The file with the instructions of the check after a release; absent for none. */
  release_check?: string;
  test: boolean | null;
  test_needs: string[] | null;
  /** Who starts a release; absent is a person. The dialog does not set it. */
  release_start?: string;
}

/** Everything the store holds of a repository; a change sends all of it. */
export interface Repository {
  on: boolean;
  base: string;
  user: string;
  accept_label: string | null;
  skip_labels: string[] | null;
  close_issues: boolean;
  /** Absent or null is on. */
  delete_branches?: boolean | null;
  flaky_issues: boolean;
  red_base_issues: boolean;
  red_base_repairs?: boolean;
  red_base_revert?: boolean;
  red_base_revert_after?: number | null;
  /** Absent in a setting stored before the key, which is off. */
  dependency_issues?: boolean;
  /** Absent or null without issues of code scanning alerts; the dialog does not set it. */
  code_scanning?: { severity?: string; days?: number; label?: string } | null;
  /** Absent unless secret scanning alerts are notified; the dialog does not set it. */
  secret_scanning?: boolean;
  proposals: boolean;
  observe_patterns?: boolean;
  /** The most open proposals of project reviews; absent or null is the default. */
  review_proposals_limit?: number | null;
  /** How many items may be in work before no new one is started; absent or null is no limit. */
  open_items_limit?: number | null;
  /** Absent unless on, which needs refine runs. */
  refine_proposals?: boolean;
  plan_issues: boolean;
  plan_label: string | null;
  /** Absent unless refine runs are on, which the label and the limit need. */
  refine_issues?: boolean;
  refine_label?: string | null;
  refine_limit?: number | null;
  /** "HH:MM Zone"; absent without a time of day for refine runs. */
  refine_at?: string | null;
  /** Absent unless refine runs start after the label. */
  refine_on_label?: boolean;
  /** Labels a release of a refine run takes off; absent without one. */
  refine_clears?: string[] | null;
  /** Absent unless the old label names agent:<action> no longer count. */
  old_labels_ended?: boolean;
  release: Release | null;
  /** By kind of task; absent or null without a rhythm. */
  rhythms?: Record<string, Rhythm> | null;
}

export interface Rhythm {
  /** One of the two is set; a project review has weeks. */
  every_days?: number;
  every_weeks?: number;
  at: string;
  time_zone: string;
}

/** The kind of task whose rhythm the dialog sets. */
export const reviewKind = 'project-review';

export const switches = [
  { key: 'close_issues', label: 'Close the issue of a merged item' },
  { key: 'delete_branches', label: 'Delete the branch of a merged item' },
  { key: 'flaky_issues', label: 'Issues for flaky checks' },
  { key: 'red_base_issues', label: 'Bug issues for a red base' },
  { key: 'red_base_repairs', label: 'Release the repair of a red base without a person' },
  { key: 'red_base_revert', label: 'Take back the merge that turned the base red' },
  {
    key: 'dependency_issues',
    label: 'Issues for red dependency updates and alerts',
  },
  { key: 'proposals', label: 'Proposals from reports' },
  { key: 'observe_patterns', label: 'Observe patterns of disturbances' },
  { key: 'plan_issues', label: 'Planning sessions' },
  { key: 'refine_issues', label: 'Refine runs' },
  { key: 'refine_proposals', label: 'Refine proposals of project reviews' },
  { key: 'refine_on_label', label: 'Refine runs shortly after the label' },
] as const;

export type Switch = (typeof switches)[number]['key'];

export type RepositoryDraft = Record<Switch, boolean> & {
  base: string;
  user: string;
  acceptLabel: string;
  instanceSkip: boolean;
  skipLabels: string;
  planLabel: string;
  refineLabel: string;
  refineLimit: string;
  /** Separated by commas. */
  refineClears: string;
  reviewProposalsLimit: string;
  openItemsLimit: string;
  /** Minutes, set on the command line; empty is 60. */
  revertAfter: string;
  refineAt: string;
  releases: boolean;
  candidateWorkflow: string;
  releaseWorkflow: string;
  releaseCheck: string;
  releaseStart: string;
  test: boolean;
  testNeeds: string;
  /** Empty is no rhythm. */
  reviewEvery: string;
  reviewAt: string;
  reviewZone: string;
};

/** A repository that was just added: switched off, with nothing switched on. */
export const newRepository = (base: string, user: string): Repository => ({
  on: false,
  base,
  user,
  accept_label: null,
  skip_labels: null,
  close_issues: false,
  flaky_issues: false,
  red_base_issues: false,
  red_base_repairs: false,
  red_base_revert: false,
  dependency_issues: false,
  proposals: false,
  observe_patterns: false,
  plan_issues: false,
  plan_label: null,
  release: null,
});

export const repositoryDraft = (r: Repository): RepositoryDraft => ({
  base: r.base,
  user: r.user,
  acceptLabel: r.accept_label ?? '',
  instanceSkip: r.skip_labels === null,
  skipLabels: r.skip_labels?.join(', ') ?? '',
  close_issues: r.close_issues,
  delete_branches: r.delete_branches ?? true,
  flaky_issues: r.flaky_issues,
  red_base_issues: r.red_base_issues,
  red_base_repairs: r.red_base_repairs ?? false,
  red_base_revert: r.red_base_revert ?? false,
  revertAfter: r.red_base_revert_after?.toString() ?? '',
  dependency_issues: r.dependency_issues ?? false,
  proposals: r.proposals,
  observe_patterns: r.observe_patterns ?? false,
  plan_issues: r.plan_issues,
  planLabel: r.plan_label ?? '',
  refine_issues: r.refine_issues ?? false,
  refineLabel: r.refine_label ?? '',
  refineLimit: r.refine_limit?.toString() ?? '',
  refine_proposals: r.refine_proposals ?? false,
  reviewProposalsLimit: r.review_proposals_limit?.toString() ?? '',
  openItemsLimit: r.open_items_limit?.toString() ?? '',
  refineAt: r.refine_at ?? '',
  refine_on_label: r.refine_on_label ?? false,
  refineClears: r.refine_clears?.join(', ') ?? '',
  releases: r.release !== null,
  candidateWorkflow: r.release?.candidate_workflow ?? '',
  releaseWorkflow: r.release?.release_workflow ?? '',
  releaseCheck: r.release?.release_check ?? '',
  releaseStart: r.release?.release_start ?? '',
  test: r.release?.test !== false,
  testNeeds: r.release?.test_needs?.join(', ') ?? '',
  reviewEvery: r.rhythms?.[reviewKind]?.every_weeks?.toString() ?? '',
  reviewAt: r.rhythms?.[reviewKind]?.at ?? '',
  reviewZone: r.rhythms?.[reviewKind]?.time_zone ?? '',
});

const list = (text: string) =>
  text
    .split(',')
    .map((s) => s.trim())
    .filter(Boolean);

function draftValue(d: RepositoryDraft): Omit<Repository, 'on'> {
  const needs = list(d.testNeeds);
  return {
    base: d.base.trim(),
    user: d.user.trim(),
    accept_label: d.acceptLabel.trim() || null,
    skip_labels: d.instanceSkip ? null : list(d.skipLabels),
    close_issues: d.close_issues,
    delete_branches: d.delete_branches,
    flaky_issues: d.flaky_issues,
    red_base_issues: d.red_base_issues,
    red_base_repairs: d.red_base_repairs,
    red_base_revert: d.red_base_revert,
    red_base_revert_after:
      d.red_base_revert && d.revertAfter.trim() ? Number(d.revertAfter) : null,
    dependency_issues: d.dependency_issues,
    proposals: d.proposals,
    observe_patterns: d.observe_patterns,
    review_proposals_limit: d.reviewProposalsLimit.trim() ? Number(d.reviewProposalsLimit) : null,
    open_items_limit: d.openItemsLimit.trim() ? Number(d.openItemsLimit) : null,
    refine_proposals: d.refine_proposals,
    plan_issues: d.plan_issues,
    plan_label: d.planLabel.trim() || null,
    refine_issues: d.refine_issues,
    refine_label: d.refineLabel.trim() || null,
    refine_limit: d.refineLimit.trim() ? Number(d.refineLimit) : null,
    refine_at: d.refineAt.trim() || null,
    refine_on_label: d.refine_on_label,
    refine_clears: list(d.refineClears),
    release: d.releases
      ? {
          candidate_workflow: d.candidateWorkflow.trim(),
          release_workflow: d.releaseWorkflow.trim(),
          test: d.test,
          test_needs: needs.length ? needs : null,
          ...(d.releaseCheck.trim() ? { release_check: d.releaseCheck.trim() } : {}),
          ...(d.releaseStart ? { release_start: d.releaseStart } : {}),
        }
      : null,
    rhythms: d.reviewEvery.trim()
      ? {
          [reviewKind]: {
            every_weeks: Number(d.reviewEvery),
            at: d.reviewAt.trim(),
            time_zone: d.reviewZone.trim(),
          },
        }
      : null,
  };
}

/**
 * The keys a person changed from the value they began at. Only these are sent over what holds, so
 * that a change of someone else to another key stays.
 */
export function repositoryChanges(from: Repository, draft: RepositoryDraft): Partial<Repository> {
  const before = draftValue(repositoryDraft(from));
  return Object.fromEntries(
    Object.entries(draftValue(draft)).filter(
      ([key, value]) =>
        JSON.stringify(value) !== JSON.stringify(before[key as keyof typeof before]),
    ),
  );
}

/**
 * What a change leaves of what holds. A form knows the review rhythm alone, so the rhythms of the
 * other kinds stay as they are.
 */
export function withChanges(current: Repository, changes: Partial<Repository>): Repository {
  const next = { ...current, ...changes };
  if ('rhythms' in changes) {
    const rhythms = { ...current.rhythms, ...changes.rhythms };
    if (!changes.rhythms?.[reviewKind]) {
      delete rhythms[reviewKind];
    }
    next.rhythms = Object.keys(rhythms).length ? rhythms : null;
  }
  return next;
}

export function describeRepository(r: Repository | null): string[] {
  if (!r) {
    return ['Not added'];
  }
  const skip = r.skip_labels;
  const on = switchedOn(r);
  const ended = r.old_labels_ended;
  const lines = [
    r.on ? 'Switched on' : 'Switched off',
    `User ${r.user}`,
    `Base ${r.base}`,
    `Accept label ${r.accept_label === null ? 'of the instance' : inForce(r.accept_label, r.old_labels_ended)}`,
    `Skip labels ${skip === null ? 'of the instance' : skip.map((l) => inForce(l, ended)).join(', ') || 'none'}`,
    `Switched on for it: ${on.join(', ') || 'nothing'}`,
  ];
  if (r.plan_label !== null) {
    lines.push(`Plan label ${inForce(r.plan_label, r.old_labels_ended)}`);
  }
  if (r.refine_label != null) {
    lines.push(`Refine label ${r.refine_label}`);
  }
  if (r.refine_limit != null) {
    lines.push(`At most ${r.refine_limit} issues in a refine run`);
  }
  if (r.refine_clears?.length) {
    lines.push(`A refine release takes off ${r.refine_clears.join(', ')}`);
  }
  if (r.review_proposals_limit != null) {
    lines.push(`At most ${r.review_proposals_limit} open proposals of project reviews`);
  }
  if (r.open_items_limit != null) {
    lines.push(
      r.open_items_limit === 0
        ? 'No new item is started'
        : `No new item is started with ${r.open_items_limit} in work`,
    );
  }
  if (r.red_base_revert_after != null) {
    lines.push(`A merge is taken back ${r.red_base_revert_after} minutes after the base turned red`);
  }
  if (r.refine_at != null) {
    lines.push(`Refine runs start at ${r.refine_at}`);
  }
  if (r.old_labels_ended) {
    lines.push('The old label names agent:<action> no longer count');
  }
  const rhythm = r.rhythms?.[reviewKind];
  if (rhythm) {
    lines.push(
      `Project review every ${rhythm.every_weeks} weeks at ${rhythm.at} (${rhythm.time_zone})`,
    );
  }
  if (r.release) {
    const {
      candidate_workflow: candidate,
      release_workflow: release,
      test_needs: needs,
      release_check: check,
    } = r.release;
    lines.push(
      `Candidate workflow ${candidate || 'none'}, release workflow ${release || 'none'}`,
      r.release.test === false
        ? 'The candidate is not tried'
        : `The candidate is tried${needs?.length ? ` by a worker with ${needs.join(', ')}` : ''}`,
    );
    if (check) {
      lines.push(`After a release a session checks it by ${check}`);
    }
  }
  return lines;
}

/** When the next review is due, and why none starts. */
export function rhythmStatus(status: ReadRhythm | undefined): string[] {
  if (!status) {
    return [];
  }
  const lines = [`Next review due ${exact(Date.parse(status.next_due))}.`];
  if (status.reason) {
    lines.push(`None starts: ${status.reason}.`);
  }
  if (status.skipped) {
    lines.push(`The last one was skipped: ${status.skipped}.`);
  }
  return lines;
}

/** The keys of a repository that each form of its dialog saves together. */
export const sections = {
  branch: ['base', 'user'],
  labels: [
    'accept_label',
    'skip_labels',
    'plan_label',
    'refine_label',
    'refine_limit',
    'refine_clears',
    'refine_at',
    'review_proposals_limit',
    'open_items_limit',
  ],
  // Switching the revert off takes its minutes along.
  switched: [...switches.map((s) => s.key), 'red_base_revert_after'],
  release: ['release'],
  rhythm: ['rhythms'],
} as const satisfies Record<string, readonly (keyof Repository)[]>;

export type Section = keyof typeof sections;

/** What the person changed of one form. */
export function sectionChanges(
  section: Section,
  from: Repository,
  draft: RepositoryDraft,
): Partial<Repository> {
  const keys: readonly string[] = sections[section];
  return Object.fromEntries(
    Object.entries(repositoryChanges(from, draft)).filter(([key]) => keys.includes(key)),
  );
}

/** The fields of the release section, which the dispatcher names one by one. */
const releaseFields = ['candidate_workflow', 'release_workflow', 'release_check', 'test_needs'];
const rhythmFields = ['every_weeks', 'at', 'time_zone'];

/** The field of a form a refusal is shown at; none when that form does not have it. */
export function sectionField(section: Section, field: string): string {
  const fields: readonly string[] =
    section === 'release' ? releaseFields : section === 'rhythm' ? rhythmFields : sections[section];
  return fields.includes(field) ? field : '';
}

/** What is switched on for a repository. */
export function switchedOn(r: Repository): string[] {
  // The draft knows which switches are on also where the value leaves a key out.
  const draft = repositoryDraft(r);
  const on: string[] = switches.filter((s) => draft[s.key]).map((s) => s.label);
  return r.release ? [...on, 'Releases'] : on;
}

/** The labels of a repository that are not those of the instance. */
export function ownLabels(r: Repository): string[] {
  const own: string[] = [];
  if (r.accept_label !== null) {
    own.push(`Accept ${inForce(r.accept_label, r.old_labels_ended)}`);
  }
  if (r.skip_labels !== null) {
    own.push(
      `Skip ${r.skip_labels.map((l) => inForce(l, r.old_labels_ended)).join(', ') || 'none'}`,
    );
  }
  if (r.plan_label !== null) {
    own.push(`Plan ${inForce(r.plan_label, r.old_labels_ended)}`);
  }
  if (r.refine_label != null) {
    own.push(`Refine ${r.refine_label}`);
  }
  return own;
}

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

/** The field a refusal of the check of the dispatcher is about; none for the whole form. */
export function repositoryField(message: string): string {
  if (/there is no user/.test(message)) {
    return 'user';
  }
  const rhythm = /\.rhythms\.[a-z-]+\.(every_weeks|at|time_zone)(?=:)/.exec(message);
  if (rhythm) {
    return rhythm[1];
  }
  const key =
    /\b(candidate_workflow|release_workflow|release_check|test_needs|accept_label|skip_labels|plan_label|refine_label|refine_limit|refine_at|refine_clears|review_proposals_limit|open_items_limit|base|user)\b(?=:)/.exec(
      message,
    );
  return key ? key[1] : '';
}

/** Whether this is the name of a repository. */
export const validName = (repo: string) => /^[A-Za-z0-9_.-]+\/[A-Za-z0-9_.-]+$/.test(repo);

/** What goes and what stays when a repository is removed (docs/configuration.md). */
export const removal = (repo: string) => [
  `partition forgets the settings of ${repo}: base, user, labels, switches and release. It accepts no issue of it and starts no task.`,
  'What stays: the repository on GitHub with its issues and pull requests, the events, merged items and figures partition recorded, the grants of its users and the clones of the workers. It can be added again and starts switched off.',
];
