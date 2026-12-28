/** The values of the settings: what the dispatcher sends, what a person types, and both as text. */
import { describeLimits } from './limits';
import { dollars, number } from '../room/format';
import type { ReadSetting } from '../data/read';
import { describeLabels } from './labels';
import { describeRepository, type Repository } from './repository';
import { describeWorkerValues, type WorkerValues } from './worker-values';

export interface CostLimit {
  usd: number;
  time_zone: string;
}

export interface ScheduleEntry {
  days: string[];
  from: string;
  to: string;
  slots: number;
}

export interface Schedule {
  time_zone: string;
  schedule: ScheduleEntry[];
}

export const days = ['mon', 'tue', 'wed', 'thu', 'fri', 'sat', 'sun'];

export interface CostDraft {
  usd: string;
  timeZone: string;
}

export interface EntryDraft {
  days: string[];
  from: string;
  to: string;
  slots: string;
}

export interface ScheduleDraft {
  timeZone: string;
  entries: EntryDraft[];
}

/** What a field says when the dispatcher or the page refuses it, by the name of the field. */
export type FieldErrors = Record<string, string>;

export const costDraft = (value: CostLimit | null, timeZone: string): CostDraft => ({
  usd: value ? String(value.usd) : '',
  timeZone: value?.time_zone ?? timeZone,
});

export const emptyEntry = (): EntryDraft => ({
  days: [],
  from: '',
  to: '',
  slots: '',
});

export const scheduleDraft = (value: Schedule | null, timeZone: string): ScheduleDraft => ({
  timeZone: value?.time_zone ?? timeZone,
  entries: value
    ? value.schedule.map((e) => ({
        ...e,
        days: [...e.days],
        slots: String(e.slots),
      }))
    : [],
});

/**
 * The value a draft stands for. Only a number written in one way is taken: a comma or an exponent
 * is not guessed at, so that no other limit is set than the one meant.
 */
export function costValue(draft: CostDraft): { value: CostLimit } | { errors: FieldErrors } {
  const text = draft.usd.trim();
  const usd = Number(text);
  if (!/^\d+(\.\d+)?$/.test(text) || !Number.isFinite(usd)) {
    return {
      errors: {
        usd: 'Write an amount such as 12.50, with a point and without a comma.',
      },
    };
  }
  return { value: { usd, time_zone: draft.timeZone.trim() } };
}

export function scheduleValue(draft: ScheduleDraft): { value: Schedule } | { errors: FieldErrors } {
  const errors: FieldErrors = {};
  const schedule = draft.entries.map((entry, i) => {
    const slots = entry.slots.trim();
    if (!/^\d{1,6}$/.test(slots)) {
      errors[`${i}.slots`] = 'Write a whole number; 0 is no session.';
    }
    return {
      days: days.filter((day) => entry.days.includes(day)),
      from: entry.from.trim(),
      to: entry.to.trim(),
      slots: Number(slots),
    };
  });
  return Object.keys(errors).length
    ? { errors }
    : { value: { time_zone: draft.timeZone.trim(), schedule } };
}

/** The field a refusal of the check of the dispatcher is about; none for the whole form. */
export function refusedField(message: string): string {
  const entry = /schedule\[(\d+)\](?:\.(from|to|days|slots))?/.exec(message);
  if (entry) {
    return `${entry[1]}.${entry[2] ?? 'entry'}`;
  }
  const key = /^(?:daily_cost_limit\.)?(usd|time_zone)\b/.exec(message);
  return key ? (key[1] === 'time_zone' ? 'timeZone' : 'usd') : '';
}

/** A value of a setting as lines of text. */
export function describe(name: ReadSetting['name'], value: unknown): string[] {
  if (name === 'backup' || name.startsWith('flow:') || name.startsWith('task:')) {
    return describeLimits(value);
  }
  if (name === 'repository') {
    return describeRepository(value as Repository | null);
  }
  if (name === 'worker' || name === 'worker_defaults') {
    return describeWorkerValues(value as WorkerValues | null);
  }
  if (name === 'accept_label' || name === 'skip_labels') {
    return describeLabels(name, value);
  }
  if (name === 'daily_cost_limit') {
    const limit = value as CostLimit | null;
    return limit ? [`${dollars(limit.usd)} a day`, `Time zone ${limit.time_zone}`] : ['No limit'];
  }
  const schedule = value as Schedule | null;
  if (!schedule) {
    return ['No schedule: the maximum of the worker counts'];
  }
  return [
    ...schedule.schedule.map(
      (e) =>
        `${e.days.join(', ')} ${e.from}–${e.to}: ${number(e.slots)} ${e.slots === 1 ? 'slot' : 'slots'}`,
    ),
    `Time zone ${schedule.time_zone}`,
  ];
}
