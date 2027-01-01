import type { HxFlow } from '@gravionlabs/helix-flow';

/** The smallest scale a view of a flow is fitted to: below it the steps cannot be read. */
export const readableScale = 0.75;

/** The room `hx-flow` leaves around a fitted flow, on both sides together. */
const room = 48;

/** What of `hx-flow` is used here and is none of its interface: Helix has no least scale of a fit. */
interface Inner {
  layout(): {
    nodes: { node: { id: string }; position: { x: number; y: number } }[];
    bounds: { x: number; y: number; width: number; height: number };
  };
  /** Draws the flow at this place and scale. */
  show(position: { x: number; y: number }, scale: number, animated: boolean): void;
  /** Whether the browser asks for no less motion. */
  motion(): boolean;
}

/**
 * Where the flow is drawn at the readable scale, along one axis: in the middle of the view where it
 * has room, and else with the step at `at` in the middle, without leaving room beside the flow.
 */
export function place(view: number, start: number, size: number, at: number): number {
  const centered = (view - size * readableScale) / 2 - start * readableScale;
  if (size * readableScale <= view - room) {
    return centered;
  }
  const first = room / 2 - start * readableScale;
  const last = view - room / 2 - (start + size) * readableScale;
  return Math.min(first, Math.max(last, view / 2 - at * readableScale));
}

/**
 * Keeps a fit of `graph` from going below the readable scale. A flow that is larger then shows the
 * step `focus` names, or its first one, and is moved to see the rest. Zooming out goes further.
 */
export function keepReadable(
  graph: HxFlow,
  host: HTMLElement,
  focus: () => string | undefined = () => undefined,
): void {
  const inner = graph as unknown as Inner;
  const fit = graph.fit.bind(graph);
  graph.fit = (animated = true) => {
    const view = host.querySelector('.hx-flow-viewport');
    const { nodes, bounds } = inner.layout();
    const width = view?.clientWidth ?? 0;
    const height = view?.clientHeight ?? 0;
    const whole = Math.min((width - room) / bounds.width, (height - room) / bounds.height);
    if (!width || !height || !nodes.length || whole >= readableScale) {
      fit(animated);
      return;
    }
    // hx-flow keeps for itself what it fitted, and when.
    fit(false);
    const id = focus();
    const { position } = nodes.find(({ node }) => node.id === id) ?? nodes[0];
    const size = graph.nodeSize();
    inner.show(
      {
        x: place(width, bounds.x, bounds.width, position.x + size.width / 2),
        y: place(height, bounds.y, bounds.height, position.y + size.height / 2),
      },
      readableScale,
      animated && inner.motion(),
    );
  };
}
