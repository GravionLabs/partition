import { DOCUMENT } from '@angular/common';
import {
  ChangeDetectionStrategy,
  Component,
  computed,
  DestroyRef,
  effect,
  inject,
  input,
  signal,
  untracked,
} from '@angular/core';
import { Api } from '../data/api';
import type { ReadTotals } from '../data/read';
import { Ago } from './ago';
import { browserZone, dollars, number, sameZone } from './format';
import { span } from './time';
import { splits, timeNames, TimesExplained } from './times';

/** How often the figures are read while the page is visible. */
export const readEvery = 60_000;

/** The day of the browser that holds `now`, as the period of a request. */
export function day(now: number): { since: string; until: string } {
  const at = new Date(now);
  const midnight = (add: number) =>
    new Date(at.getFullYear(), at.getMonth(), at.getDate() + add).toISOString();
  return { since: midnight(0), until: midnight(1) };
}

/** The figures of today, as plain lines of name and value. */
@Component({
  selector: 'app-today',
  imports: [Ago, TimesExplained],
  changeDetection: ChangeDetectionStrategy.OnPush,
  styles: `
    :host {
      display: block;
    }
    h2 {
      margin: 1.5rem 0 0.5rem;
      font-size: 1.125rem;
    }
    dl {
      display: grid;
      grid-template-columns: minmax(0, 1fr) auto;
      gap: 0.25rem 1rem;
      margin: 0;
    }
    dd {
      margin: 0;
      text-align: right;
    }
    app-times-explained {
      margin-top: 0.75rem;
    }
    :host > p {
      margin: 0.5rem 0 0;
      font-size: 0.875rem;
      opacity: 0.8;
    }
  `,
  template: `
    <h2 id="today">Today</h2>
    @if (otherZone(); as zones) {
      <p class="zones">
        Today is the day in {{ zones.day }}; the cost limit counts its day in {{ zones.limit }}.
      </p>
    }
    @if (totals(); as t) {
      <dl>
        <dt>Merged</dt>
        <dd>{{ number(t.merged) }}</dd>
        @if (t.merged_by_hand) {
          <dt>Merged by hand</dt>
          <dd>{{ number(t.merged_by_hand) }}</dd>
        }
        <dt>Handed over</dt>
        <dd>{{ number(t.handovers) }}</dd>
        <dt>{{ names.lead }}</dt>
        <dd>{{ time(t.median_lead_seconds) }}</dd>
        @if (splits(t)) {
          <dt>{{ names.wait }}</dt>
          <dd>{{ time(t.median_waited_for_start_seconds) }}</dd>
          <dt>{{ names.delivery }}</dt>
          <dd>{{ time(t.median_start_to_merged_seconds) }}</dd>
        }
        <dt>
          Cost, known for {{ number(t.cost.sessions_with_cost) }} of
          {{ number(t.cost.sessions) }} sessions
        </dt>
        <dd>{{ cost(t) }}</dd>
      </dl>
      <p>Figures from <app-ago [at]="t.read_at" [now]="now()" /></p>
      @if (splits(t)) {
        <app-times-explained />
      }
    } @else if (failed()) {
      <p>The figures could not be read.</p>
    }
  `,
})
export class Today {
  /** The repository of the filter, "" for every one. */
  readonly repo = input.required<string>();
  /** The time of the dispatcher, for the age of the figures. */
  readonly now = input.required<number>();
  /** The time zone the cost limit counts its day in, without one if there is none. */
  readonly limitZone = input<string>();
  /** Both zones where the day shown here is not the day of the cost limit. */
  protected readonly otherZone = computed(() => {
    const limit = this.limitZone();
    const day = browserZone();
    return limit && !sameZone(limit, day) ? { day, limit } : null;
  });

  private readonly api = inject(Api);
  private readonly document = inject(DOCUMENT);
  protected readonly totals = signal<ReadTotals | null>(null);
  protected readonly failed = signal(false);
  /** The request that is out; a newer one ends it. */
  private request = new AbortController();
  /** The period and repository of what is shown. */
  private shown = '';

  constructor() {
    effect(() => {
      const repo = this.repo();
      untracked(() => void this.read(repo));
    });
    const visible = () => {
      if (this.document.visibilityState === 'visible') {
        void this.read(this.repo());
      }
    };
    const poll = setInterval(visible, readEvery);
    this.document.addEventListener('visibilitychange', visible);
    inject(DestroyRef).onDestroy(() => {
      clearInterval(poll);
      this.document.removeEventListener('visibilitychange', visible);
      this.request.abort();
    });
  }

  protected readonly names = timeNames;
  protected readonly number = number;
  protected readonly splits = splits;

  protected time(seconds: number | null | undefined): string {
    return seconds == null ? 'missing' : span(0, seconds * 1000);
  }

  protected cost(totals: ReadTotals): string {
    const usd = totals.cost.usd;
    return usd === null ? 'missing' : dollars(usd);
  }

  private async read(repo: string): Promise<void> {
    this.request.abort();
    const request = (this.request = new AbortController());
    const period = day(Date.now());
    const query = new URLSearchParams({
      ...period,
      ...(repo && { repo }),
    }).toString();
    // Figures of another day or repository are not shown while these are read.
    if (query !== this.shown) {
      this.shown = query;
      this.totals.set(null);
      this.failed.set(false);
    }
    try {
      const response = await this.api.get(`/v1/totals?${query}`, request.signal);
      if (!response.ok) {
        throw new Error(`totals: ${response.status}`);
      }
      const totals = (await response.json()) as ReadTotals;
      if (!request.signal.aborted) {
        this.totals.set(totals);
        this.failed.set(false);
      }
    } catch {
      // What was read before stays, with its age; an ended session shows with the next state.
      if (!request.signal.aborted) {
        this.failed.set(true);
      }
    }
  }
}
