import { computed, DestroyRef, inject, Injectable, signal } from '@angular/core';
import { Api } from '../data/api';
import type { ReadFlows, ReadFlowVersion } from '../data/read';
import { retryAfter } from './item-events';

/**
 * What the dispatcher says about the flow of the item of the page, from
 * GET /v1/flows. A version does not change, so it is read again only for a flow
 * that is not in what was read.
 */
@Injectable()
export class ItemFlow {
  private readonly api = inject(Api);
  private readonly read = signal<ReadFlows | undefined>(undefined);
  private readonly wanted = signal<{ name: string; version: number } | undefined>(undefined);
  private run = new AbortController();
  private asked = '';

  /** Undefined while it is read, and for a flow the dispatcher does not describe. */
  readonly description = computed<ReadFlowVersion | undefined>(() => {
    const wanted = this.wanted();
    const found = wanted && this.find(wanted);
    return found && found.steps.length ? found : undefined;
  });

  constructor() {
    inject(DestroyRef).onDestroy(() => this.run.abort());
  }

  want(name: string, version: number): void {
    const key = `${name} ${version}`;
    this.wanted.set({ name, version });
    if (key === this.asked || this.find({ name, version })) {
      return;
    }
    this.asked = key;
    this.run.abort();
    this.run = new AbortController();
    void this.load(this.run.signal);
  }

  private find({ name, version }: { name: string; version: number }) {
    return this.read()
      ?.flows.find((f) => f.name === name)
      ?.versions.find((v) => v.version === version);
  }

  private async load(signal: AbortSignal): Promise<void> {
    while (!signal.aborted) {
      try {
        const response = await this.api.get('/v1/flows', signal);
        // A dispatcher of an older release has no flows: the page keeps its bar.
        if (response.status === 404) {
          return;
        }
        if (response.ok) {
          const flows = (await response.json()) as ReadFlows;
          if (!signal.aborted) {
            this.read.set(flows);
          }
          return;
        }
      } catch {
        // A session that ended is told by the follower, which reads too.
      }
      await new Promise((resolve) => setTimeout(resolve, retryAfter));
    }
  }
}
