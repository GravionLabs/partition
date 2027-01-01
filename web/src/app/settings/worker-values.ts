/**
 * The settings of workers (docs/configuration.md, "Settings of the workers"): what the dispatcher
 * sends, what a person types, and both as text.
 */
import type { ReadWorker } from '../data/read';
import { slotCount } from './slots';
import { type TierField, tierLines, type Tiers } from './tier-values';

export interface Share {
  repo: string;
  slots: number;
}

export interface WorkerValues {
  slots?: number;
  shares?: Share[];
  lend?: boolean;
  lean_sessions?: boolean;
  time_limit?: string;
  grace?: string;
  remove_kept_after?: string;
  /** Changed in a form of its own (worker-tiers.ts). */
  tiers?: Tiers;
}

/** The keys with a text field. */
export type WorkerKey = Exclude<keyof WorkerValues, 'tiers'>;

export const workerKeys: { key: WorkerKey; label: string; help: string }[] = [
  {
    key: 'slots',
    label: 'Maximum of the slots',
    help: 'Sessions at once, at least 1',
  },
  {
    key: 'shares',
    label: 'Shares',
    help: 'One per line: owner/repo and its slots',
  },
  {
    key: 'lend',
    label: 'Lending',
    help: 'An idle share goes to another repository',
  },
  {
    key: 'lean_sessions',
    label: 'Lean sessions',
    help: 'Start sessions with fewer tools and skills',
  },
  { key: 'time_limit', label: 'Time limit', help: 'Of a session, such as 2h' },
  {
    key: 'grace',
    label: 'Grace time',
    help: 'For sessions when the worker stops, such as 5m',
  },
  {
    key: 'remove_kept_after',
    label: 'Remove safe worktrees after',
    help: 'Age of the last commit, such as 168h, or off',
  },
];

/** What holds without a value in the store (docs/worker.md, "Settings of the dispatcher"). */
const builtIn: Record<WorkerKey, string> = {
  slots: '1',
  shares: 'none',
  lend: 'on',
  lean_sessions: 'off',
  time_limit: '1h',
  grace: '10m',
  remove_kept_after: '168h',
};

/** Where that comes from. For one release a worker.yaml may still have the key. */
export const builtInSource = 'built in, unless worker.yaml still sets it';

/** The keys that are only in worker.yaml (ADR 0010). */
export const fileKeys = [
  'name',
  'tags',
  'repositories',
  'worktree_dir',
  'follow_version',
  'harnesses',
  'inherit',
  'session_logs',
  'session_logs_except',
  'dispatcher_fingerprint',
];

/** What the fields hold; `''` is not set. */
export type WorkerDraft = Record<WorkerKey, string>;

export function valueText(key: WorkerKey, values: WorkerValues): string {
  const value = values[key];
  if (value === undefined) {
    return '';
  }
  return key === 'shares'
    ? (value as Share[]).map((s) => `${s.repo} ${s.slots}`).join('\n')
    : String(value);
}

export const workerDraft = (values: WorkerValues | null | undefined): WorkerDraft =>
  Object.fromEntries(
    workerKeys.map(({ key }) => [key, valueText(key, values ?? {})]),
  ) as WorkerDraft;

/** The keys that are on or off. */
export const isSwitch = (key: string): key is 'lend' | 'lean_sessions' =>
  key === 'lend' || key === 'lean_sessions';

/** A value as a person reads it. */
export function readable(key: WorkerKey, values: WorkerValues): string {
  if (isSwitch(key)) {
    return values[key] ? 'on' : 'off';
  }
  if (key === 'shares') {
    return values.shares?.length
      ? values.shares.map((s) => `${s.repo} ${s.slots}`).join(', ')
      : 'none';
  }
  return valueText(key, values);
}

/**
 * Whether the worker applies what is set for a key, as far as the state tells; undefined without a
 * worker of the state. Of the slots it says the number, of the other keys only whether it has the
 * latest settings and what it refused.
 */
export function applies(
  worker: ReadWorker | undefined,
  key: keyof WorkerValues,
  value?: unknown,
): boolean | undefined {
  if (!worker) {
    return undefined;
  }
  if (!worker.follows_settings) {
    return false;
  }
  if (key === 'slots' && value !== undefined) {
    return value === worker.slots;
  }
  return worker.settings_current !== false && !worker.refused_settings?.some((r) => r.key === key);
}

/** The most refused models and efforts a worker names (internal/worker/tiersettings.go). */
const maxTierRefusals = 16;

/**
 * The same for the model or effort of one tier. The worker takes each on its own and starts the
 * reason of a refusal with harness and tier; a reason that names the model or the effort is about
 * that one only. Undefined also when the worker may have left a refusal out.
 */
export function appliesTier(
  worker: ReadWorker | undefined,
  harness: string,
  tier: string,
  field: TierField,
): boolean | undefined {
  if (!worker) {
    return undefined;
  }
  if (!worker.follows_settings || worker.settings_current === false) {
    return false;
  }
  const refused = worker.refused_settings?.filter((r) => r.key === 'tiers') ?? [];
  const other = field === 'model' ? / the effort$/ : /: the model is not | name the model$/;
  const start = `${harness}, tier ${tier}: `;
  if (refused.some((r) => r.reason.startsWith(start) && !other.test(r.reason))) {
    return false;
  }
  return refused.length < maxTierRefusals ? true : undefined;
}

/** A value that is set and where it comes from: in force only when the worker applies it. `''` for a
 * value that stands in its field. */
export function heldHint(value: string, origin: string, applied: boolean | undefined): string {
  const state = applied ? 'In force' : applied === false ? 'Set, but not in force' : 'Set';
  return value ? `${state}: ${value}, ${origin}` : `${state}, ${origin}`;
}

/**
 * What holds for a worker where neither it nor, as far as known, the defaults set a value; `value`
 * is the built-in one.
 */
export function unsetHint(worker: ReadWorker | undefined, value: string): string {
  if (worker && !worker.follows_settings) {
    return 'In force: what its worker.yaml says, from worker.yaml';
  }
  return worker?.settings_current === false
    ? `Not set: ${value} holds once the worker applies the latest settings, ${builtInSource}`
    : `In force: ${value}, ${builtInSource}`;
}

/** The same for a person who is not shown the defaults. */
export function hiddenDefaultHint(
  worker: ReadWorker | undefined,
  applied: boolean | undefined,
): string {
  if (worker && !worker.follows_settings) {
    return unsetHint(worker, '');
  }
  if (applied === false) {
    return 'Not set here, and the worker has not applied the default for all workers';
  }
  return worker && applied === undefined ? 'Not set here' : 'In force: the default for all workers';
}

/**
 * The same for the maximum of the slots, the one value the worker reports: the number it applies.
 * `hidden` is for a person who is not shown the defaults, so that the source may be either.
 */
export function unsetSlotsHint(worker: ReadWorker, hidden: boolean): string {
  const now = `In force: ${slotCount(worker.slots)}`;
  if (!worker.follows_settings) {
    return `${now}, from worker.yaml`;
  }
  if (worker.settings_current === false) {
    return `${now}, until the worker applies the latest settings`;
  }
  if (!applies(worker, 'slots')) {
    return `${now}, as before the value the worker refused`;
  }
  return hidden
    ? `${now}, from the defaults for all workers or ${builtInSource}`
    : `${now}, ${builtInSource}`;
}

/**
 * What holds for a key without a value of its own, for the worker `name` or, with `''`, for the
 * defaults. `defaults` is undefined for a person who is not shown them.
 */
export function inheritedOf(
  key: WorkerKey,
  name: string,
  defaults: WorkerValues | null | undefined,
): { value: string; source: string } {
  if (name && defaults === undefined) {
    return {
      value: 'the default for all workers, else the built-in one',
      source: 'not shown',
    };
  }
  if (name && defaults?.[key] !== undefined) {
    return {
      value: readable(key, defaults),
      source: 'defaults for all workers',
    };
  }
  return { value: builtIn[key], source: builtInSource };
}

/** The keys to set, and with `undefined` those to put back to the default. */
export type Changes = {
  [K in keyof WorkerValues]?: WorkerValues[K] | undefined;
};

/** What was typed as values, or what is wrong with it, by key. */
export function changesOf(
  typed: Partial<WorkerDraft>,
): { changes: Changes } | { errors: Record<string, string> } {
  const changes: Record<string, unknown> = {};
  const errors: Record<string, string> = {};
  for (const [key, raw] of Object.entries(typed)) {
    const text = raw.trim();
    if (!text) {
      changes[key] = undefined;
    } else if (key === 'slots') {
      if (/^\d{1,9}$/.test(text) && Number(text) >= 1) {
        changes[key] = Number(text);
      } else {
        errors[key] = 'Write a whole number of at least 1.';
      }
    } else if (key === 'shares') {
      const lines = text.split('\n').filter((line) => line.trim());
      const shares = lines.map((line) => /^\s*(\S+)\s+(\d{1,9})\s*$/.exec(line));
      if (shares.every((m) => m)) {
        changes[key] = shares.map((m) => ({
          repo: m![1],
          slots: Number(m![2]),
        }));
      } else {
        errors[key] = 'Write one share per line, such as acme/shop 2.';
      }
    } else {
      changes[key] = isSwitch(key) ? text === 'true' : text;
    }
  }
  return Object.keys(errors).length ? { errors } : { changes: changes as Changes };
}

/** `current` with the changes; `null` when nothing is left. */
export function changed(current: unknown, changes: Changes): WorkerValues | null {
  const next: Record<string, unknown> = { ...(current as WorkerValues | null) };
  for (const [key, value] of Object.entries(changes)) {
    if (value === undefined) {
      delete next[key];
    } else {
      next[key] = value;
    }
  }
  return Object.keys(next).length ? (next as WorkerValues) : null;
}

export function describeWorkerValues(value: WorkerValues | null): string[] {
  const set = workerKeys.filter(({ key }) => value?.[key] !== undefined);
  const lines = [
    ...set.map(({ key, label }) => `${label}: ${readable(key, value!)}`),
    ...tierLines(value?.tiers),
  ];
  return lines.length ? lines : ['Nothing set'];
}

export function refusedKey(message: string): string {
  return /^(slots|shares|lend|lean_sessions|time_limit|grace|remove_kept_after|tiers)\b/.exec(message)?.[1] ?? '';
}

/** A worker and the values of its own. */
export interface OwnValues {
  title: string;
  values: WorkerValues | null;
}

/** Who does not take a default, said beside it; `''` when every worker takes it. */
export function ownLine(workers: OwnValues[], own: (values: WorkerValues) => unknown): string {
  const names = workers.filter((w) => w.values && own(w.values) !== undefined).map((w) => w.title);
  return names.length ? `With a value of their own: ${names.join(', ')}` : '';
}

/** What follows from a change, said before the person confirms. */
export function workerNotes(
  current: unknown,
  next: unknown,
  /** Given for a change of the defaults: every worker. */
  workers?: OwnValues[],
): string[] {
  const before = (current ?? {}) as WorkerValues;
  const after = (next ?? {}) as WorkerValues;
  const differing = workerKeys.filter(
    ({ key }) => JSON.stringify(before[key]) !== JSON.stringify(after[key]),
  );
  const notes: string[] = [];
  if (workers && JSON.stringify(before.tiers) !== JSON.stringify(after.tiers)) {
    notes.push(
      'Models: the change holds for each worker without a value of its own for the same tier.',
    );
  }
  if (workers) {
    for (const { key, label } of differing) {
      const names = workers.filter((w) => w.values?.[key] === undefined).map((w) => w.title);
      notes.push(
        names.length
          ? `${label}: the change holds for ${names.join(', ')}.`
          : `${label}: no worker takes the default now; each has a value of its own.`,
      );
    }
  }
  return notes;
}
