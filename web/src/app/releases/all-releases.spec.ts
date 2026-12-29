import { convertToParamMap } from '@angular/router';
import type { ReadReportRelease } from '../data/read';
import { readTableChoice, releaseRows, sortParams } from './all-releases';

const release = (number: number, more: Partial<ReadReportRelease> = {}): ReadReportRelease => ({
  repo: 'acme/shop',
  number,
  step: 'released',
  requested_at: '2026-12-20T08:00:00Z',
  ended_at: `2026-12-2${number}T09:00:00Z`,
  duration_seconds: 3600,
  ...more,
});

const choice = (query: Record<string, string> = {}) => readTableChoice(convertToParamMap(query));

const numbers = (releases: ReadReportRelease[], query: Record<string, string> = {}) =>
  releaseRows(releases, choice(query)).map((r) => r.number);

describe('the address of all releases', () => {
  it('is of 90 days and newest ended first without anything in it', () => {
    expect(choice()).toEqual({
      days: 90,
      repo: '',
      step: '',
      sort: { field: 'ended', dir: 'desc' },
    });
  });

  it('has period, repository, outcome and order', () => {
    expect(
      choice({
        days: '30',
        repo: 'acme/shop',
        outcome: 'failed',
        sort: 'duration',
        dir: 'desc',
      }),
    ).toEqual({
      days: 30,
      repo: 'acme/shop',
      step: 'failed',
      sort: { field: 'duration', dir: 'desc' },
    });
  });

  it('takes the default for what it does not know', () => {
    expect(choice({ days: '14', outcome: 'lost', sort: 'colour', dir: 'desc' })).toEqual(choice());
  });

  it('names no default order', () => {
    expect(sortParams({ field: 'ended', dir: 'desc' })).toEqual({
      sort: null,
      dir: null,
    });
    expect(sortParams({ field: 'ended', dir: 'asc' })).toEqual({
      sort: 'ended',
      dir: null,
    });
    expect(sortParams({ field: 'repo', dir: 'desc' })).toEqual({
      sort: 'repo',
      dir: 'desc',
    });
  });
});

describe('the rows of all releases', () => {
  it('lists the newest ended release first, whatever the numbers', () => {
    const releases = [
      release(3, { ended_at: '2026-12-21T09:00:00Z' }),
      release(2, { ended_at: '2026-12-22T09:00:00Z' }),
      release(1, { ended_at: '2026-12-20T09:00:00Z' }),
    ];
    expect(numbers(releases)).toEqual([2, 3, 1]);
  });

  it('keeps those of the repository, in any case of its letters', () => {
    const releases = [release(1), release(2, { repo: 'acme/mobile' })];
    expect(numbers(releases, { repo: 'ACME/Mobile' })).toEqual([2]);
    expect(numbers(releases, { repo: 'acme/none' })).toEqual([]);
  });

  it('keeps those of the outcome', () => {
    const releases = [release(1, { step: 'failed' }), release(2), release(3, { step: 'empty' })];
    expect(numbers(releases, { outcome: 'failed' })).toEqual([1]);
    expect(numbers(releases, { outcome: 'empty' })).toEqual([3]);
    expect(numbers(releases, { outcome: 'stopped' })).toEqual([]);
  });

  it('orders durations and times by their value', () => {
    const releases = [
      release(1, {
        duration_seconds: 7200,
        requested_at: '2026-12-19T08:00:00Z',
      }),
      release(2, {
        duration_seconds: 90,
        requested_at: '2026-12-21T08:00:00Z',
      }),
      release(3, {
        duration_seconds: 600,
        requested_at: '2026-12-20T08:00:00Z',
      }),
    ];
    expect(numbers(releases, { sort: 'duration' })).toEqual([2, 3, 1]);
    expect(numbers(releases, { sort: 'started', dir: 'desc' })).toEqual([2, 3, 1]);
  });

  it('orders versions by their numbers, and those without one first', () => {
    const releases = [
      release(1, { version: 'v1.10.0' }),
      release(2, { version: 'v1.9.0' }),
      release(3),
    ];
    expect(numbers(releases, { sort: 'version' })).toEqual([3, 2, 1]);
  });

  it('puts the newest ended first among equal values', () => {
    expect(numbers([release(1), release(2)], { sort: 'repo' })).toEqual([2, 1]);
  });

  it('has no version and no link where the release has none', () => {
    const [row] = releaseRows([release(1)], choice());
    expect([row.version, row.url, row.outcome]).toEqual(['', '', 'Released']);
  });
});
