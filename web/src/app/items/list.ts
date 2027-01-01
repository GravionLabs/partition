import type { ReadItem } from '../data/read';
import type { ReadItemFigure } from '../data/read-item-figures';
import { type Choice, type ConditionField, conditionFields, type SortField } from './choice';
import {
  condition,
  dayOf,
  durations,
  fits,
  kinds,
} from './filters';
import { found } from './search';

/** One item in the grid. A column sorts by the property of its name. */
export interface ItemEntry {
  key: string;
  repo: string;
  number: number;
  /** Empty without one. */
  title: string;
  user: string;
  step: string;
  /** Why nobody has to act on it, in words; empty for another item. */
  note: string;
  priority: 'high' | 'normal' | 'low';
  /** The priority as it sorts, high first. */
  level: number;
  raisedBy?: string;
  sessions: number;
  pull?: number;
  /** Whether the figures of the item are read; without them those below are null. */
  figures: boolean;
  /** Times in ms and durations in seconds, as they sort; null sorts last. */
  started: number | null;
  finished: number | null;
  wait: number | null;
  worked: number | null;
  later: number | null;
  rounds: number | null;
  cost: number | null;
  /** The sessions whose cost is not known. */
  unpriced: number;
}

const levels = { high: 0, normal: 1, low: 2 };

const notes: Record<string, string> = {
  withdrawn: 'Closed or taken back',
  repo_not_configured: 'Repository not configured',
  replay_run: 'Handed over in a replay run',
};

const time = (at: string | null | undefined) => (at ? Date.parse(at) : null);

export function entry(item: ReadItem, figure?: ReadItemFigure): ItemEntry {
  const priority = item.priority ?? 'normal';
  return {
    key: `${item.repo}#${item.number}`,
    repo: item.repo,
    number: item.number,
    title: item.title ?? '',
    user: item.user,
    step: item.step,
    note: item.inactive ? (notes[item.inactive] ?? item.inactive) : '',
    priority,
    level: levels[priority],
    raisedBy: item.raised_by,
    sessions: item.sessions_used,
    pull: item.pull,
    figures: !!figure,
    started: time(figure?.started_at),
    finished: time(figure?.finished_at),
    wait: figure?.wait_seconds ?? null,
    worked: figure?.worked_seconds ?? null,
    later: figure?.later_waits_seconds ?? null,
    rounds: figure?.review_rounds ?? null,
    cost: figure?.cost_usd ?? null,
    unpriced: figure?.sessions_without_cost ?? 0,
  };
}

/** The value of a column as its condition compares it; `null` where it is not known. */
function compared(e: ItemEntry, field: ConditionField): string | number | null {
  if (field === 'title') {
    return e.title;
  }
  if (field === 'pull') {
    return e.pull ?? null;
  }
  const value = e[field];
  if (value !== null && kinds[field] === 'date') {
    return dayOf(value);
  }
  return value !== null && durations.includes(field) ? value / 3600 : value;
}

/**
 * The entries that fit the repository, the search and the filters, by repository and the newest
 * number first; a sorted column keeps this order between equal values. `me` is the user of the
 * person, undefined while it is not known: then nothing is theirs. `shown` are the columns the
 * search reads.
 */
export function fitting(
  entries: ItemEntry[],
  repo: string,
  choice: Choice,
  me: string | undefined,
  shown: readonly SortField[],
): ItemEntry[] {
  const conditions = conditionFields.flatMap((field) => {
    const wanted = condition(field, choice.conditions[field]);
    return wanted ? [{ field, wanted }] : [];
  });
  return entries
    .filter(
      (e) =>
        (!repo || e.repo === repo) &&
        conditions.every(({ field, wanted }) =>
          fits(kinds[field], compared(e, field), wanted),
        ) &&
        (!choice.step || e.step === choice.step) &&
        (!choice.user || e.user === choice.user) &&
        (!choice.priority || e.priority === choice.priority) &&
        (!choice.mine || e.user === me) &&
        found(e, choice.q, shown),
    )
    .sort((a, b) => a.repo.localeCompare(b.repo) || b.number - a.number);
}
