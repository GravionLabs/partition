/**
 * The rules of the time grid of the control room and of the activity by repository, without I/O: they turn the answer of
 * GET /v1/activity, the time and the zone of the browser into lines of columns of 15 minutes.
 */
import type { ReadActivity, ReadSpan } from '../data/read-activity';

/** How long a column is. */
export const columnMs = 15 * 60_000;

/** How long after it began a trouble shows on the strip of the control room (an assumption). */
export const freshFor = 4 * 3_600_000;

/** How far back the one line of a narrow window goes. */
const narrowColumns = (12 * 3_600_000) / columnMs;

export type Merge = ReadActivity['merges'][number];

/** A span of time of one line of the grid. */
export interface Column {
  from: number;
  to: number;
  /** The time of the column has not come yet. */
  future: boolean;
  merges: Merge[];
  idle: boolean;
  red: boolean;
  /** A handover or a waiting release. */
  person: boolean;
}

/** One line of columns, of a day or of the last hours. */
export interface Line {
  /** The midnight of the day, or the start of the last hours. */
  start: number;
  columns: Column[];
}

/** The lines of one repository. */
export interface RepoLines {
  repo: string;
  merged: number;
  lines: Line[];
}

export interface Grid {
  /** The trouble of these lines is shown for its first hours only. */
  lines: Line[];
  /** The repositories with a merge or a trouble in the lines, the most merges first. */
  repos: RepoLines[];
  /** The most merges of one column: the height of a full column. */
  most: number;
}

const midnight = (at: Date, add: number) =>
  new Date(at.getFullYear(), at.getMonth(), at.getDate() + add).getTime();

/** Yesterday and today of the browser, as the period of a request. */
export function activityPeriod(now: number): { since: string; until: string } {
  const at = new Date(now);
  return {
    since: new Date(midnight(at, -1)).toISOString(),
    until: new Date(midnight(at, 1)).toISOString(),
  };
}

/** The starts of the lines and of their columns. */
function times(now: number, narrow: boolean): { start: number; columns: number[] }[] {
  const every = (from: number, count: number) =>
    Array.from({ length: count }, (_, i) => from + i * columnMs);
  if (narrow) {
    // Every zone is a whole number of quarter hours from UTC.
    const last = Math.floor(now / columnMs) * columnMs;
    const start = last - (narrowColumns - 1) * columnMs;
    return [{ start, columns: every(start, narrowColumns) }];
  }
  const at = new Date(now);
  return [-1, 0].map((add) => {
    const start = midnight(at, add);
    // A day of 23 or 25 hours has fewer or more columns.
    return { start, columns: every(start, Math.round((midnight(at, add + 1) - start) / columnMs)) };
  });
}

interface Trouble {
  kind: ReadSpan['kind'];
  from: number;
  to: number;
}

const troubleOf = (s: ReadSpan): Trouble => ({
  kind: s.kind,
  from: Date.parse(s.from),
  to: s.to === null ? Infinity : Date.parse(s.to),
});

const overlaps = (s: { from: number; to: number }, from: number, to: number) =>
  s.from < to && s.to > from;

/** The lines of the given merges and troubles; `fresh` ends a trouble after its first hours. */
function lines(
  frame: { start: number; columns: number[] }[],
  now: number,
  merges: Merge[],
  troubles: Trouble[],
  fresh: boolean,
): Line[] {
  const merged = merges.map((m) => ({ at: Date.parse(m.time), m }));
  return frame.map(({ start, columns }) => ({
    start,
    columns: columns.map((from) => {
      const to = from + columnMs;
      const future = from > now;
      const has = (kind: (k: Trouble['kind']) => boolean, limit: number) =>
        !future &&
        troubles.some(
          (s) => kind(s.kind) && overlaps({ from: s.from, to: Math.min(s.to, s.from + limit) }, from, to),
        );
      const limit = fresh ? freshFor : Infinity;
      return {
        from,
        to,
        future,
        merges: merged.filter((x) => x.at >= from && x.at < to).map((x) => x.m),
        idle: has((k) => k === 'idle', Infinity),
        red: has((k) => k === 'base_red', limit),
        person: has((k) => k === 'handover' || k === 'release_waiting', limit),
      };
    }),
  }));
}

const mergesIn = (l: Line[]) =>
  l.reduce((sum, line) => sum + line.columns.reduce((n, c) => n + c.merges.length, 0), 0);

const troubled = (l: Line[]) => l.some((line) => line.columns.some((c) => c.red || c.person));

/** The part of an answer a repository filter leaves; an idle time is of the instance. */
export function ofRepo(activity: ReadActivity, repo: string): ReadActivity {
  if (!repo) {
    return activity;
  }
  return {
    ...activity,
    merges: activity.merges.filter((m) => m.repo === repo),
    spans: activity.spans.filter((s) => s.kind === 'idle' || s.repo === repo),
  };
}

/** The grid of an answer: `repo` is the filter, "" for every one; `narrow` gives one line. */
export function activityGrid(
  activity: ReadActivity,
  now: number,
  repo: string,
  narrow: boolean,
): Grid {
  const { merges, spans } = ofRepo(activity, repo);
  const frame = times(now, narrow);
  const troubles = spans.map(troubleOf);
  const all = lines(frame, now, merges, troubles, true);
  const names = new Set([...merges, ...spans].flatMap((x) => (x.repo ? [x.repo] : [])));
  const repos = [...names]
    .map((name) => {
      const own = lines(
        frame,
        now,
        merges.filter((m) => m.repo === name),
        spans.filter((s) => s.repo === name).map(troubleOf),
        false,
      );
      return { repo: name, merged: mergesIn(own), lines: own };
    })
    .filter((r) => r.merged > 0 || troubled(r.lines))
    .sort((a, b) => b.merged - a.merged || a.repo.localeCompare(b.repo));
  const most = Math.max(1, ...all.flatMap((l) => l.columns.map((c) => c.merges.length)));
  return { lines: all, repos, most };
}

/** What happened in a column: its merges, and every span that reaches into it, however old. */
export function happened(
  activity: ReadActivity,
  repo: string,
  column: Column,
): { merges: Merge[]; spans: ReadSpan[] } {
  return {
    merges: column.merges,
    spans: column.future
      ? []
      : ofRepo(activity, repo).spans.filter((s) => overlaps(troubleOf(s), column.from, column.to)),
  };
}
