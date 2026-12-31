import type { ReadActivity, ReadSpan } from '../data/read-activity';
import { activityGrid, activityPeriod, happened, ofRepo } from './activity';

const hour = 3_600_000;
const at = (time: string) => Date.parse(time);
const now = at('2026-12-22T10:00:00Z');

const answer = (more: Partial<ReadActivity> = {}): ReadActivity => ({
  version: 1,
  since: '',
  until: '',
  read_at: '',
  merges: [],
  spans: [],
  ...more,
});
const merge = (time: string, repo = 'acme/shop', number = 1) => ({
  time,
  repo,
  number,
  title: 'T',
});
const span = (
  kind: ReadSpan['kind'],
  from: string,
  to: string | null,
  repo = 'acme/shop',
): ReadSpan => ({ kind, from, to, ...(kind !== 'idle' && { repo }) });

/** The times of day, in UTC, of the columns of today that are `of`. */
const today = (activity: ReadActivity, of: 'idle' | 'red' | 'person' | 'future') =>
  activityGrid(activity, now, '', false)
    .lines[1].columns.filter((c) => c[of])
    .map((c) => new Date(c.from).toISOString().slice(11, 16));

describe('activity', () => {
  beforeEach(() => vi.stubEnv('TZ', 'UTC'));
  afterEach(() => vi.unstubAllEnvs());

  it('asks for yesterday and today of the browser', () => {
    vi.stubEnv('TZ', 'Europe/Berlin');
    expect(activityPeriod(at('2026-12-22T23:30:00Z'))).toEqual({
      since: '2026-12-21T23:00:00.000Z',
      until: '2026-12-23T23:00:00.000Z',
    });
  });

  it.each([
    ['of 23 hours', '2027-03-28T12:00:00Z', 92, '2027-03-27T23:00:00.000Z'],
    ['of 25 hours', '2026-10-25T12:00:00Z', 100, '2026-10-24T22:00:00.000Z'],
  ])('has the columns of a day %s', (_, time, columns, midnight) => {
    vi.stubEnv('TZ', 'Europe/Berlin');
    const [yesterday, day] = activityGrid(answer(), at(time), '', false).lines;
    expect(yesterday.columns.length).toBe(96);
    expect(day.columns.length).toBe(columns);
    expect(new Date(day.start).toISOString()).toBe(midnight);
    expect(day.columns.at(-1)!.to - day.start).toBe((columns / 4) * hour);
  });

  it('counts the merges of a quarter hour, and all columns share the highest count', () => {
    const grid = activityGrid(
      answer({
        merges: [
          merge('2026-12-21T08:00:00Z'),
          merge('2026-12-21T08:14:59Z', 'acme/shop', 2),
          merge('2026-12-21T08:15:00Z', 'acme/shop', 3),
        ],
      }),
      now,
      '',
      false,
    );
    const counts = grid.lines[0].columns.slice(31, 35).map((c) => c.merges.length);
    expect(counts).toEqual([0, 2, 1, 0]);
    expect(grid.most).toBe(2);
  });

  it('leaves the time to come empty, also of what still lasts', () => {
    const lasting = answer({
      spans: [span('idle', '2026-12-22T09:30:00Z', null)],
    });
    // The column that has begun at 10:00 is not to come.
    expect(today(lasting, 'idle')).toEqual(['09:30', '09:45', '10:00']);
    expect(today(lasting, 'future')[0]).toBe('10:15');
    expect(today(lasting, 'future').length).toBe(55);
  });

  it('shows a trouble for its first 4 hours only, and unfolded for all of it', () => {
    const activity = answer({
      spans: [
        span('base_red', '2026-12-22T01:00:00Z', null),
        span('handover', '2026-12-21T22:00:00Z', null),
        span('release_waiting', '2026-12-22T08:00:00Z', '2026-12-22T08:15:00Z'),
      ],
    });
    const red = today(activity, 'red');
    expect([red[0], red.at(-1), red.length]).toEqual(['01:00', '04:45', 16]);
    const person = today(activity, 'person');
    // The handover of yesterday ends at 02:00; the release is its own trouble.
    expect(person).toEqual(['00:00', '00:15', '00:30', '00:45', '01:00', '01:15', '01:30', '01:45', '08:00']);
    const [repo] = activityGrid(activity, now, '', false).repos;
    expect(repo.lines[1].columns.filter((c) => c.red).length).toBe(37);
    expect(repo.lines[1].columns.filter((c) => c.person).length).toBe(41);
  });

  it('keeps red and a person apart where both apply', () => {
    const column = activityGrid(
      answer({
        spans: [
          span('base_red', '2026-12-22T01:00:00Z', null),
          span('handover', '2026-12-22T01:00:00Z', null),
        ],
      }),
      now,
      '',
      false,
    ).lines[1].columns[4];
    expect([column.red, column.person]).toEqual([true, true]);
  });

  it('orders the repositories by their merges and leaves out those with nothing', () => {
    const grid = activityGrid(
      answer({
        merges: [merge('2026-12-21T08:00:00Z', 'acme/app'), merge('2026-12-21T09:00:00Z'), merge('2026-12-22T09:00:00Z')],
        spans: [
          span('handover', '2026-12-22T08:00:00Z', null, 'acme/api'),
          // It ended before yesterday.
          span('base_red', '2026-12-10T00:00:00Z', '2026-12-11T00:00:00Z', 'acme/old'),
          span('idle', '2026-12-22T02:00:00Z', '2026-12-22T03:00:00Z'),
        ],
      }),
      now,
      '',
      false,
    );
    expect(grid.repos.map((r) => [r.repo, r.merged])).toEqual([
      ['acme/shop', 2],
      ['acme/app', 1],
      ['acme/api', 0],
    ]);
  });

  it('narrows to a repository and keeps the idle time', () => {
    const activity = answer({
      merges: [merge('2026-12-22T08:00:00Z'), merge('2026-12-22T08:00:00Z', 'acme/app')],
      spans: [
        span('base_red', '2026-12-22T08:00:00Z', null, 'acme/app'),
        span('idle', '2026-12-22T02:00:00Z', '2026-12-22T03:00:00Z'),
      ],
    });
    const left = ofRepo(activity, 'acme/shop');
    expect(left.merges.map((m) => m.repo)).toEqual(['acme/shop']);
    expect(left.spans.map((s) => s.kind)).toEqual(['idle']);
  });

  it('has the last 12 hours in one line for a narrow window', () => {
    const { lines } = activityGrid(answer(), at('2026-12-22T10:07:00Z'), '', true);
    expect(lines.length).toBe(1);
    expect(lines[0].columns.length).toBe(48);
    expect(new Date(lines[0].start).toISOString()).toBe('2026-12-21T22:15:00.000Z');
    expect(lines[0].columns.some((c) => c.future)).toBe(false);
  });

  it('says what happened in a column, however old a trouble is', () => {
    const activity = answer({
      merges: [merge('2026-12-22T09:01:00Z')],
      spans: [
        span('base_red', '2026-12-20T00:00:00Z', null),
        span('handover', '2026-12-22T09:15:00Z', null),
      ],
    });
    const column = activityGrid(activity, now, '', false).lines[1].columns[36];
    const found = happened(activity, '', column);
    expect(found.merges.map((m) => m.number)).toEqual([1]);
    expect(found.spans.map((s) => s.kind)).toEqual(['base_red']);
  });
});
