import { computed, inject, type Signal } from '@angular/core';
import { Api } from './api';
import { injectPolled, type Polled } from './poll';
import type { ReadFlows } from './read';
import { StateStore } from './state.store';

/** How often the flows are read again; they change with the dispatcher only. */
export const flowsEvery = 60_000;

/**
 * The answer of GET /v1/flows, null as long as there is none, as with a dispatcher that has no such
 * path. It is read again when an item of the state follows another flow or version, and when the
 * stream starts anew. Call it in an injection context.
 */
export function injectFlows(): Signal<ReadFlows | null> {
  return injectFlowsPolled().value;
}

/** As injectFlows, and whether the last read failed. */
export function injectFlowsPolled(): Polled<ReadFlows> {
  const api = inject(Api);
  const store = inject(StateStore);
  const used = computed(() =>
    [...new Set((store.state()?.items ?? []).map((i) => `${i.flow.name}@${i.flow.version}`))]
      .sort()
      .join(' '),
  );
  return injectPolled<ReadFlows>(flowsEvery, () => {
    used();
    store.generation();
    return {
      // One key: what was read stays while it is read again.
      key: 'flows',
      read: async (signal) => {
        const response = await api.get('/v1/flows', signal);
        if (!response.ok) {
          throw new Error(`flows: ${response.status}`);
        }
        return (await response.json()) as ReadFlows;
      },
    };
  });
}
