import type { HxFlowChosen, HxFlowConnection, HxFlowNode } from '@gravionlabs/helix-flow';
import type { ReadFlowVersion } from '../data/read';
import { fromSteps, type Diagram } from '../item/diagram';
import type { FlowChoice } from './choice';
import { kindOf } from './kinds';

type Transition = ReadFlowVersion['transitions'][number];

/** The label of each of several lines that stand for what is chosen. */
export const chosenLabel = 'chosen';

/** The steps of the normal way. */
function normalSteps(flow: ReadFlowVersion): Set<string> {
  return new Set(flow.transitions.filter((t) => !t.disturbance).flatMap((t) => [t.from, t.to]));
}

/** The steps with a session, of which one may be off the normal way, as a repair is. */
function sessionSteps(flow: ReadFlowVersion): Set<string> {
  return new Set(flow.steps.filter((s) => s.kind === 'session').map((s) => s.name));
}

/** Of a transition, the steps the graph draws it from. */
function drawnWays(flow: ReadFlowVersion, all: boolean): (t: Transition) => string[] {
  const normal = normalSteps(flow);
  const sessions = sessionSteps(flow);
  // A session off the normal way would stand alone without the ways to and from it.
  const aside = (name: string) => sessions.has(name) && !normal.has(name);
  return (t) =>
    fromSteps(flow, t.from, t.to).filter(
      (from) => all || !t.disturbance || aside(from) || aside(t.to),
    );
}

/**
 * A flow as a diagram. It has the steps of the normal way and those with a session, with their
 * ways, and with `all` every step and way. It describes the flow alone: nothing in it has a state;
 * the page puts the items on it (numbers.ts).
 */
export function graph(flow: ReadFlowVersion, all = false): Diagram {
  const normal = normalSteps(flow);
  const drawnFrom = drawnWays(flow, all);
  const ways = new Map<string, HxFlowConnection>();
  const ids = new Set(flow.steps.filter((s) => all || normal.has(s.name)).map((s) => s.name));
  sessionSteps(flow).forEach((name) => ids.add(name));
  for (const t of flow.transitions) {
    // A way of a session off the normal way may lead to a step that is otherwise not drawn.
    for (const from of drawnFrom(t)) {
      ids.add(from).add(t.to);
      const pair = JSON.stringify([from, t.to]);
      // One line stands for every transition between its two steps.
      const main = t.main || ways.get(pair)?.main;
      ways.set(pair, { from, to: t.to, ...(main && { main }) });
    }
  }
  const nodes = flow.steps
    .filter((s) => ids.has(s.name))
    .map((s): HxFlowNode => ({ id: s.name, label: s.name, ...kindOf(s) }));
  return { nodes, connections: [...ways.values()] };
}

/**
 * How the graph marks what is open in the panel: a step or one line by `chosen`. A way from every
 * step may be several lines, more than `hx-flow` marks by `chosen`: they get the label
 * {@link chosenLabel}, not a state, which a line of the graph of a flow has none of.
 * What the graph does not draw is not marked.
 */
export function marked(
  flow: ReadFlowVersion,
  drawn: Diagram,
  choice: FlowChoice | null,
  all = false,
): { connections: HxFlowConnection[]; chosen: HxFlowChosen | null } {
  const { connections } = drawn;
  if (!choice || 'step' in choice) {
    return { connections, chosen: choice?.step ?? null };
  }
  if (choice.from !== '*') {
    return { connections, chosen: choice };
  }
  const from = new Set(
    flow.transitions
      .filter((t) => t.from === '*' && t.to === choice.to)
      .flatMap(drawnWays(flow, all)),
  );
  const lines = connections.filter((c) => c.to === choice.to && from.has(c.from));
  return lines.length > 1
    ? {
        connections: connections.map((c) =>
          lines.includes(c) ? { ...c, label: chosenLabel } : c,
        ),
        chosen: null,
      }
    : { connections, chosen: lines[0] ?? null };
}
