import type { ReadFlows, ReadFlowVersion } from './read';

/**
 * The version of a flow an item is drawn with: its own, or the latest for one the dispatcher has no
 * longer. A version after the latest is not known here.
 */
export function flowVersion(
  flows: ReadFlows | null | undefined,
  wanted: { name: string; version: number },
): ReadFlowVersion | undefined {
  const flow = flows?.flows.find((f) => f.name === wanted.name);
  const find = (version: number) => flow?.versions.find((v) => v.version === version);
  return find(wanted.version) ?? (flow && wanted.version < flow.latest ? find(flow.latest) : undefined);
}
