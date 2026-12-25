import {
  ChangeDetectionStrategy,
  Component,
  computed,
  inject,
  signal,
} from "@angular/core";
import { toSignal } from "@angular/core/rxjs-interop";
import { ActivatedRoute, Router } from "@angular/router";
import {
  HxPageHeader,
  HxSkeleton,
  HxStatCard,
} from "@gravionlabs/helix-ui";
import { map } from "rxjs";
import { Api } from "../data/api";
import { injectPolled } from "../data/poll";
import type { ReadReport, ReadTotals, ReadTrends } from "../data/read";
import { Ago } from "../room/ago";
import { browserZone, dollars, number, shortDay } from "../room/format";
import { injectNow, injectRepoFilter } from "../room/page";
import { FilterSelect } from "../room/filter-select";
import { RepoFilter } from "../room/repo-filter";
import { span } from "../room/time";
import { splits, timeNames, TimesExplained } from "../room/times";
import { readEvery } from "../room/today";
import { FigureSection } from "./figure-section";
import {
  type Better,
  courseText,
  type Days,
  judge,
  noData,
  periods,
  quiet,
  ranges,
  shares,
  type Way,
} from "./figures";
import { disturbances, quality } from "./quality";
import { RepoTable } from "./repo-table";
import { Spark } from "./spark";
import { TrendChart } from "./trend-chart";

interface Figures {
  trends: ReadTrends;
  totals: ReadTotals;
  before: ReadTotals;
}

interface Card {
  label: string;
  value: string;
  /** The 85th percentile of a time, beside the median that is the value. */
  percentile?: string;
  change: string;
  way?: Way;
  /** The days of the period as a small chart; none without a value on any day. */
  course?: { values: (number | null)[]; text: string };
}

/** A period as a request names it. */
type Range = ReturnType<typeof ranges>["current"];

const hours = (seconds: number | null) =>
  seconds === null ? null : Math.round(seconds / 360) / 10;

const cents = (usd: number | null) =>
  usd === null ? null : Math.round(usd * 100) / 100;

/** The figures of the last 7, 30 or 90 days, for all repositories or one. */
@Component({
  selector: "app-dashboard-page",
  imports: [
    Ago,
    FigureSection,
    HxPageHeader,
    HxSkeleton,
    HxStatCard,
    FilterSelect,
    RepoFilter,
    RepoTable,
    Spark,
    TimesExplained,
    TrendChart,
  ],
  changeDetection: ChangeDetectionStrategy.OnPush,
  styles: `
    :host {
      display: block;
      min-width: 0;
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
    .change,
    .percentile {
      margin: var(--h-space-3) 0 0;
      font-size: var(--h-font-size-sm);
    }
    h2 {
      font-size: 1.125rem;
    }
    app-times-explained {
      margin-bottom: 1rem;
    }
    .note {
      font-size: 0.875rem;
      color: var(--h-text-muted-color);
    }
    .sr-only {
      position: absolute;
      width: 1px;
      height: 1px;
      overflow: hidden;
      clip-path: inset(50%);
      white-space: nowrap;
    }
  `,
  template: `
    <hx-page-header title="Dashboard" subtitle="How do deliveries develop?">
      <div hxPageActions class="page-actions">
        <app-repo-filter [repo]="filter.repo()" [repos]="repos()" />
        <app-filter-select
          name="days"
          label="Period"
          [options]="periods"
          [value]="'' + days()"
          (picked)="period($event)"
        />
      </div>
    </hx-page-header>
    @if (failed()) {
      <p role="alert">
        The figures could not be read. They are asked for again every minute.
      </p>
    }
    @if (figures(); as f) {
      @if (nothing() === "empty") {
        <p role="status">
          @if (filter.repo(); as repo) {
            Nothing happened for {{ repo }} in these {{ number(days()) }} days:
            none of its items was open and no session ran for it.
          } @else {
            Nothing happened in these {{ number(days()) }} days: no item was
            open and no session ran.
          }
        </p>
      } @else if (nothing() === "idle") {
        <p role="status">
          @if (filter.repo(); as repo) {
            No session ran for {{ repo }} in these {{ number(days()) }} days.
            What is shown happened without one.
          } @else {
            partition did not run in these {{ number(days()) }} days: no session
            ran. What is shown happened without it.
          }
        </p>
      }
      <div class="cards">
        @for (card of cards(); track card.label) {
          <hx-stat-card [label]="card.label" [value]="card.value">
            @if (card.percentile) {
              <p class="percentile">{{ card.percentile }}</p>
            }
            <p class="change">
              @if (card.way) {
                <i [class]="'pi pi-arrow-' + card.way" aria-hidden="true"></i>
              }
              {{ card.change }}
            </p>
            @if (card.course; as course) {
              <app-spark [values]="course.values" [text]="course.text" />
            }
          </hx-stat-card>
        }
      </div>
      @if (split()) {
        <app-times-explained />
      }
      <p class="note">
        {{ note() }} Figures from
        <app-ago [at]="f.trends.read_at" [now]="now()" />
      </p>
      @if (reportFailed()) {
        <p role="alert">
          The figures of quality and disturbances could not be read. They are
          asked for again every minute.
        </p>
      }
      @if (sections(); as s) {
        <app-figure-section heading="Quality" [figures]="s.quality" />
        <app-figure-section
          heading="Disturbances"
          [figures]="s.disturbances"
        />
      } @else if (!reportFailed()) {
        <div class="cards" role="status">
          <span class="sr-only">Reading quality and disturbances…</span>
          @for (card of [1, 2, 3]; track card) {
            <hx-skeleton height="8rem" />
          }
        </div>
      }
      @if (nothing() !== "empty") {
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
  protected readonly periods = periods.map((days) => ({
    value: String(days),
    label: `Last ${number(days)} days`,
  }));
  protected readonly dollars = dollars;
  protected readonly number = number;
  protected readonly filter = injectRepoFilter();
  protected readonly now = injectNow();
  private readonly api = inject(Api);
  private readonly router = inject(Router);
  protected readonly days = toSignal(
    inject(ActivatedRoute).queryParamMap.pipe(
      map((query): Days => periods.find((d) => String(d) === query.get("days")) ?? 7),
    ),
    { initialValue: 7 as Days },
  );
  private readonly polled = injectPolled<Figures>(readEvery, () => {
    const days = this.days();
    const repo = this.filter.repo();
    const { current, before } = ranges(Date.now(), days);
    return {
      // Figures of another period or repository are not shown while these are read.
      key: `${current.since} ${days} ${repo}`,
      read: (signal) => this.read(current, before, repo, signal),
    };
  });
  protected readonly figures = this.polled.value;
  protected readonly failed = this.polled.failed;
  /** Read apart from the other figures, so that a failure of one leaves the others. */
  private readonly report = injectPolled<{ now: ReadReport; before: ReadReport }>(
    readEvery,
    () => {
      const days = this.days();
      const repo = this.filter.repo();
      const { current, before } = ranges(Date.now(), days);
      return {
        key: `${current.since} ${days} ${repo}`,
        read: async (signal) => {
          // Up to now: the report counts a base that is red until the end of its period.
          const upToNow = { ...current, until: new Date().toISOString() };
          const [now, then] = await Promise.all(
            [upToNow, before].map((range) =>
              this.get<ReadReport>("/v1/report", range, repo, signal),
            ),
          );
          return { now, before: then };
        },
      };
    },
  );
  protected readonly reportFailed = this.report.failed;
  protected readonly sections = computed(() => {
    const report = this.report.value();
    if (!report) {
      return null;
    }
    const days = this.days();
    return {
      quality: quality(report.now, report.before, days),
      disturbances: disturbances(report.now, report.before, days),
    };
  });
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
      return "";
    }
    const only = this.filter.repo()
      ? ", and counts the sessions of this repository only"
      : "";
    return (
      `The cost is a lower bound: it is known for ${number(cost.sessions_with_cost)} ` +
      `of ${number(cost.sessions)} sessions. The share of slots in use is an estimate: ` +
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
    const past = `the ${number(length)} days before`;
    const dates = figures.trends.days.map((d) => shortDay(d.day));
    const compare = (
      now: number | null,
      then: number | null,
      text: (value: number) => string,
      better: Better,
    ): Pick<Card, "change" | "way"> => {
      if (now === null) {
        return { change: "No change to show: no data for this period." };
      }
      if (then === null || noData(before)) {
        return { change: `No change to show: no data for ${past}.` };
      }
      // What reads the same is not called better or worse.
      if (text(now) === text(then)) {
        return { change: `Neither better nor worse: the same as in ${past}.` };
      }
      const { way, word } = judge(now, then, better);
      return {
        way,
        change: `${word}: ${way} ${text(Math.abs(now - then))} from ${text(then)} in ${past}.`,
      };
    };
    const card = (
      label: string,
      pick: (t: ReadTotals) => number | null,
      daily: (day: ReadTrends["days"][number]) => number | null,
      text: (value: number) => string,
      better: Better,
      per = "per day",
    ): Card => {
      // A period of which nothing is known has no counts either.
      const now = noData(totals) ? null : pick(totals);
      const values = figures.trends.days.map(daily);
      const drawn = now !== null && values.some((v) => v !== null);
      return {
        label,
        value: now === null ? "No data" : text(now),
        ...compare(now, pick(before), text, better),
        course: drawn
          ? { values, text: courseText(`${label} ${per}`, dates, values, text) }
          : undefined,
      };
    };
    const time = (
      label: string,
      median: "median_lead_seconds" | "median_waited_for_start_seconds" | "median_start_to_merged_seconds",
      high: "p85_lead_seconds" | "p85_waited_for_start_seconds" | "p85_start_to_merged_seconds",
    ): Card => {
      const text = (seconds: number) => span(0, seconds * 1000);
      const out = card(
        label,
        (t) => t[median] ?? null,
        (d) => d[median] ?? null,
        text,
        "lower",
        "median per day",
      );
      // A dispatcher of an older release sends none.
      const slow = totals[high] ?? null;
      return out.value === "No data" || slow === null
        ? out
        : { ...out, percentile: `Median; 85th percentile: ${text(slow)}.` };
    };
    const cost = card(
      "Known cost",
      (t) => t.cost.usd,
      (d) => d.cost.usd,
      dollars,
      "lower",
    );
    const { sessions, sessions_with_cost: known } = before.cost;
    // A cost compared with a lower bound says so.
    if (cost.way && known < sessions) {
      cost.change += ` Then it was known for ${number(known)} of ${number(sessions)} sessions.`;
    }
    return [
      card("Merged", (t) => t.merged, (d) => d.merged, number, "higher"),
      card("Handed over", (t) => t.handovers, (d) => d.handovers, number, "lower"),
      time(timeNames.lead, "median_lead_seconds", "p85_lead_seconds"),
      ...(splits(totals)
        ? [
            time(timeNames.wait, "median_waited_for_start_seconds", "p85_waited_for_start_seconds"),
            time(timeNames.delivery, "median_start_to_merged_seconds", "p85_start_to_merged_seconds"),
          ]
        : []),
      cost,
    ];
  });
  protected readonly labels = computed(
    () => this.figures()?.trends.days.map((d) => shortDay(d.day)) ?? [],
  );
  protected readonly deliveries = computed(() => {
    const days = this.figures()?.trends.days ?? [];
    return [
      { label: "Merged", values: days.map((d) => d.merged) },
      { label: "Handed over", values: days.map((d) => d.handovers) },
    ];
  });
  protected readonly costs = computed(() => [
    {
      label: "Known cost",
      // The dispatcher sums without rounding; a chart shows whole cents.
      values: this.figures()?.trends.days.map((d) => cents(d.cost.usd)) ?? [],
    },
  ]);
  protected readonly times = computed(() => {
    const days = this.figures()?.trends.days ?? [];
    return [
      { label: "Working", values: days.map((d) => hours(d.working_seconds)) },
      { label: "Waiting", values: days.map((d) => hours(d.waiting_seconds)) },
    ];
  });
  protected readonly use = computed(() => {
    const trends = this.figures()?.trends;
    return (trends?.workers ?? []).map((worker) => ({
      label: `${worker.user} / ${worker.name}`,
      values: shares(worker, trends!.read_at),
    }));
  });
  protected period(days: string): void {
    void this.router.navigate([], {
      queryParams: { days: days === String(periods[0]) ? null : Number(days) },
      queryParamsHandling: "merge",
    });
  }

  private async get<T>(
    path: string,
    query: Record<string, string>,
    repo: string,
    signal: AbortSignal,
  ): Promise<T> {
    const named: Record<string, string> = repo ? { repo } : {};
    const response = await this.api.get(
      `${path}?${new URLSearchParams({ ...query, ...named })}`,
      signal,
    );
    if (!response.ok) {
      throw new Error(`${path}: ${response.status}`);
    }
    return (await response.json()) as T;
  }

  private async read(
    current: Range,
    before: Range,
    repo: string,
    signal: AbortSignal,
  ): Promise<Figures> {
    const zone = browserZone();
    const [trends, totals, earlier] = await Promise.all([
      this.get<ReadTrends>(
        "/v1/trends",
        { ...current, time_zone: zone },
        repo,
        signal,
      ),
      this.get<ReadTotals>("/v1/totals", current, repo, signal),
      this.get<ReadTotals>("/v1/totals", before, repo, signal),
    ]);
    if (!signal.aborted && !repo) {
      this.seen.set(trends.repos.map((r) => r.repo));
    }
    return { trends, totals, before: earlier };
  }
}
