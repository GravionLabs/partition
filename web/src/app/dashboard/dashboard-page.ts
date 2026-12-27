import {
  ChangeDetectionStrategy,
  Component,
  computed,
  inject,
  signal,
} from "@angular/core";
import { toSignal } from "@angular/core/rxjs-interop";
import { ActivatedRoute, type Params, Router, RouterLink } from "@angular/router";
import {
  HxEmptyState,
  HxPageHeader,
  HxSkeleton,
  HxSwitch,
} from "@gravionlabs/helix-ui";
import { map } from "rxjs";
import { Api } from "../data/api";
import { injectPolled } from "../data/poll";
import type { ReadReport, ReadTotals, ReadTrends } from "../data/read";
import {
  counted,
  dayRange,
  type Outcome,
  periodParams,
} from "../items/period";
import { Ago } from "../room/ago";
import { browserZone, dollars, number, shortDay } from "../room/format";
import { injectNow, injectRepoFilter } from "../room/page";
import { FilterSelect } from "../room/filter-select";
import { RepoFilter } from "../room/repo-filter";
import { readEvery } from "../room/today";
import { injectDetails } from "./details";
import { FigureSection } from "./figure-section";
import { type Days, periods, quiet, ranges, shares } from "./figures";
import { itemsLink } from "./items-link";
import { type Figures, topCards, TopCards } from "./top-cards";
import { disturbances, type Figure, quality, releaseCards } from "./quality";
import { ReleaseSection } from "./release-section";
import { RepoTable } from "./repo-table";
import { StatusSection } from "./status-section";
import { TargetSection } from "./target-section";
import { targetCards } from "./targets";
import { type ItemsLink, TrendChart } from "./trend-chart";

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
    HxEmptyState,
    HxPageHeader,
    HxSkeleton,
      HxSwitch,
    FilterSelect,
    ReleaseSection,
    RepoFilter,
    RepoTable,
    RouterLink,
    StatusSection,
    TargetSection,
    TopCards,
    TrendChart,
  ],
  changeDetection: ChangeDetectionStrategy.OnPush,
  styles: `
    :host {
      display: block;
      min-width: 0;
      /* Low cards, so that a wide window has all figures up to Disturbances. */
      --h-card-body-padding: var(--h-space-3) var(--h-space-5);
    }
    .cards,
    .charts {
      display: grid;
      gap: 1rem;
      margin-bottom: var(--h-space-4);
    }
    .cards {
      grid-template-columns: repeat(auto-fit, minmax(min(14rem, 100%), 1fr));
    }
    .charts {
      grid-template-columns: repeat(auto-fit, minmax(min(30rem, 100%), 1fr));
    }
    .details {
      display: inline-flex;
      align-items: center;
      gap: var(--h-space-2);
      cursor: pointer;
    }
    h2 {
      font-size: 1.125rem;
    }
    .note {
      margin-block: 0 var(--h-space-4);
    }
    a {
      color: var(--h-primary-color);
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
        <label class="details">
          <input
            hx-switch
            type="checkbox"
            role="switch"
            name="details"
            [checked]="details.on()"
            (change)="details.set($any($event.target).checked)"
          />
          Details
        </label>
      </div>
    </hx-page-header>
    <app-status-section
      [repo]="filter.repo()"
      [targets]="reportTargets()"
      [reportFailed]="reportFailed()"
    />
    @if (failed()) {
      <p role="alert">
        The figures could not be read. They are asked for again every minute.
      </p>
    }
    @if (figures(); as f) {
      @if (nothing() === "empty") {
        <!-- Stands where the charts and the table would. -->
        <div role="status">
          <hx-empty-state
            icon="pi pi-chart-line"
            [title]="
              filter.repo()
                ? 'Nothing happened for ' + filter.repo() + ' in these ' + number(days()) + ' days: none of its items was open and no session ran for it.'
                : 'Nothing happened in these ' + number(days()) + ' days: no item was open and no session ran.'
            "
          />
        </div>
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
      @if (targets().length) {
        <app-target-section [targets]="targets()" />
      }
      <app-top-cards [cards]="cards()" [details]="details.on()" />
      <p class="note">
        {{ note() }} Figures from
        <app-ago [at]="oldest()" [now]="now()" />
      </p>
      @if (reportFailed()) {
        <p role="alert">
          The figures of quality and disturbances could not be read. They are
          asked for again every minute.
        </p>
      }
      @if (sections(); as s) {
        <app-figure-section heading="Quality" [figures]="s.quality" [details]="details.on()" />
        <app-figure-section
          heading="Disturbances"
          [figures]="s.disturbances"
          [details]="details.on()"
        />
        @if (s.releases; as releases) {
          <app-release-section
            [releases]="releases"
            [days]="days()"
            [now]="now()"
            [details]="details.on()"
          />
        }
      } @else if (!reportFailed()) {
        <div class="cards" role="status">
          <span class="sr-only">Reading quality and disturbances…</span>
          @for (card of [1, 2, 3]; track card) {
            <hx-skeleton height="8rem" />
          }
        </div>
      }
      @if (nothing() !== "empty") {
        <p>
          <a
            routerLink="/items"
            [queryParams]="periodItems()"
            queryParamsHandling="replace"
            >Items of the period</a
          >
        </p>
      }
      @if (nothing() !== "empty") {
        <div class="charts">
          <app-trend-chart
            heading="Merged and handed over per day (items)"
            unit="items"
            [days]="labels()"
            [series]="deliveries()"
            [dayLinks]="dayLinks()"
          />
          <app-trend-chart
            heading="Known cost per day (USD)"
            unit="USD"
            type="bar"
            [format]="dollars"
            [days]="labels()"
            [series]="costs()"
            [dayLinks]="dayLinks()"
          />
          <app-trend-chart
            heading="Working and waiting time per day (hours)"
            unit="hours"
            [days]="labels()"
            [series]="times()"
            [dayLinks]="dayLinks()"
          />
          @if (use().length) {
            <app-trend-chart
              heading="Share of slots in use per worker (percent, estimate)"
              unit="percent"
              missing="no session"
              [days]="labels()"
              [series]="use()"
              [dayLinks]="dayLinks()"
            />
          }
        </div>
        @if (f.trends.repos.length) {
          <h2>Per repository</h2>
          <app-repo-table
            [rows]="f.trends.repos"
            [range]="f.range"
            [items]="items()"
          />
        }
      }
    } @else if (!failed()) {
      <div class="cards" role="status">
        <span class="sr-only">Reading the figures…</span>
        @for (card of [1, 2, 3, 4, 5, 6]; track card) {
          <hx-skeleton height="8rem" />
        }
      </div>
      <hx-skeleton height="16rem" />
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
  protected readonly details = injectDetails();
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
  private readonly report = injectPolled<{
    now: ReadReport;
    before: ReadReport;
    range: Range;
  }>(
    readEvery,
    () => {
      const days = this.days();
      const repo = this.filter.repo();
      const { current, before } = ranges(Date.now(), days);
      return {
        key: `${current.since} ${days} ${repo}`,
        read: async (signal) => {
          // The same periods as for the other figures, so that the dispatcher reads each once.
          const [now, then] = await Promise.all(
            [current, before].map((range) =>
              this.get<ReadReport>("/v1/report", range, repo, signal),
            ),
          );
          return { now, before: then, range: current };
        },
      };
    },
  );
  protected readonly reportFailed = this.report.failed;
  /** The items of the period; null when they could not be read, and the links name no number. */
  protected readonly items = computed(() =>
    this.reportFailed() ? null : (this.report.value()?.now.items ?? null),
  );
  /** The targets come with the report, so they are those of its period and repository. */
  protected readonly reportTargets = computed(() => {
    const report = this.report.value();
    return report ? targetCards(report.now) : null;
  });
  protected readonly targets = computed(() => this.reportTargets() ?? []);
  protected readonly sections = computed(() => {
    const report = this.report.value();
    if (!report) {
      return null;
    }
    const days = this.days();
    const repo = this.filter.repo();
    const linked = (figures: Figure[]) =>
      figures.map((figure) => {
        const { outcome, label } = figure;
        const items = outcome
          ? counted(report.now.items, outcome).length
          : 0;
        return items
          ? {
              ...figure,
              link: itemsLink(
                periodParams(report.range, { repo, outcome }),
                items,
                `${label}:`,
              ),
            }
          : figure;
      });
    return {
      quality: linked(quality(report.now, report.before, days)),
      disturbances: linked(disturbances(report.now, report.before, days)),
      // A dispatcher of an older release sends none.
      releases: report.now.releases && {
        figures: releaseCards(report.now, report.before, days),
        ended: report.now.releases,
      },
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
      `worker${only}. Today counts up to when the figures were read.`
    );
  });
  /** When the oldest figures on the page were read: the dispatcher may give ones it kept. */
  protected readonly oldest = computed(() => {
    const figures = this.figures();
    if (!figures) {
      return "";
    }
    const report = this.report.value();
    return [
      figures.trends,
      figures.totals,
      figures.before,
      ...(report ? [report.now, report.before] : []),
    ]
      .map((answer) => answer.read_at)
      .reduce((a, b) => (Date.parse(b) < Date.parse(a) ? b : a));
  });
  protected readonly cards = computed(() => {
    const figures = this.figures();
    return figures
      ? topCards(figures, {
          days: this.days(),
          repo: this.filter.repo(),
          items: this.items(),
          report: this.report.value()?.now ?? null,
        })
      : [];
  });
  protected readonly labels = computed(
    () => this.figures()?.trends.days.map((d) => shortDay(d.day)) ?? [],
  );
  /** The address of all items of the period. */
  protected readonly periodItems = computed<Params>(() => {
    const range = this.figures()?.range;
    return range ? periodParams(range, { repo: this.filter.repo() }) : {};
  });
  /** A day leads to the items of it: the report of that day alone. */
  protected readonly dayLinks = computed<ItemsLink[]>(() =>
    (this.figures()?.trends.days ?? []).map((d) => ({
      params: periodParams(dayRange(d.day), { repo: this.filter.repo() }),
      name: `Items of ${shortDay(d.day)}`,
    })),
  );
  protected readonly deliveries = computed(() => {
    const figures = this.figures();
    const days = figures?.trends.days ?? [];
    const items = this.items();
    const repo = this.filter.repo();
    // A count of a day is listed from the whole period, as it was counted there: a merge taken
    // back later in the period counts on no day.
    const links = (label: string, outcome: Outcome, values: number[]) =>
      days.map((d, at) =>
        values[at]
          ? itemsLink(
              periodParams(figures!.range, { repo, outcome, day: d.day }),
              items && counted(items, outcome, d.day).length,
              // The figure is all the cell shows, so the name has it too, as in the table per repository.
              `${shortDay(d.day)}: ${number(values[at])} ${label.toLowerCase()},`,
            )
          : null,
      );
    const merged = days.map((d) => d.merged);
    const handovers = days.map((d) => d.handovers);
    return [
      {
        label: "Merged",
        values: merged,
        links: links("Merged", "merged", merged),
      },
      {
        label: "Handed over",
        values: handovers,
        links: links("Handed over", "handed_over", handovers),
      },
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
    return { trends, totals, before: earlier, range: current };
  }
}
