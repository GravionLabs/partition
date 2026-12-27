/** The rules of the pages of the limits: what a key holds, and what a change of them sends. */
import type { ReadLimitKey } from '../data/read-limits';
import type { FieldErrors } from './values';

export type LimitsValue = Record<string, unknown> | null;

/** What the person typed, by key; a key they did not touch is not in it. */
export type Edits = Record<string, string>;

/** What an amount field holds after something that is no amount with a point. */
export const notAnAmount = 'not as written';

const role = (key: string): string | null => /^roles\.(.+)\.tier$/.exec(key)?.[1] ?? null;

type Roles = Record<string, { tier?: string }>;

/** The text of a set key; undefined for one that is not set. A list has a line per entry. */
export function setText(value: LimitsValue, key: string): string | undefined {
  const of = role(key);
  const raw = of === null ? value?.[key] : (value?.['roles'] as Roles | undefined)?.[of]?.tier;
  if (raw === undefined || raw === null) {
    return undefined;
  }
  return Array.isArray(raw) ? raw.join('\n') : String(raw);
}

/** The text of the value in force: the set one, else the default. */
export const inForce = (value: LimitsValue, key: ReadLimitKey): string =>
  setText(value, key.key) ?? key.default;

/** Whether what was typed differs from what the field held: the set value, or nothing. */
export const isDirty = (value: LimitsValue, keys: ReadLimitKey[], edits: Edits): boolean =>
  keys.some((k) => k.key in edits && edits[k.key].trim() !== (setText(value, k.key) ?? ''));

function put(value: Record<string, unknown>, key: string, next: unknown): void {
  const of = role(key);
  if (of === null) {
    if (next === undefined) {
      delete value[key];
    } else {
      value[key] = next;
    }
    return;
  }
  const roles = { ...(value['roles'] as Roles | undefined) };
  if (next === undefined) {
    delete roles[of];
  } else {
    roles[of] = { tier: next as string };
  }
  if (Object.keys(roles).length) {
    value['roles'] = roles;
  } else {
    delete value['roles'];
  }
}

const whole = (text: string, max: number) =>
  /^\d+$/.test(text) && Number(text) >= 1 && Number(text) <= max;

/** What the field says about a text that is not of its kind, and the JSON value of a good one. */
function parse(key: ReadLimitKey, text: string): { value: unknown } | { error: string } {
  switch (key.kind) {
    case 'number': {
      const max = key.max ?? Number.MAX_SAFE_INTEGER;
      return whole(text, max)
        ? { value: Number(text) }
        : { error: `Give a whole number from 1 to ${max}.` };
    }
    case 'amount':
      return /^\d*\.?\d+$|^\d+\.$/.test(text) && Number(text) > 0
        ? { value: Number(text) }
        : { error: 'Give a positive amount with a point, such as 12.50.' };
    case 'time':
      return /^([01]\d|2[0-3]):[0-5]\d$/.test(text)
        ? { value: text }
        : { error: 'Give a time of day, HH:MM.' };
    case 'list':
      return {
        value: text
          .split('\n')
          .map((line) => line.trim())
          .filter(Boolean),
      };
    default:
      return { value: text };
  }
}

/** The value without these keys, which then have their defaults; null when no key is left. */
export function without(value: LimitsValue, ...keys: string[]): LimitsValue {
  const next = structuredClone(value ?? {});
  keys.forEach((key) => put(next, key, undefined));
  return Object.keys(next).length ? next : null;
}

/**
 * The value to send: the stored one with what was typed. An emptied field takes its key out, so
 * that the default holds; a key that was not changed stays as it is.
 */
export function changed(
  value: LimitsValue,
  keys: ReadLimitKey[],
  edits: Edits,
): { value: LimitsValue } | { errors: FieldErrors } {
  const next = structuredClone(value ?? {});
  const errors: FieldErrors = {};
  for (const key of keys) {
    const text = edits[key.key]?.trim();
    if (text === undefined || text === (setText(value, key.key) ?? '')) {
      continue;
    }
    if (!text) {
      put(next, key.key, undefined);
      continue;
    }
    const parsed = parse(key, text);
    if ('error' in parsed) {
      errors[key.key] = parsed.error;
    } else {
      put(next, key.key, parsed.value);
    }
  }
  // The dispatcher refuses a time without a zone; say so at the empty field.
  if (next['at'] !== undefined && next['time_zone'] === undefined) {
    errors['time_zone'] = 'A time of the backup needs a time zone.';
  }
  if (Object.keys(errors).length) {
    return { errors };
  }
  return { value: Object.keys(next).length ? next : null };
}

/** The key a message of the dispatcher is about, such as `flows.standard.budget: …`. */
export const refusedKey = (keys: ReadLimitKey[], message: string): string =>
  keys.find((k) => message.includes(`.${k.key}:`) || message.includes(`.${k.key}[`))?.key ?? '';

const labels: Record<string, string> = {
  budget: 'Sessions per item',
  conflict_budget: 'Sessions that solve conflicts',
  checks_timeout_minutes: 'Wait for the checks, in minutes',
  base_timeout_minutes: 'Wait for a red base, in minutes',
  repeat_review: 'Review after a fix',
  reproduction: 'Reproduction of a fault',
  pictures: 'Paths that need pictures',
  tier: 'Tier',
  run_cost_usd: 'Cost of one task in USD',
  week_cost_usd: 'Cost of 7 days in USD',
  max_cost_usd: 'Most a session may spend, in USD',
  time_limit_seconds: 'Longest a session may run, in seconds',
  at: 'Time of the backup',
  time_zone: 'Time zone of that time',
  warn_after: 'Warn when the last backup is older than',
};

/** The name of a key for a person; `setting` is that of the subject, since a task has no items. */
export function labelOf(key: string, setting = ''): string {
  if (key === 'budget' && setting.startsWith('task:')) {
    return 'Sessions per task';
  }
  const of = role(key);
  return of === null ? (labels[key] ?? key) : `Tier of ${of}`;
}

export interface LimitGroup {
  title: string;
  keys: ReadLimitKey[];
}

const flowGroups: [string, (key: string) => boolean][] = [
  ['Tries', (key) => key === 'budget' || key === 'conflict_budget'],
  ['Waiting', (key) => key.endsWith('_timeout_minutes')],
  ['Sessions', () => true],
];

/** The groups of the limits of a policy; those of a task and the backup have one without a title. */
export function groupsOf(name: string, keys: ReadLimitKey[]): LimitGroup[] {
  if (!name.startsWith('flow:')) {
    return [{ title: '', keys }];
  }
  let left = keys;
  return flowGroups.map(([title, has]) => {
    const here = left.filter((k) => has(k.key));
    left = left.filter((k) => !has(k.key));
    return { title, keys: here };
  });
}

/** The lines the confirm dialog shows for a value of a limit setting. */
export function describeLimits(value: unknown): string[] {
  const set = (value ?? {}) as Record<string, unknown>;
  const lines = Object.entries(set).flatMap(([key, v]) =>
    key === 'roles'
      ? Object.entries(v as Roles).map(([of, r]) => `${labelOf(`roles.${of}.tier`)}: ${r.tier}`)
      : [`${labelOf(key)}: ${Array.isArray(v) ? v.join(', ') : v}`],
  );
  return lines.length ? lines : ['Every value has its default'];
}
