/** Which releases the table of all releases shows, and in which order, from the address. */
import type { ParamMap } from '@angular/router';
import type { ReadReportRelease } from '../data/read';
import type { GridSort } from '../grid/grid-model';
import { outcome } from './releases';

/** The lengths of a period in days; without one in the address it is the longest. */
export const tablePeriods = [7, 30, 90] as const;
export const defaultPeriod = 90;

/** How a release can end, in the order the filter offers them. */
export const ends = ['released', 'stopped', 'failed', 'empty'] as const;

export const columnFields = [
  'repo',
  'number',
  'version',
  'outcome',
  'started',
  'ended',
  'duration',
] as const;

/** The order without one in the address: the newest ended release first. */
export const newestFirst: GridSort = { field: 'ended', dir: 'desc' };

/** What the address chooses. */
export interface TableChoice {
  days: (typeof tablePeriods)[number];
  /** `''` for every repository. */
  repo: string;
  /** How the release ended, `''` for every end. */
  step: string;
  sort: GridSort;
}

export function readTableChoice(query: ParamMap): TableChoice {
  const step = query.get('outcome') ?? '';
  const field = query.get('sort') ?? '';
  const known = (columnFields as readonly string[]).includes(field);
  return {
    days: tablePeriods.find((d) => String(d) === query.get('days')) ?? defaultPeriod,
    repo: query.get('repo') ?? '',
    step: (ends as readonly string[]).includes(step) ? step : '',
    sort: known ? { field, dir: query.get('dir') === 'desc' ? 'desc' : 'asc' } : newestFirst,
  };
}

/** The address of an order; the default one is named by none. */
export function sortParams({ field, dir }: GridSort) {
  const standard = field === newestFirst.field && dir === newestFirst.dir;
  return {
    sort: standard ? null : field,
    dir: standard || dir === 'asc' ? null : 'desc',
  };
}

export interface ReleaseRow {
  key: string;
  repo: string;
  number: number;
  /** `''` where none is known. */
  version: string;
  /** The end in words, by which the column sorts. */
  outcome: string;
  step: string;
  /** Milliseconds since 1970, as `ended`; `duration` is in seconds. */
  started: number;
  ended: number;
  duration: number;
  url: string;
}

/** Versions by the numbers in them: 1.9.0 before 1.10.0. */
export const compareVersions = (a: unknown, b: unknown) =>
  (a as string).localeCompare(b as string, 'en', { numeric: true });

function row(release: ReadReportRelease): ReleaseRow {
  return {
    key: `${release.repo}#${release.number}`,
    repo: release.repo,
    number: release.number,
    version: release.version ?? '',
    outcome: outcome(release.step).value,
    step: release.step,
    started: Date.parse(release.requested_at),
    ended: Date.parse(release.ended_at),
    duration: release.duration_seconds,
    url: release.url ?? '',
  };
}

/** The releases of the chosen repository. */
export function ofRepo(releases: ReadReportRelease[], repo: string): ReadReportRelease[] {
  const name = repo.toLowerCase();
  return releases.filter((r) => !name || r.repo.toLowerCase() === name);
}

/** The rows of the table: those that fit the choice, in its order, else the newest ended first. */
export function releaseRows(releases: ReadReportRelease[], choice: TableChoice): ReleaseRow[] {
  const { field, dir } = choice.sort;
  const key = field as keyof ReleaseRow;
  const compare =
    key === 'version'
      ? compareVersions
      : (a: unknown, b: unknown) =>
          typeof a === 'string' ? a.localeCompare(b as string) : (a as number) - (b as number);
  return ofRepo(releases, choice.repo)
    .filter((r) => !choice.step || r.step === choice.step)
    .map(row)
    .sort(
      (a, b) =>
        (dir === 'asc' ? 1 : -1) * compare(a[key], b[key]) ||
        b.ended - a.ended ||
        b.number - a.number,
    );
}
