import { effect, inject, Injectable, DestroyRef, signal, untracked } from '@angular/core';
import { Api } from '../data/api';
import { DashboardStore } from '../data/dashboard.store';
import { Follower } from '../data/follower';
import type { ReadEvent, ReadFindings, ReadItemEvents } from '../data/read';

/** The wait before a part that could not be read is asked for again. */
export const retryAfter = 5_000;

export type Loading = 'loading' | 'ready' | 'none';

/**
 * The events and findings of one item: the past from the read side, what comes
 * after from the stream the app follows. Both are kept by their position, so
 * what comes twice is there once.
 */
@Injectable()
export class ItemEvents {
  private readonly api = inject(Api);
  private readonly store = inject(DashboardStore);

  readonly events = signal<ReadEvent[]>([]);
  readonly findings = signal<ReadFindings | undefined>(undefined);
  /** `none`: there is no such item for this person. */
  readonly status = signal<Loading>('loading');

  private ref: { repo: string; number: number } | null = null;
  private byPosition = new Map<number, ReadEvent>();
  private run = new AbortController();

  constructor() {
    const stream = inject(Follower).events.subscribe((event) => this.live(event));
    inject(DestroyRef).onDestroy(() => {
      stream.unsubscribe();
      this.run.abort();
    });
    // The positions start anew, as after a restored database.
    let generation = this.store.generation();
    effect(() => {
      const now = this.store.generation();
      if (now !== generation) {
        generation = now;
        untracked(() => this.reload());
      }
    });
  }

  open(repo: string, number: number): void {
    this.ref = { repo, number };
    this.reload();
  }

  reload(): void {
    this.run.abort();
    this.run = new AbortController();
    this.byPosition = new Map();
    this.events.set([]);
    this.findings.set(undefined);
    this.status.set('loading');
    void this.load(this.run.signal);
    void this.readFindings(this.run.signal);
  }

  private live(event: ReadEvent): void {
    const { item } = event;
    if (!item || item.repo !== this.ref?.repo || item.number !== this.ref.number) {
      return;
    }
    this.add([event]);
    if (event.type === 'job.result') {
      void this.readFindings(this.run.signal);
    }
  }

  private add(events: ReadEvent[]): void {
    for (const event of events) {
      this.byPosition.set(event.position, event);
    }
    this.events.set([...this.byPosition.values()]);
  }

  private query(more: Record<string, string> = {}): string {
    const { repo, number } = this.ref!;
    return new URLSearchParams({ repo, number: String(number), ...more }).toString();
  }

  private async load(signal: AbortSignal): Promise<void> {
    let after = 0;
    while (!signal.aborted) {
      const part = await this.get<ReadItemEvents>(
        `/v1/item-events?${this.query({ after: String(after) })}`,
        signal,
      );
      if (signal.aborted) {
        return;
      }
      if (part === 'none') {
        this.status.set('none');
        return;
      }
      if (part === 'failed') {
        await new Promise((resolve) => setTimeout(resolve, retryAfter));
        continue;
      }
      this.add(part.events);
      after = part.position;
      if (!part.more) {
        this.status.set('ready');
        return;
      }
    }
  }

  private async readFindings(signal: AbortSignal): Promise<void> {
    while (!signal.aborted) {
      const found = await this.get<ReadFindings>(`/v1/findings?${this.query()}`, signal);
      if (signal.aborted || found === 'none') {
        return;
      }
      if (found !== 'failed') {
        this.findings.set(found);
        return;
      }
      await new Promise((resolve) => setTimeout(resolve, retryAfter));
    }
  }

  private async get<T>(path: string, signal: AbortSignal): Promise<T | 'none' | 'failed'> {
    try {
      const response = await this.api.get(path, signal);
      // 400: the address holds no number of an item, so asking again is no use.
      if (response.status === 404 || response.status === 400) {
        return 'none';
      }
      return response.ok ? ((await response.json()) as T) : 'failed';
    } catch {
      // A session that ended is told by the follower, which reads too.
      return 'failed';
    }
  }
}
