import { DOCUMENT } from '@angular/common';
import {
  ChangeDetectionStrategy,
  Component,
  computed,
  DestroyRef,
  effect,
  inject,
  signal,
  untracked,
} from '@angular/core';
import { toSignal } from '@angular/core/rxjs-interop';
import { ActivatedRoute, Router } from '@angular/router';
import { HelixPageHeader, HelixStatCard } from '@gravionlabs/helix-shell';
import { map } from 'rxjs';
import { Api } from '../data/api';
import type { ReadTotals, ReadTrends } from '../data/read';
import { Ago } from '../room/ago';
import { injectNow, injectRepoFilter } from '../room/page';
import { RepoFilter } from '../room/repo-filter';
import { span } from '../room/time';
import { splits, timeNames, TimesExplained } from '../room/times';
import { readEvery } from '../room/today';
import { type Days, dollars, noData, periods, quiet, ranges, shares } from './figures';
import { RepoTable } from './repo-table';
import { TrendChart } from './trend-chart';

interface Figures {
  trends: ReadTrends;
  totals: ReadTotals;
  before: ReadTotals;
}

interface Card {
  label: string;
  value: string;
  change: string;
}

const shortDay = new Intl.DateTimeFormat('en-US', {
  month: 'short',
  day: 'numeric',
  timeZone: 'UTC',
});

const hours = (seconds: number | null) =>
  seconds === null ? null : Math.round(seconds / 360) / 10;

const cents = (usd: number | null) => (usd === null ? null : Math.round(usd * 100) / 100);

/** The figures of the last 7 or 30 days, for all repositories or one. */
@Component({
  selector: 'app-dashboard-page',
  imports: [Ago, HelixPageHeader, HelixStatCard, RepoFilter, RepoTable, TimesExplained, TrendChart],
  changeDetection: ChangeDetectionStrategy.OnPush,
  styles: `
    :host {
      display: block;
      min-width: 0;
    }
    .filters {
      display: flex;
      flex-wrap: wrap;
      gap: 0 2rem;
    }
    .period {
      display: flex;
      align-items: center;
      gap: 0.5rem;
      margin-bottom: 1rem;
    }
    select {
      min-height: 2.5rem;
      font: inherit;
      color: var(--h-text-color);
      background: var(--h-content-background);
      border: 1px solid var(--h-content-border-color);
      border-radius: var(--h-border-radius-md);
    }
    .cards,
    .charts {
      display: grid;
      gap: 1rem;
      margin-bottom: 1.5rem;
    }
    .cards {
      grid-template-columns: repeat(auto-fit, minmax(min(14rem, 100%), 1fr));
    }
    .charts {
      grid-template-columns: repeat(auto-fit, minmax(min(30rem, 100%), 1fr));
    }
    .change {
      margin: 0.75rem 0 0;
      font-size: 0.875rem;
    }
    h2 {
      font-size: 1.125rem;
    }
    app-times-explained {
      margin-bottom: 1rem;
    }
    .note {
      font-size: 0.875rem;
      opacity: 0.8;
    }
  `,
  template: `
    <helix-page-header title="Dashboard" subtitle="How do deliveries develop?" />
    <div class="filters">
      <div class="period">
        <label for="days">Period</label>
        <select id="days" (change)="period($any($event.target).value)">
          @for (length of periods; track length) {
            <option [value]="length" [selected]="length === days()">Last {{ length }} days</option>
          }
        </select>
      </div>
      <app-repo-filter [repo]="filter.repo()" [repos]="repos()" />
    </div>
    @if (failed()) {
      <p role="alert">The figures could not be read. They are asked for again every minute.</p>
    }
    @if (figures(); as f) {
      @if (nothing() === 'empty') {
        <p role="status">
          @if (filter.repo(); as repo) {
            Nothing happened for {{ repo }} in these {{ days() }} days: none of its items was open
            and no session ran for it.
          } @else {
            Nothing happened in these {{ days() }} days: no item was open and no session ran.
          }
        </p>
      } @else if (nothing() === 'idle') {
        <p role="status">
          @if (filter.repo(); as repo) {
            No session ran for {{ repo }} in these {{ days() }} days. What is shown happened without
            one.
          } @else {
            partition did not run in these {{ days() }} days: no session ran. What is shown happened
            without it.
          }
        </p>
      }
      <div class="cards">
        @for (card of cards(); track card.label) {
          <helix-stat-card [label]="card.label" [value]="card.value">
            <p class="change">{{ card.change }}</p>
          </helix-stat-card>
        }
      </div>
      @if (split()) {
        <app-times-explained />
      }
      <p class="note">
        {{ note() }} Figures from
        <app-ago [at]="f.trends.read_at" [now]="now()" />
      </p>
      @if (nothing() !== 'empty') {
        <div class="charts">
          <app-trend-chart
            heading="Merged and handed over per day (items)"
            unit="items"
            [days]="labels()"
            [series]="deliveries()"
          />
          <app-trend-chart
            heading="Known cost per day (USD)"
            unit="USD"
            type="bar"
            [format]="dollars"
            [days]="labels()"
            [series]="costs()"
          />
          <app-trend-chart
            heading="Working and waiting time per day (hours)"
            unit="hours"
            [days]="labels()"
            [series]="times()"
          />
          @if (use().length) {
            <app-trend-chart
              heading="Share of slots in use per worker (percent, estimate)"
              unit="percent"
              missing="no session"
              [days]="labels()"
              [series]="use()"
            />
          }
        </div>
        @if (f.trends.repos.length) {
          <h2>Per repository</h2>
          <app-repo-table [rows]="f.trends.repos" />
        }
      }
    } @else if (!failed()) {
      <p role="status">Reading the figures…</p>
    }
  `,
})
export class DashboardPage {
  protected readonly periods = periods;
  protected readonly dollars = dollars.format;
  protected readonly filter = injectRepoFilter();
  protected readonly now = injectNow();
  private readonly api = inject(Api);
  private readonly router = inject(Router);
  private readonly document = inject(DOCUMENT);
  protected readonly days = toSignal(
    inject(ActivatedRoute).queryParamMap.pipe(
      map((query): Days => (query.get('days') === '30' ? 30 : 7)),
    ),
    { initialValue: 7 as Days },
  );
  protected readonly figures = signal<Figures | null>(null);
  protected readonly failed = signal(false);
  /** The repositories of the last answers, also those without an item now. */
  private readonly seen = signal<string[]>([]);
  protected readonly repos = computed(() =>
    [...new Set([...this.filter.repos(), ...this.seen()])].sort(),
  );
  protected readonly nothing = computed(() => {
    const figures = this.figures();
    return figures ? quiet(figures.trends) : null;
  });
  protected readonly split = computed(() => {
    const totals = this.figures()?.totals;
    return !!totals && splits(totals);
  });
  /** What the figures of the cards can and cannot say. */
  protected readonly note = computed(() => {
    const cost = this.figures()?.totals.cost;
    if (!cost) {
      return '';
    }
    const only = this.filter.repo() ? ', and counts the sessions of this repository only' : '';
    return (
      `The cost is a lower bound: it is known for ${cost.sessions_with_cost} ` +
      `of ${cost.sessions} sessions. The share of slots in use is an estimate: ` +
      `it is worked out with the slots of the last registration of each ` +
      `worker${only}. Today counts up to now.`
    );
  });
  protected readonly cards = computed<Card[]>(() => {
    const figures = this.figures();
    if (!figures) {
      return [];
    }
    const { totals, before } = figures;
    const length = this.days();
    const past = `the ${length} days before`;
    const compare = (
      now: number | null,
      then: number | null,
      text: (value: number) => string,
    ): string => {
      if (now === null) {
        return 'No change to show: no data for this period.';
      }
      if (then === null || noData(before)) {
        return `No change to show: no data for ${past}.`;
      }
      if (now === then) {
        return `Unchanged from ${past}.`;
      }
      const way = now > then ? 'Up' : 'Down';
      return `${way} ${text(Math.abs(now - then))} from ${text(then)} in ${past}.`;
    };
    const card = (
      label: string,
      pick: (t: ReadTotals) => number | null,
      text: (value: number) => string,
    ): Card => {
      // A period of which nothing is known has no counts either.
      const now = noData(totals) ? null : pick(totals);
      return {
        label,
        value: now === null ? 'No data' : text(now),
        change: compare(now, pick(before), text),
      };
    };
    const time = (label: string, pick: (t: ReadTotals) => number | null | undefined): Card =>
      card(
        label,
        (t) => pick(t) ?? null,
        (seconds) => span(0, seconds * 1000),
      );
    return [
      card('Merged', (t) => t.merged, String),
      card('Handed over', (t) => t.handovers, String),
      time(timeNames.lead, (t) => t.median_lead_seconds),
      ...(splits(totals)
        ? [
            time(timeNames.wait, (t) => t.median_waited_for_start_seconds),
            time(timeNames.delivery, (t) => t.median_start_to_merged_seconds),
          ]
        : []),
      card(
        'Known cost',
        (t) => t.cost.usd,
        (usd) => dollars.format(usd),
      ),
    ];
  });
  protected readonly labels = computed(
    () => this.figures()?.trends.days.map((d) => shortDay.format(Date.parse(d.day))) ?? [],
  );
  protected readonly deliveries = computed(() => {
    const days = this.figures()?.trends.days ?? [];
    return [
      { label: 'Merged', values: days.map((d) => d.merged) },
      { label: 'Handed over', values: days.map((d) => d.handovers) },
    ];
  });
  protected readonly costs = computed(() => [
    {
      label: 'Known cost',
      // The dispatcher sums without rounding; a chart shows whole cents.
      values: this.figures()?.trends.days.map((d) => cents(d.cost.usd)) ?? [],
    },
  ]);
  protected readonly times = computed(() => {
    const days = this.figures()?.trends.days ?? [];
    return [
      { label: 'Working', values: days.map((d) => hours(d.working_seconds)) },
      { label: 'Waiting', values: days.map((d) => hours(d.waiting_seconds)) },
    ];
  });
  protected readonly use = computed(() => {
    const trends = this.figures()?.trends;
    return (trends?.workers ?? []).map((worker) => ({
      label: `${worker.user} / ${worker.name}`,
      values: shares(worker, trends!.read_at),
    }));
  });
  /** The request that is out; a newer one ends it. */
  private request = new AbortController();
  /** The period and repository of what is shown. */
  private shown = '';

  constructor() {
    effect(() => {
      const days = this.days();
      const repo = this.filter.repo();
      untracked(() => void this.read(days, repo));
    });
    const visible = () => {
      if (this.document.visibilityState === 'visible') {
        void this.read(this.days(), this.filter.repo());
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

  protected period(days: string): void {
    void this.router.navigate([], {
      queryParams: { days: days === '30' ? 30 : null },
      queryParamsHandling: 'merge',
    });
  }

  private async read(days: Days, repo: string): Promise<void> {
    this.request.abort();
    const request = (this.request = new AbortController());
    const { current, before } = ranges(Date.now(), days);
    const named: Record<string, string> = repo ? { repo } : {};
    const get = async <T>(path: string, query: Record<string, string>): Promise<T> => {
      const response = await this.api.get(
        `${path}?${new URLSearchParams({ ...query, ...named })}`,
        request.signal,
      );
      if (!response.ok) {
        throw new Error(`${path}: ${response.status}`);
      }
      return (await response.json()) as T;
    };
    // Figures of another period or repository are not shown while these are read.
    const shown = `${current.since} ${days} ${repo}`;
    if (shown !== this.shown) {
      this.shown = shown;
      this.figures.set(null);
      this.failed.set(false);
    }
    const zone = Intl.DateTimeFormat().resolvedOptions().timeZone || 'UTC';
    try {
      const [trends, totals, earlier] = await Promise.all([
        get<ReadTrends>('/v1/trends', { ...current, time_zone: zone }),
        get<ReadTotals>('/v1/totals', current),
        get<ReadTotals>('/v1/totals', before),
      ]);
      if (!request.signal.aborted) {
        this.figures.set({ trends, totals, before: earlier });
        this.failed.set(false);
        if (!repo) {
          this.seen.set(trends.repos.map((r) => r.repo));
        }
      }
    } catch {
      // What was read before stays, with its age; an ended session shows with the next state.
      if (!request.signal.aborted) {
        this.failed.set(true);
      }
    }
  }
}
