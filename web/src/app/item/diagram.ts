import type { HxFlowConnection, HxFlowNode, HxFlowState } from '@gravionlabs/helix-flow';
import type { ReadEvent, ReadFlowVersion } from '../data/read';
import { kindOf } from '../flows/kinds';
import { timeline, type Session } from './timeline';

/**
 * A step of the diagram. Its note, which names it to a screen reader, says the passes and sessions
 * of a step the item was in, and of the step it is in whether a session runs.
 */
export interface StepNode extends HxFlowNode {
  /** How often the item was in the step; absent for one it was not in. */
  passes?: number;
  /** The passes and sessions alone, for the tooltip. */
  tip?: string;
  /** Of the step the item is in: absent where it waits for a person or is at an end. */
  work?: 'running' | 'waiting';
  /** When the session that runs began, in milliseconds. */
  since?: number;
}

export interface Diagram {
  nodes: StepNode[];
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
const counted = (count: number, one: string, many: string) => `${count} ${count === 1 ? one : many}`;

/** What the events of an item say about its way through the steps. */
interface Way {
  /** How often the item was in a step: each time it came into it, and where it began. */
  passes: Map<string, number>;
  /** How many sessions ran in a step, the running ones too. */
  sessions: Map<string, number>;
  visited: Set<string>;
  /** The transitions the item took, also those into the step it was in, and how often. */
  taken: Map<string, { from: string; to: string; times: number }>;
  /** The step the item last came from into a step, by that step. */
  cameFrom: Map<string, string>;
  /** The steps whose last session, or merge, did not come through. */
  failed: Set<string>;
  /** When the session that began in the current step and still runs did so, in milliseconds. */
  since?: number;
}

function way(current: string, events: ReadEvent[], stays: Set<string>): Way {
  const found: Way = {
    passes: new Map(),
    sessions: new Map(),
    visited: new Set(),
    taken: new Map(),
    cameFrom: new Map(),
    failed: new Set(),
  };
  const count = (of: Map<string, number>, name: string) => of.set(name, (of.get(name) ?? 0) + 1);
  const take = (from: string, to: string) => {
    const times = (found.taken.get(pair(from, to))?.times ?? 0) + 1;
    found.taken.set(pair(from, to), { from, to, times });
    found.cameFrom.set(to, from);
  };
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
      // No event leads into the step the item began in.
      if (from !== step) {
        count(found.passes, from);
      }
      step = text(data['to']);
      answered = false;
      found.visited.add(from).add(step);
      take(from, step);
      count(found.passes, step);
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
    count(found.sessions, session.step);
    if (session.step === current && session.outcome === 'running') {
      found.since = Date.parse(session.time);
    }
    if (session.outcome === 'failed' || session.outcome === 'lost') {
      found.failed.add(session.step);
    } else {
      found.failed.delete(session.step);
    }
  }

  found.visited.add(current);
  found.visited.delete('');
  // An item no event has moved is in its first step.
  if (!found.passes.has(current)) {
    found.passes.set(current, 1);
  }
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
    return ended && kind !== 'end' ? 'skipped' : 'open';
  };

  // Whether anything works in the step the item is in: not at an end, and not where it waits for a
  // person.
  const works = !['end', 'person'].includes(known.get(current)!.kind);
  const work = works ? (went.since === undefined ? 'waiting' : 'running') : undefined;

  const nodes = shown.map((s): StepNode => {
    const passes = went.passes.get(s.name);
    const tip = passes
      ? `${counted(passes, 'pass', 'passes')}, ${counted(went.sessions.get(s.name) ?? 0, 'session', 'sessions')}`
      : undefined;
    const here = s.name === current && work;
    return {
      id: s.name,
      label: s.name,
      ...kindOf(s),
      state: state(s.name, s.kind),
      passes,
      tip,
      note: here ? `${tip}, ${work}` : tip,
      ...(here && { work, since: went.since }),
    };
  });

  // The way the item last took to the step it is in moves while a session of the step runs.
  const running = work === 'running' ? went.cameFrom.get(current) : undefined;
  const skipped = new Set(nodes.filter((n) => n.state === 'skipped').map((n) => n.id));
  const main = new Set(flow.transitions.filter((t) => t.main).map((t) => pair(t.from, t.to)));
  const wayState = (from: string, to: string): HxFlowState => {
    if (went.taken.has(pair(from, to))) {
      return to === current && from === running ? 'current' : 'done';
    }
    return skipped.has(from) || skipped.has(to) ? 'skipped' : 'open';
  };

  const ways = new Map<string, HxFlowConnection>();
  const add = (from: string, to: string) => {
    if (ids.has(from) && ids.has(to) && !ways.has(pair(from, to))) {
      const times = went.taken.get(pair(from, to))?.times;
      ways.set(pair(from, to), {
        from,
        to,
        state: wayState(from, to),
        label: times ? `${times}×` : undefined,
        ...(main.has(pair(from, to)) && { main: true }),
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
