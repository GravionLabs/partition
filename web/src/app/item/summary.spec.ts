import { recorded } from '../../testing/item-events';
import type { ReadEvent } from '../data/read';
import { summary } from './summary';
import { timeline } from './timeline';

const at = (minute: number) => Date.parse('2026-12-22T10:00:00Z') + minute * 60_000;

function event(
  position: number,
  minute: number,
  type: string,
  data: Record<string, unknown> = {},
): ReadEvent {
  return {
    version: 1,
    position,
    time: new Date(at(minute)).toISOString(),
    type,
    item: { repo: 'acme/shop', number: 42 },
    data,
  };
}

const of = (events: ReadEvent[], now = at(60)) => summary(events, timeline(events), now);

const minutes = (events: ReadEvent[], now?: number) => {
  const { workedMs, waitedMs } = of(events, now);
  return [workedMs / 60_000, waitedMs / 60_000];
};

describe('summary', () => {
  it('sums cost, sessions per role, review rounds and times', () => {
    expect(of(recorded)).toEqual({
      costUsd: 1.234,
      sessionsWithCost: 1,
      sessionsEnded: 4,
      // 8 + 2 + 2 + 2 minutes of sessions, the rest of the hour waited.
      workedMs: 14 * 60_000,
      waitedMs: 46 * 60_000,
      sessions: 4,
      roles: [
        { role: 'implement', sessions: 1 },
        { role: 'review', sessions: 2 },
        { role: 'fix', sessions: 1 },
      ],
      reviewRounds: 1,
    });
  });

  it('leaves the cost unknown when no session names one, and keeps a known 0', () => {
    const leased = event(1, 0, 'job.leased', { job: 1, role: 'implement' });
    const result = (usage?: object) =>
      event(2, 1, 'job.result', { job: 1, outcome: 'succeeded', usage });

    expect(of([leased]).costUsd).toBeUndefined();
    expect(of([leased, result()]).costUsd).toBeUndefined();
    expect(of([leased, result({ cost_usd: null })]).costUsd).toBeUndefined();
    expect(of([leased, result({ cost_usd: 0 })])).toMatchObject({
      costUsd: 0,
      sessionsWithCost: 1,
    });
  });

  it('counts a running session until now', () => {
    const events = [
      event(1, 0, 'item.accepted'),
      event(2, 10, 'job.leased', { job: 1, role: 'implement' }),
    ];

    expect(minutes(events, at(15))).toEqual([5, 10]);
    expect(of(events).sessionsEnded).toBe(0);
  });

  it('ends a session whose job was dropped', () => {
    const events = [
      event(1, 0, 'item.accepted'),
      event(2, 0, 'job.leased', { job: 1, role: 'implement' }),
      event(3, 5, 'job.dropped', { job: 1, lease: 1 }),
    ];

    expect(minutes(events)).toEqual([5, 55]);
    expect(of(events).sessionsEnded).toBe(1);
    expect(timeline(events)).toMatchObject([
      { kind: 'session', outcome: 'cancelled' },
      { kind: 'note' },
    ]);
  });

  it('counts no time between a handover and the return, nor after a merge', () => {
    const events = [
      event(1, 0, 'item.accepted'),
      event(2, 10, 'item.step_changed', { from: 'implement', to: 'handover' }),
      event(3, 40, 'item.step_changed', { from: 'handover', to: 'implement' }),
      event(4, 45, 'item.step_changed', { from: 'merge', to: 'merged' }),
      event(5, 50, 'item.step_changed', { from: 'merged', to: 'closed' }),
    ];

    expect(minutes(events)).toEqual([0, 15]);
  });

  it('counts no time below zero when the clock lags behind the newest event', () => {
    const events = [
      event(1, 0, 'item.accepted'),
      event(2, 10, 'item.step_changed', { from: 'implement', to: 'handover' }),
      event(3, 30, 'item.step_changed', { from: 'handover', to: 'implement' }),
    ];

    expect(minutes(events, at(25))).toEqual([0, 10]);
  });

  it('ends at a merge by a person, and starts anew after a revert', () => {
    const events = [
      event(1, 0, 'item.accepted'),
      event(2, 10, 'item.step_changed', { from: 'implement', to: 'closed' }),
      event(3, 20, 'pull_request.merged'),
      event(4, 30, 'item.reverted'),
      event(5, 50, 'item.accepted'),
    ];

    expect(minutes(events)).toEqual([0, 20]);
  });

  it('counts time two sessions share once', () => {
    const events = [
      event(1, 0, 'item.accepted'),
      event(2, 0, 'job.leased', { job: 1, role: 'implement' }),
      event(3, 5, 'job.leased', { job: 2, role: 'review' }),
      event(4, 10, 'job.result', { job: 1, outcome: 'succeeded' }),
      event(5, 15, 'job.result', { job: 2, outcome: 'failed' }),
    ];

    expect(minutes(events)).toEqual([15, 45]);
    expect(of(events).reviewRounds).toBe(0);
  });
});
