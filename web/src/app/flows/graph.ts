import type { HxFlowConnection, HxFlowNode } from '@gravionlabs/helix-flow';
import type { ReadFlowVersion } from '../data/read';
import { fromSteps, type Diagram } from '../item/diagram';

/**
 * A flow as a diagram. It has the steps of the normal way and those a policy may switch off, with
 * their ways, and with `all` every step and way.
 */
export function graph(flow: ReadFlowVersion, all = false): Diagram {
  const optional = new Set(flow.steps.filter((s) => s.optional).map((s) => s.name));
  const normal = new Set(
    flow.transitions.filter((t) => !t.disturbance).flatMap((t) => [t.from, t.to]),
  );
  // An optional step off the normal way would stand alone without the ways to and from it.
  const aside = (name: string) => optional.has(name) && !normal.has(name);
  const ways = new Map<string, HxFlowConnection>();
  const ids = new Set(flow.steps.filter((s) => all || normal.has(s.name)).map((s) => s.name));
  optional.forEach((name) => ids.add(name));
  for (const t of flow.transitions) {
    for (const from of fromSteps(flow, t.from, t.to)) {
      const drawn = all || !t.disturbance || aside(from) || aside(t.to);
      // A way of an optional step may lead to a step that is otherwise not drawn.
      if (drawn) {
        ids.add(from).add(t.to);
        ways.set(JSON.stringify([from, t.to]), {
          from,
          to: t.to,
          state: 'open',
        });
      }
    }
  }
  const nodes = flow.steps
    .filter((s) => ids.has(s.name))
    .map((s): HxFlowNode => ({
      id: s.name,
      label: s.name,
      state: 'open',
      note: s.optional ? 'optional' : undefined,
    }));
  return { nodes, connections: [...ways.values()] };
}
