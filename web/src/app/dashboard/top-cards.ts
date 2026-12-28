import { ChangeDetectionStrategy, Component, input } from '@angular/core';
import { RouterLink } from '@angular/router';
import { HxStatCard } from '@gravionlabs/helix-ui';
import type { ReadReport, ReadTotals, ReadTrends } from '../data/read';
import { counted, type Outcome, periodParams } from '../items/period';
import { type FigureName, FigureHelp } from '../room/figure-help';
import { dollars, number, shortDay } from '../room/format';
import { span } from '../room/time';
import { splits, timeNames } from '../room/times';
import { ChangeLine } from './change-line';
import {
  againstToday,
  type Better,
  courseText,
  judge,
  little,
  littleChange,
  noData,
  type ranges,
  tooFew,
  type Tone,
  type Way,
} from './figures';
import { itemsLink } from './items-link';
import { waitReasons } from './quality';
import { Spark } from './spark';
import type { ItemsLink } from './trend-chart';

export interface Figures {
  trends: ReadTrends;
  totals: ReadTotals;
  before: ReadTotals;
  range: ReturnType<typeof ranges>['current'];
}

interface Card {
  label: FigureName;
  /** Of a time, the median of today; of any other figure, that of the period. */
  value: string;
  /** The median of the period of a time, under that of today. */
  period?: { name: string; value: string };
  /** The change of the period of a time against as many days before. */
  earlier?: { change: string; way?: Way; tone?: Tone };
  /** The 85th percentile of the period of a time. */
  percentile?: string;
  /** The most frequent reasons of the wait, once the report is read. */
  reasons?: string[];
  /** Whether the value is a cost that is a lower bound. */
  lowerBound?: boolean;
  change: string;
  way?: Way;
  tone?: Tone;
  /** The days of the period as a small chart; none without a value on any day. */
  course?: { values: (number | null)[]; text: string };
  /** The items behind a count; a figure without a set of them has none. */
  link?: ItemsLink & { text: string };
}

/** What the cards need besides the figures of the period. */
interface Page {
  days: number;
  repo: string;
  /** The items of the report; null when they are not known. */
  items: ReadReport['items'] | null;
  /** The report of the period; null while it is not read. */
  report: ReadReport | null;
  /** The current day of the browser. */
  today: string;
}

/** The cards of the merged and handed over items, the times and the known cost. */
export function topCards(figures: Figures, page: Page): Card[] {
  const { totals, before, range } = figures;
  const { items, repo, days: length, report, today } = page;
  const past = `the ${number(length)} days before`;
  const dates = figures.trends.days.map((d) => shortDay(d.day));
  const compare = (
    now: number | null,
    then: number | null,
    text: (value: number) => string,
    better: Better,
    colored: boolean,
  ): Pick<Card, "change" | "way" | "tone"> => {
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
    if (little(now, then)) {
      return { change: littleChange(text(now), text(then), past) };
    }
    const few = tooFew(totals, before, text(now), text(then), past);
    if (few) {
      return { change: few };
    }
    const { way, word, tone } = judge(now, then, better, colored);
    return {
      way,
      tone,
      change: `${word}: ${way} ${text(Math.abs(now - then))} from ${text(then)} in ${past}.`,
    };
  };
  const card = (
    label: FigureName,
    pick: (t: ReadTotals) => number | null,
    daily: (day: ReadTrends["days"][number]) => number | null,
    text: (value: number) => string,
    better: Better,
    outcome?: Outcome,
    per = "per day",
    colored = true,
  ): Card => {
    // A period of which nothing is known has no counts either.
    const now = noData(totals) ? null : pick(totals);
    const values = figures.trends.days.map(daily);
    const drawn = now !== null && values.some((v) => v !== null);
    return {
      label,
      value: now === null ? "No data" : text(now),
      ...compare(now, pick(before), text, better, colored),
      course: drawn
        ? { values, text: courseText(`${label} ${per}`, dates, values, text) }
        : undefined,
      ...(outcome &&
        now && {
          link: itemsLink(
            periodParams(range, { repo, outcome }),
            items && counted(items, outcome).length,
            `${label}:`,
          ),
        }),
    };
  };
  const time = (
    label: FigureName,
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
      undefined,
      "median per day",
    );
    const name = `${number(length)} days`;
    const now = againstToday(
      figures.trends.days.map((d) => ({ ...d, value: d[median] ?? null })),
      today,
      { ...totals, value: noData(totals) ? null : (totals[median] ?? null) },
      text,
      name,
    );
    // A dispatcher of an older release sends none.
    const slow = totals[high] ?? null;
    return {
      ...out,
      value: now.value,
      change: now.change,
      way: now.way,
      tone: now.tone,
      period: { name, value: out.value },
      earlier: { change: out.change, way: out.way, tone: out.tone },
      percentile:
        out.value === "No data" || slow === null
          ? undefined
          : `Median; 85th percentile of ${name}: ${text(slow)}.`,
    };
  };
  const cost = card(
    "Known cost",
    (t) => t.cost.usd,
    (d) => d.cost.usd,
    dollars,
    "lower",
    undefined,
    "per day",
    false,
  );
  if (cost.value !== "No data" && totals.cost.sessions_with_cost < totals.cost.sessions) {
    cost.lowerBound = true;
  }
  const wait = () => {
    const out = time(timeNames.wait, "median_waited_for_start_seconds", "p85_waited_for_start_seconds");
    return report && out.period?.value !== "No data" ? { ...out, reasons: waitReasons(report) } : out;
  };
  const { sessions, sessions_with_cost: known } = before.cost;
  // A cost compared with a lower bound says so.
  const compared =
    cost.way || ["Little change", "Too few items"].some((s) => cost.change.startsWith(s));
  if (compared && known < sessions) {
    cost.change += ` Then it was known for ${number(known)} of ${number(sessions)} sessions.`;
  }
  return [
    card("Merged", (t) => t.merged, (d) => d.merged, number, "higher", "merged", "per day", false),
    card("Handed over", (t) => t.handovers, (d) => d.handovers, number, "lower", "handed_over"),
    time(timeNames.lead, "median_lead_seconds", "p85_lead_seconds"),
    ...(splits(totals)
      ? [
          wait(),
          time(timeNames.delivery, "median_start_to_merged_seconds", "p85_start_to_merged_seconds"),
        ]
      : []),
    cost,
  ];
}

@Component({
  selector: 'app-top-cards',
  imports: [ChangeLine, FigureHelp, HxStatCard, RouterLink, Spark],
  changeDetection: ChangeDetectionStrategy.OnPush,
  styles: `
    :host {
      display: block;
      min-width: 0;
      margin-bottom: var(--h-space-4);
    }
    .cards {
      display: grid;
      gap: var(--h-space-4);
      grid-template-columns: repeat(auto-fit, minmax(min(14rem, 100%), 1fr));
    }
    .change,
    .period,
    .earlier,
    .percentile,
    .bound,
    .reasons {
      margin: var(--h-space-3) 0 0;
      font-size: var(--h-font-size-sm);
      overflow-wrap: anywhere;
    }
    .today {
      margin: 0;
      font-size: var(--h-font-size-sm);
      color: var(--h-text-muted-color);
    }
    .period {
      margin-top: var(--h-space-1);
    }
    .reasons {
      margin-top: var(--h-space-2);
    }
    .reasons ul {
      margin: 0;
      padding-left: var(--h-space-5);
    }
    .bound {
      color: var(--h-text-muted-color);
    }
    .open {
      margin: var(--h-space-1) 0 0;
      font-size: var(--h-font-size-sm);
    }
    a {
      color: var(--h-primary-color);
    }
  `,
  template: `
  <div class="cards">
    @for (card of cards(); track card.label) {
      <hx-stat-card [label]="card.label" [value]="card.value">
        <app-figure-help inCard [name]="card.label" />
        @if (card.period; as period) {
          <p class="today">Today</p>
          <p class="period">{{ period.name }}: {{ period.value }}</p>
        }
        <p class="change">
          <app-change-line [change]="card.change" [way]="card.way" [tone]="card.tone" />
        </p>
        @if (details() && card.earlier; as earlier) {
          <p class="earlier">
            {{ card.period?.name }}:
            <app-change-line [change]="earlier.change" [way]="earlier.way" [tone]="earlier.tone" />
          </p>
        }
        @if (details() && card.percentile) {
          <p class="percentile">{{ card.percentile }}</p>
        }
        @if (card.lowerBound) {
          <p class="bound">Lower bound.</p>
        }
        @if (details() && card.reasons?.length) {
          <div class="reasons">
            Most frequent reasons:
            <ul>
              @for (reason of card.reasons; track $index) {
                <li>{{ reason }}</li>
              }
            </ul>
          </div>
        }
        @if (card.course; as course) {
          <app-spark [values]="course.values" [text]="course.text" />
        }
        @if (card.link; as link) {
          <p class="open">
            <a
              routerLink="/items"
              [queryParams]="link.params"
              queryParamsHandling="replace"
              [attr.aria-label]="link.name"
              >{{ link.text }}</a
            >
          </p>
        }
      </hx-stat-card>
    }
  </div>
  `,
})
export class TopCards {
  readonly cards = input.required<Card[]>();
  readonly details = input.required<boolean>();
}
