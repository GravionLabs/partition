/**
 * The status of the dashboard: whether something is wrong now, why, and what runs. The rows are
 * those of "Needs you" (needs.ts), so that both pages agree on what needs a person.
 */

import type { ReadState, ReadTask } from '../data/read';
import type { Connection } from '../data/state.store';
import { number } from '../room/format';
import { needsYou } from '../room/needs';
import { spanWords } from '../room/time';
import { unreadableWords } from '../room/unreadable';
import { type Row, silent } from '../room/view';
import type { TargetCard } from './targets';

export type Judgment = 'disturbed' | 'attention' | 'well' | 'unknown';

/** The tag of each judgment, of the table in docs/STYLEGUIDE.md. */
export const judgments: Record<
  Judgment,
  { value: string; severity: 'danger' | 'warn' | 'success' | 'secondary'; icon: string }
> = {
  disturbed: { value: 'Disturbed', severity: 'danger', icon: 'pi pi-times-circle' },
  attention: { value: 'Needs attention', severity: 'warn', icon: 'pi pi-exclamation-triangle' },
  well: { value: 'Runs well', severity: 'success', icon: 'pi pi-check-circle' },
  unknown: { value: 'Unknown', severity: 'secondary', icon: 'pi pi-question-circle' },
};

/** The kinds of "Needs you" that disturb. Every other kind, also a new one, asks for attention. */
const disturbing = new Set(['Red base', 'Unreadable repository', 'Silent worker', 'Cost limit']);

/** How many of a kind there are, in words: for one, and for more. */
const counts: Record<string, [string, string]> = {
  Handover: ['1 handover', 'handovers'],
  Release: ['1 release waits for a person', 'releases wait for a person'],
  'Release pull request': [
    '1 release pull request waits for a person',
    'release pull requests wait for a person',
  ],
  'Red base': ['1 red base', 'red bases'],
  'Unreadable repository': ['1 unreadable repository', 'unreadable repositories'],
  'Failed task': ['1 failed task', 'failed tasks'],
  'Silent worker': ['1 silent worker', 'silent workers'],
  'Cost limit': ['The cost limit of the day is reached', 'cost limits are reached'],
  'Refused setting': ['1 worker refused settings', 'workers refused settings'],
};

export interface Reason {
  /** Tracks the line. */
  id: string;
  text: string;
  /** Where it leads: a page of the app, a place on GitHub, or the card of a target. */
  route?: string[];
  href?: string;
  target?: string;
  /** Leads to the control room, which keeps the repository filter. */
  room?: boolean;
}

export interface Now {
  running: number;
  waiting: number;
  /** Since when the oldest job waits. */
  since?: string;
  free: number;
}

export interface Status {
  judgment: Judgment;
  reasons: Reason[];
  /** What could not be read, each in a sentence of its own. */
  unread: string[];
  /** Null without a state. */
  now: Now | null;
}

export interface Source {
  state: ReadState | null;
  connection: Connection;
  /** The last read of the state failed. */
  stale: boolean;
  /** The repository filter, "" is every repository. */
  repo: string;
  /** The time of the dispatcher. */
  time: number;
  /** The targets of the report; null while it is not read. */
  targets: TargetCard[] | null;
  /** The last read of the report failed. */
  reportFailed: boolean;
}

/** Since when, after "how many": ", the oldest for 2 days". */
const waits = (since: string | undefined, time: number, several: boolean) =>
  since ? `${several ? ', the oldest' : ','} for ${spanWords(Date.parse(since), time)}` : '';

/** One line per kind with a row, the disturbances first. */
export function kindReasons(rows: Row[], time: number): Reason[] {
  const kinds = new Map<string, Row[]>();
  for (const row of rows) {
    const tag = row.tag!;
    kinds.set(tag, [...(kinds.get(tag) ?? []), row]);
  }
  const order = [...kinds].sort(
    ([a], [b]) => Number(disturbing.has(b)) - Number(disturbing.has(a)),
  );
  return order.map(([tag, found]) => {
    // The oldest comes first in "Needs you"; what has no time follows.
    const [first] = found;
    const several = found.length > 1;
    const [one, many] = counts[tag] ?? [`1 of the kind “${tag}”`, `of the kind “${tag}”`];
    const count = several ? `${number(found.length)} ${many}` : one;
    return {
      id: tag,
      text: `${count}${waits(first.since, time, several)}`,
      ...(several ? { room: true } : { route: first.route, href: first.href }),
    };
  });
}

/** What of the status could not be read, for the chosen repository. */
function unreadParts(source: Source): string[] {
  const { state, connection, stale, repo, targets, reportFailed } = source;
  const shown = (name: string) => !repo || name === repo;
  const unread: string[] = [];
  if (connection === 'lost') {
    unread.push('The connection to the dispatcher is lost.');
  } else if (stale) {
    unread.push('The state could not be read.');
  }
  if (!state) {
    unread.push('The state is not read yet.');
  }
  const repos = (state?.unread_repos ?? []).filter(shown);
  if (repos.length) {
    unread.push(`Not read yet: ${repos.join(', ')}.`);
  }
  // Those a person has to act on are rows of "Needs you"; the others are only not read.
  const failed = (state?.unreadable_repos ?? []).filter(
    (e) => shown(e.repo) && !unreadableWords(e).person,
  );
  if (failed.length) {
    unread.push(`Could not be read: ${[...new Set(failed.map((e) => e.repo))].join(', ')}.`);
  }
  if (reportFailed) {
    unread.push('The targets could not be read.');
  } else if (!targets) {
    unread.push('The targets are not read yet.');
  }
  return unread;
}

/** The sessions and jobs of the chosen repository, and the free slots of the instance. */
function nowOf(state: ReadState, repo: string, time: number): Now {
  const shown = (e: { repo: string }) => !repo || e.repo === repo;
  const tasks = (state.tasks ?? []).filter(shown);
  const task = (pick: 'lease' | 'waiting') => (t: ReadTask) => (t[pick] ? [t[pick]] : []);
  const waiting = [...state.waiting_jobs.filter(shown), ...tasks.flatMap(task('waiting'))];
  const oldest = waiting
    .map((j) => j!.since)
    .sort((a, b) => Date.parse(a) - Date.parse(b))[0];
  return {
    running: state.leases.filter(shown).length + tasks.flatMap(task('lease')).length,
    waiting: waiting.length,
    since: oldest,
    // A silent worker takes nothing, and a slot above the limit is not to be used.
    free: state.workers
      .filter((w) => !silent(w, time))
      .reduce((sum, w) => sum + Math.max(Math.min(w.slots, w.limit ?? w.slots) - w.used, 0), 0),
  };
}

/** A known reason counts before what could not be read. */
export function judgmentOf(rows: Row[], reasons: Reason[], unread: string[]): Judgment {
  if (rows.some((r) => disturbing.has(r.tag!))) {
    return 'disturbed';
  }
  if (reasons.length) {
    return 'attention';
  }
  return unread.length ? 'unknown' : 'well';
}

export function statusOf(source: Source): Status {
  const { state, time, targets } = source;
  // Without an item the control room has no filter and shows what needs a person in any repository.
  const repo = state?.items.length === 0 ? '' : source.repo;
  const rows = state ? needsYou(state, repo, time) : [];
  const reasons = kindReasons(rows, time);
  for (const card of targets ?? []) {
    if (card.result === 'Missed') {
      reasons.push({
        id: card.id,
        text: `Target missed: ${card.label} is ${card.value}; target: ${card.target.toLowerCase()}`,
        target: card.id,
      });
    }
  }
  const pauses = (state?.pauses ?? []).filter((p) => !p.repo);
  if (pauses.length) {
    const what = pauses.some((p) => !p.kind) ? 'The instance is paused' : 'New items are paused';
    const since = pauses.map((p) => p.since).sort((a, b) => Date.parse(a) - Date.parse(b))[0];
    reasons.push({ id: 'pause', text: `${what}${waits(since, time, false)}`, room: true });
  }
  if (state?.idle) {
    reasons.push({
      id: 'idle',
      text: `The instance is idle${waits(state.idle.since, time, false)}`,
      room: true,
    });
  }
  const unread = unreadParts(source);
  const judgment = judgmentOf(rows, reasons, unread);
  return { judgment, reasons, unread, now: state ? nowOf(state, source.repo, time) : null };
}

/** "Now: 2 sessions run, 3 jobs wait, the oldest for 5 minutes. Slots free: 1." */
export function nowWords({ running, waiting, since, free }: Now, time: number): string {
  const count = (n: number, one: string, many: string) => `${number(n)} ${n === 1 ? one : many}`;
  return (
    `${count(running, 'session runs', 'sessions run')}, ` +
    `${count(waiting, 'job waits', 'jobs wait')}${waits(since, time, waiting > 1)}, ` +
    `${count(free, 'slot is free', 'slots are free')}.`
  );
}
