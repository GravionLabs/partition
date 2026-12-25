import type { HxFlowConnection, HxFlowNode, HxFlowState } from '@gravionlabs/helix-flow';
import type { ReadEvent, ReadFlowVersion } from '../data/read';
import { timeline, type Session } from './timeline';

export interface Diagram {
  nodes: HxFlowNode[];
  connections: HxFlowConnection[];
}

/** `from` of a transition that leads there from every step but that one and those that end. */
const anyStep = '*';

/** The ends in which an item did what it was for: what it did not go through was skipped. */
const succeeded = new Set(['merged', 'done', 'released']);

/** The steps a transition leads from: its own, or for `*` every one but its target and the ends. */
export function fromSteps(flow: ReadFlowVersion, from: string, to: string): string[] {
  return from === anyStep
    ? flow.steps.filter((s) => s.name !== to && s.kind !== 'end').map((s) => s.name)
    : [from];
}

const text = (value: unknown) => (typeof value === 'string' ? value : '');
const pair = (from: string, to: string) => JSON.stringify([from, to]);

/** What the events of an item say about its way through the steps. */
interface Way {
  /** How often the item came into a step. */
  visits: Map<string, number>;
  visited: Set<string>;
  /** The transitions the item took, also those into the step it was in. */
  taken: Map<string, { from: string; to: string }>;
  /** The steps whose last session, or merge, did not come through. */
  failed: Set<string>;
}

function way(current: string, events: ReadEvent[], stays: Set<string>): Way {
  const found: Way = { visits: new Map(), visited: new Set(), taken: new Map(), failed: new Set() };
  const take = (from: string, to: string) => found.taken.set(pair(from, to), { from, to });
  let sorted = [...events].sort((a, b) => a.position - b.position);
  // An item whose merge was taken back starts anew.
  const reverted = sorted.map((e) => e.type).lastIndexOf('item.reverted');
  sorted = sorted.slice(reverted + 1);

  let step = '';
  /** A session of the step gave a result, and the item stayed in it. */
  let answered = false;
  for (const event of sorted) {
    const data = event.data;
    if (event.type === 'item.step_changed') {
      const from = text(data['from']);
      step = text(data['to']);
      answered = false;
      found.visited.add(from).add(step);
      take(from, step);
      found.visits.set(step, (found.visits.get(step) ?? 0) + 1);
    } else if (event.type === 'job.leased') {
      // A further session after a result, in a step the flow can stay in.
      if (answered && stays.has(step)) {
        take(step, step);
      }
      answered = false;
    } else if (event.type === 'job.result') {
      answered = data['outcome'] === 'succeeded';
    } else if (event.type === 'item.merge_refused' || event.type === 'item.merge_failed') {
      found.failed.add('merge');
    } else if (
      event.type === 'item.merge_done' ||
      // A person who merges after a handover does not mend the merge that failed.
      (event.type === 'pull_request.merged' && step === 'merge')
    ) {
      found.failed.delete('merge');
    }
  }

  // The sessions by their step, the oldest first, so that the last one counts.
  const sessions = timeline(sorted)
    .filter((e): e is Session => e.kind === 'session' && !!e.step)
    .reverse();
  for (const session of sessions) {
    if (session.outcome === 'failed' || session.outcome === 'lost') {
      found.failed.add(session.step);
    } else {
      found.failed.delete(session.step);
    }
  }

  found.visited.add(current);
  found.visited.delete('');
  return found;
}

/**
 * The flow of an item with the way it took: the steps of the normal way of its
 * flow, and of the rest what the item met, or with `all` every step. Undefined
 * when the description does not know the step the item is in.
 */
export function diagram(
  flow: ReadFlowVersion,
  current: string,
  events: ReadEvent[],
  all = false,
): Diagram | undefined {
  const known = new Map(flow.steps.map((s) => [s.name, s]));
  if (!known.has(current)) {
    return undefined;
  }
  const normal = flow.transitions.filter((t) => !t.disturbance);
  const stays = new Set(flow.transitions.filter((t) => t.from === t.to).map((t) => t.from));
  const went = way(current, events, stays);

  const names = new Set([...normal.flatMap((t) => [t.from, t.to]), ...went.visited]);
  const shown = flow.steps.filter((s) => all || names.has(s.name));
  const ids = new Set(shown.map((s) => s.name));

  // An optional step was passed by when the item took another normal way from a step before it.
  const passed = new Set(
    [...went.taken.values()]
      .filter((t) => normal.some((n) => n.from === t.from && n.to === t.to))
      .flatMap((t) => normal.filter((n) => n.from === t.from && known.get(n.to)?.optional))
      .map((n) => n.to),
  );
  const ended = known.get(current)!.kind === 'end' && succeeded.has(current);

  const state = (name: string, kind: string): HxFlowState => {
    if (went.visited.has(name)) {
      if (name === 'failed') {
        return 'failed';
      }
      if (name === current) {
        return kind === 'end' ? 'done' : 'current';
      }
      return went.failed.has(name) ? 'failed' : 'done';
    }
    return passed.has(name) || (ended && kind !== 'end') ? 'skipped' : 'open';
  };

  const nodes = shown.map((s): HxFlowNode => {
    const times = went.visits.get(s.name) ?? 0;
    return {
      id: s.name,
      label: s.name,
      state: state(s.name, s.kind),
      note: times > 1 ? `${times} times` : undefined,
    };
  });

  const ways = new Map<string, HxFlowConnection>();
  const add = (from: string, to: string) => {
    if (ids.has(from) && ids.has(to) && !ways.has(pair(from, to))) {
      ways.set(pair(from, to), {
        from,
        to,
        state: went.taken.has(pair(from, to)) ? 'done' : 'open',
      });
    }
  };
  normal.forEach((t) => add(t.from, t.to));
  if (all) {
    for (const { from, to } of flow.transitions) {
      fromSteps(flow, from, to).forEach((f) => add(f, to));
    }
  }
  went.taken.forEach((t) => add(t.from, t.to));
  return { nodes, connections: [...ways.values()] };
}
