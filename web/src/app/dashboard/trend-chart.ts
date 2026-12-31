import {
  ChangeDetectionStrategy,
  Component,
  computed,
  ElementRef,
  inject,
  input,
} from '@angular/core';
import { type Params, Router, RouterLink } from '@angular/router';
import { HxChart } from '@gravionlabs/helix-ui/chart';
import { figureLocale, number } from '../room/format';

/** A link to the items behind a day or a count; `name` is how a screen reader names it. */
export interface ItemsLink {
  params: Params;
  name: string;
}

export interface Series {
  label: string;
  values: (number | null)[];
  /** Per day the items the value counts; null or none where it has no set of them. */
  links?: (ItemsLink | null)[];
}

/** Besides its color, each line of a chart has its own dashes and point shape. */
const dashes = [[], [6, 4], [2, 3], [10, 3, 2, 3]];
const points = ['circle', 'triangle', 'rect', 'rectRot', 'star', 'cross'];

/**
 * One figure per day, as a chart and, for keyboard and screen reader, as a table. A day of both
 * leads to its items.
 */
@Component({
  selector: 'app-trend-chart',
  imports: [HxChart, RouterLink],
  changeDetection: ChangeDetectionStrategy.OnPush,
  styles: `
    :host {
      display: block;
      min-width: 0;
    }
    h2 {
      margin: 0 0 0.5rem;
      font-size: var(--h-font-size-lg);
    }
    .read {
      position: absolute;
      width: 1px;
      height: 1px;
      overflow: hidden;
      clip-path: inset(50%);
      white-space: nowrap;
    }
    summary {
      margin-top: 0.5rem;
      cursor: pointer;
    }
    .values {
      max-height: 20rem;
      overflow: auto;
    }
    table {
      width: 100%;
      border-collapse: collapse;
    }
    th,
    td {
      padding: 0.25rem 0.5rem;
      text-align: right;
      border-bottom: 1px solid var(--h-content-border-color);
      overflow-wrap: anywhere;
    }
    th:first-child {
      text-align: left;
    }
    a {
      color: var(--h-primary-color);
      text-decoration: underline;
    }
  `,
  template: `
    <h2>{{ heading() }}</h2>
    <hx-chart
      [type]="type()"
      [data]="data()"
      [options]="options()"
      height="16rem"
      [ariaLabel]="heading()"
      (dataSelect)="pick($any($event))"
    />
    <details>
      <summary>Values of {{ heading() }}</summary>
      <div class="values" tabindex="0" role="region" [attr.aria-label]="'Table of ' + heading()">
        <table>
          <caption class="read">
            {{
              heading()
            }}
          </caption>
          <thead>
            <tr>
              <th scope="col">Day</th>
              @for (line of series(); track $index) {
                <th scope="col">{{ line.label }}</th>
              }
            </tr>
          </thead>
          <tbody>
            @for (day of days(); track day; let at = $index) {
              <tr>
                <th scope="row">
                  @if (dayLinks()[at]; as link) {
                    <a
                      routerLink="/items"
                      [queryParams]="link.params"
                      queryParamsHandling="replace"
                      [attr.aria-label]="link.name"
                      >{{ day }}</a
                    >
                  } @else {
                    {{ day }}
                  }
                </th>
                @for (line of series(); track $index) {
                  <td>
                    @if (line.links?.[at]; as link) {
                      <a
                        routerLink="/items"
                        [queryParams]="link.params"
                        queryParamsHandling="replace"
                        [attr.aria-label]="link.name"
                        >{{ text(line.values[at]) }}</a
                      >
                    } @else {
                      {{ text(line.values[at]) }}
                    }
                  </td>
                }
              </tr>
            }
          </tbody>
        </table>
      </div>
    </details>
  `,
})
export class TrendChart {
  /** What is shown and in which unit. */
  readonly heading = input.required<string>();
  readonly unit = input.required<string>();
  readonly days = input.required<string[]>();
  readonly series = input.required<Series[]>();
  /** Per day the items of it. */
  readonly dayLinks = input<ItemsLink[]>([]);
  readonly type = input<'line' | 'bar'>('line');
  /** How a table writes a value. */
  readonly format = input<(value: number) => string>(number);
  /** What a table says where there is no value. */
  readonly missing = input('missing');

  private readonly host: HTMLElement = inject(ElementRef).nativeElement;
  private readonly router = inject(Router);

  /**
   * hx-chart themes no axis title. chart.js calls this on every update, and hx-chart updates the
   * chart when the theme changes.
   */
  private readonly titleColor = (): string =>
    getComputedStyle(this.host).getPropertyValue('--h-text-muted-color').trim();

  protected readonly data = computed(() => ({
    labels: this.days(),
    // No colors: hx-chart takes them from the theme.
    datasets: this.series().map((line, at) => ({
      label: line.label,
      data: line.values,
      borderWidth: 2,
      borderDash: dashes[at % dashes.length],
      pointStyle: points[at % points.length],
      // Smaller where the days of a long period stand close.
      pointRadius: this.days().length > 31 ? 2 : 4,
    })),
  }));
  protected readonly options = computed(() => ({
    animation: false,
    // The ticks and the values of the tooltips.
    locale: figureLocale(),
    scales: {
      y: {
        beginAtZero: true,
        title: { display: true, text: this.unit(), color: this.titleColor },
      },
    },
    plugins: { legend: { labels: { usePointStyle: true } } },
  }));

  /** A point of the chart leads where its value in the table does, else to the items of the day. */
  protected pick({ element }: { element: { datasetIndex: number; index: number } }): void {
    const link =
      this.series()[element.datasetIndex]?.links?.[element.index] ?? this.dayLinks()[element.index];
    if (link) {
      void this.router.navigate(['/items'], {
        queryParams: link.params,
        queryParamsHandling: 'replace',
      });
    }
  }

  protected text(value: number | null): string {
    return value === null ? this.missing() : this.format()(value);
  }
}
