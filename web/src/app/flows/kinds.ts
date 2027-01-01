import type { HxFlowNode } from '@gravionlabs/helix-flow';
import type { ReadFlowVersion } from '../data/read';

/**
 * How a step of each kind looks: the table of kinds of docs/STYLEGUIDE.md. None of the colors is
 * that of a state of an item.
 */
type Look = Required<Pick<HxFlowNode, 'tone' | 'icon' | 'shape'>>;

const kinds: Record<string, Look> = {
  start: { tone: 'neutral', icon: 'pi pi-play', shape: 'start' },
  session: { tone: 'blue', icon: 'pi pi-sparkles', shape: 'card' },
  wait: { tone: 'amber', icon: 'pi pi-hourglass', shape: 'card' },
  merge: { tone: 'violet', icon: 'pi pi-code-branch', shape: 'card' },
  person: { tone: 'orange', icon: 'pi pi-user', shape: 'card' },
  end: { tone: 'teal', icon: 'pi pi-flag', shape: 'end' },
};

/** A kind a newer dispatcher may have. */
const unknown: Look = { tone: 'neutral', icon: 'pi pi-circle', shape: 'card' };

/** The sessions of a delivery, by the name of their step; they share the color of a session. */
const sessions: Record<string, string> = {
  implement: 'pi pi-code',
  review: 'pi pi-eye',
  fix: 'pi pi-wrench',
  repair: 'pi pi-hammer',
};

/** What a node of a graph says about the kind of its step. */
export function kindOf(step: ReadFlowVersion['steps'][number]): Partial<HxFlowNode> {
  const kind = step.kind as string;
  const look = Object.hasOwn(kinds, kind) ? kinds[kind] : unknown;
  const own =
    kind === 'session' && Object.hasOwn(sessions, step.name) ? sessions[step.name] : undefined;
  return { ...look, icon: own ?? look.icon, kind };
}

/** The size of a step in the graphs of a flow, with room for the text of flow-graph.css. */
export const nodeSize = { width: 240, height: 96 };
