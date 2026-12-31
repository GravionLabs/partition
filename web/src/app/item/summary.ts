import type { ReadEvent } from '../data/read';
import type { Entry, Session } from './timeline';

/** The figures of one item in total. */
export interface Summary {
  /** The sum of the known costs, so a lower bound; absent when none is known. */
  costUsd?: number;
  sessionsWithCost: number;
  /** The sessions that ended: a running one has no cost yet. */
  sessionsEnded: number;
  /** The time a session ran, while partition had the item. */
  workedMs: number;
  /**
   * The time from an acceptance to the first session after it, while partition had the item: the
   * wait time of the glossary, of every acceptance that started the item anew.
   */
  waitMs: number;
  /** The rest of the time partition had the item: without a session, after the first one. */
  laterWaitsMs: number;
  sessions: number;
  /** In the order in which the roles came first. */
  roles: { role: string; sessions: number }[];
  /** The reviews that ended with a verdict. */
  reviewRounds: number;
}

type Span = [from: number, to: number];

/**
 * The times partition had the item: from its acceptance to its merge, handover
 * or end, and again from when it got it back. The last one lasts until `now`.
 * `starts` are the acceptances its time counts from: the first, and each one after
 * it was withdrawn or closed, or its merge was taken back.
 * As the report counts it (internal/report, buildItem).
 */
function held(events: ReadEvent[], now: number): { spans: Span[]; starts: number[] } {
  const spans: Span[] = [];
  const starts: number[] = [];
  let since: number | undefined;
  let step = 'new';
  let accepted = false;
  let reverted = false;
  let withdrawn = false;
  const stop = (at: number) => {
    if (since !== undefined) {
      // The clock of the page may lag behind the newest event.
      spans.push([since, Math.max(since, at)]);
      since = undefined;
    }
  };
  const merged = (at: number) => {
    stop(at);
    step = 'merged';
  };
  for (const event of [...events].sort((a, b) => a.position - b.position)) {
    const at = Date.parse(event.time);
    switch (event.type) {
      case 'item.reverted':
        stop(at);
        step = 'new';
        reverted = true;
        break;
      case 'item.withdrawn':
      case 'item.closed':
        withdrawn ||= step !== 'merged';
        break;
      case 'item.accepted':
        if (withdrawn && step !== 'merged') {
          stop(at);
          accepted = false;
        }
        if (reverted) {
          accepted = false;
        }
        withdrawn = reverted = false;
        if (!accepted) {
          accepted = true;
          since = at;
          starts.push(at);
        }
        break;
      case 'item.step_changed': {
        const { from, to } = event.data;
        // A merge by hand may be followed by a step change of its own.
        if (step === 'merged' && (from !== 'closed' || to === 'merged')) {
          break;
        }
        if (to === 'merged') {
          merged(at);
          break;
        }
        if (to === 'handover' || to === 'closed' || to === 'done') {
          stop(at);
        } else {
          since ??= at;
        }
        step = String(to);
        break;
      }
      case 'pull_request.merged':
        if (step === 'handover' || step === 'closed') {
          merged(at);
        }
    }
  }
  stop(now);
  return { spans, starts };
}

/** The part of the spans that lies in one of the others. */
function within(spans: Span[], others: Span[]): Span[] {
  return spans.flatMap(([from, to]) =>
    others.map(([a, b]): Span => {
      const start = Math.max(from, a);
      return [start, Math.max(start, Math.min(to, b))];
    }),
  );
}

/** The time the spans cover, without counting twice what two of them share. */
function union(spans: Span[]): number {
  let total = 0;
  let end = -Infinity;
  for (const [from, to] of [...spans].sort((a, b) => a[0] - b[0])) {
    if (to > end) {
      total += to - Math.max(from, end);
      end = to;
    }
  }
  return total;
}

/** The figures of an item from its events and the sessions of its timeline. */
export function summary(events: ReadEvent[], entries: Entry[], now: number): Summary {
  const sessions = entries
    .filter((e): e is Session => e.kind === 'session')
    .sort((a, b) => a.position - b.position);
  const ended = sessions.filter((s) => s.outcome !== 'running');
  const costs = ended.flatMap((s) => s.costUsd ?? []);
  const { spans: open, starts } = held(events, now);
  const worked = sessions.map((s): Span => [Date.parse(s.time), s.endedAt ?? now]);
  // Until the first session after each acceptance; without one yet, or before the next, until then.
  const first = starts.map((from, i): Span => {
    const next = starts[i + 1] ?? Infinity;
    const session = worked.map(([start]) => start).filter((start) => start >= from && start < next);
    return [from, Math.min(next, ...session)];
  });
  const workedMs = union(within(worked, open));
  // Without a session of an earlier acceptance that still ran.
  const waitMs = union(within([...worked, ...first], open)) - workedMs;
  const roles = new Map<string, number>();
  for (const { role } of sessions) {
    const name = role || 'session';
    roles.set(name, (roles.get(name) ?? 0) + 1);
  }
  return {
    costUsd: costs.length ? costs.reduce((a, b) => a + b, 0) : undefined,
    sessionsWithCost: costs.length,
    sessionsEnded: ended.length,
    workedMs,
    waitMs,
    laterWaitsMs: Math.max(0, union(open) - workedMs - waitMs),
    sessions: sessions.length,
    roles: [...roles].map(([role, n]) => ({ role, sessions: n })),
    reviewRounds: sessions.filter((s) => s.role === 'review' && s.outcome === 'succeeded').length,
  };
}
