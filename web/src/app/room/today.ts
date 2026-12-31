import {
  ChangeDetectionStrategy,
  Component,
  computed,
  inject,
  input,
} from "@angular/core";
import { HxSkeleton } from "@gravionlabs/helix-ui";
import { Api } from "../data/api";
import { injectPolled } from "../data/poll";
import type { ReadTotals } from "../data/read";
import { Ago } from "./ago";
import { FigureHelp } from "./figure-help";
import { browserZone, dollars, number, sameZone } from "./format";
import { span } from "./time";
import { splits, timeNames } from "./times";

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
  selector: "app-today",
  imports: [Ago, FigureHelp, HxSkeleton],
  changeDetection: ChangeDetectionStrategy.OnPush,
  styles: `
    :host {
      display: block;
    }
    h2 {
      margin: 1.5rem 0 0.5rem;
      font-size: var(--h-font-size-lg);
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
    hx-skeleton {
      margin-bottom: var(--h-space-2);
    }
    .sr-only {
      position: absolute;
      width: 1px;
      height: 1px;
      overflow: hidden;
      clip-path: inset(50%);
      white-space: nowrap;
    }
    :host > p {
      margin: 0.5rem 0 0;
      font-size: var(--h-font-size-sm);
      color: var(--h-text-muted-color);
    }
  `,
  template: `
    <h2 id="today">Today</h2>
    @if (otherZone(); as zones) {
      <p class="zones">
        Today is the day in {{ zones.day }}; the cost limit counts its day in
        {{ zones.limit }}.
      </p>
    }
    @if (totals(); as t) {
      <dl>
        <dt>Merged <app-figure-help name="Merged" /></dt>
        <dd>{{ number(t.merged) }}</dd>
        @if (t.merged_by_hand) {
          <dt>Merged by hand <app-figure-help name="Merged by hand" /></dt>
          <dd>{{ number(t.merged_by_hand) }}</dd>
        }
        <dt>Handed over <app-figure-help name="Handed over" /></dt>
        <dd>{{ number(t.handovers) }}</dd>
        <dt>{{ names.lead }} <app-figure-help [name]="names.lead" /></dt>
        <dd>{{ time(t.median_lead_seconds) }}</dd>
        @if (splits(t)) {
          <dt>{{ names.wait }} <app-figure-help [name]="names.wait" /></dt>
          <dd>{{ time(t.median_waited_for_start_seconds) }}</dd>
          <dt>{{ names.delivery }} <app-figure-help [name]="names.delivery" /></dt>
          <dd>{{ time(t.median_start_to_merged_seconds) }}</dd>
        }
        <dt>
          @if (t.cost.sessions_with_cost < t.cost.sessions) {
            Cost, known for {{ number(t.cost.sessions_with_cost) }} of
            {{ number(t.cost.sessions) }} sessions
          } @else {
            Cost
          }
          <app-figure-help name="Known cost" />
        </dt>
        <dd>{{ cost(t) }}</dd>
      </dl>
      <p>Figures from <app-ago [at]="t.read_at" [now]="now()" /></p>
    } @else if (failed()) {
      <p>The figures could not be read.</p>
    } @else {
      <div role="status">
        <span class="sr-only">Reading the figures of today …</span>
        @for (line of [1, 2, 3, 4]; track line) {
          <hx-skeleton />
        }
      </div>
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
  private readonly figures = injectPolled<ReadTotals>(readEvery, () => {
    const repo = this.repo();
    const query = new URLSearchParams({
      ...day(Date.now()),
      ...(repo && { repo }),
    }).toString();
    return {
      // Figures of another day or repository are not shown while these are read.
      key: query,
      read: async (signal) => {
        const response = await this.api.get(`/v1/totals?${query}`, signal);
        if (!response.ok) {
          throw new Error(`totals: ${response.status}`);
        }
        return (await response.json()) as ReadTotals;
      },
    };
  });
  protected readonly totals = this.figures.value;
  protected readonly failed = this.figures.failed;

  protected readonly names = timeNames;
  protected readonly number = number;
  protected readonly splits = splits;

  protected time(seconds: number | null | undefined): string {
    return seconds == null ? "missing" : span(0, seconds * 1000);
  }

  protected cost(totals: ReadTotals): string {
    const usd = totals.cost.usd;
    return usd === null ? "missing" : dollars(usd);
  }
}
