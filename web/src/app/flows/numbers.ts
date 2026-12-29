/**
 * The open items on the page of a flow, decided from the state and the drawn steps alone: how many
 * are in each step, and which follow the flow but cannot be shown on a step (docs/web-app-settings.md,
 * "The flows"). What is open, what runs and the order of the items are those of the board.
 */
import type { HxFlowConnection, HxFlowNode, HxFlowState } from '@gravionlabs/helix-flow';
import type { ReadFlows, ReadState } from '../data/read';
import { board, type Card, countWords } from '../room/board-view';

export interface FlowItems {
  /** The open items of the shown version by their step, in the order of the board. */
  steps: Map<string, Card[]>;
  /** How many of them are in a step the graph does not draw. */
  hidden: number;
  /** The open items that follow another version; the latest first. */
  elsewhere: { version: number; count: number; known: boolean }[];
}

/** A step of the graph with its items. */
export interface ItemNode extends HxFlowNode {
  /** Such as "3 running"; absent without a running item. */
  running?: string;
  /** Such as "1 needs you, 2 waiting"; absent where all of them run or none is there. */
  others?: string;
}

/** The items of one version of a flow; `repo` narrows them, "" is every repository. */
export function flowItems(
  state: ReadState,
  flows: ReadFlows | null,
  shown: { name: string; version: number },
  drawn: readonly HxFlowNode[],
  repo: string,
): FlowItems {
  const followers = state.items.filter((i) => i.flow.name === shown.name);
  const columns = (version: number) =>
    board({ ...state, items: followers.filter((i) => i.flow.version === version) }, repo, flows)
      .columns;
  const steps = new Map(columns(shown.version).map((c) => [c.step, c.cards]));
  const ids = new Set(drawn.map((n) => n.id));
  const known = flows?.flows.find((f) => f.name === shown.name)?.versions ?? [];
  const elsewhere = [...new Set(followers.map((i) => i.flow.version))]
    .filter((version) => version !== shown.version)
    .sort((a, b) => b - a)
    .map((version) => ({
      version,
      count: columns(version).reduce((sum, c) => sum + c.cards.length, 0),
      known: known.some((v) => v.version === version),
    }))
    .filter((e) => e.count);
  const hidden = [...steps]
    .filter(([step]) => !ids.has(step))
    .reduce((sum, [, cards]) => sum + cards.length, 0);
  return { steps, hidden, elsewhere };
}

/**
 * The nodes of the graph with their items. A step where a session runs has the state `current`; its
 * note names the numbers to a screen reader. Ids and their number stay, so that `hx-flow` keeps the
 * view.
 */
export function withItems(nodes: readonly HxFlowNode[], items: FlowItems): ItemNode[] {
  return nodes.map((node) => {
    const cards = items.steps.get(node.id);
    if (!cards) {
      return node;
    }
    const running = countWords(cards.filter((c) => c.state === 'running')) || undefined;
    const others = countWords(cards.filter((c) => c.state !== 'running')) || undefined;
    return {
      ...node,
      ...(running && { state: 'current' as const }),
      running,
      others,
      note: [running, others].filter(Boolean).join(', '),
    };
  });
}

/**
 * The lines of a graph with items. `hx-flow` calls a line beside a step with a state `open`, to a
 * screen reader too, which says nothing here: an empty state, which it does not fill in.
 */
export function unsaid(connections: readonly HxFlowConnection[]): HxFlowConnection[] {
  return connections.map((c) => ({ ...c, state: '' as HxFlowState }));
}
