import { ChangeDetectionStrategy, Component, computed, input } from '@angular/core';
import { HxChart } from '@gravionlabs/helix-ui/chart';
import { figureLocale } from '../room/format';

/**
 * The course of a figure over the days of a period as a small line without axes. The chart is an
 * image; `text` says for a screen reader what it shows.
 */
@Component({
  selector: 'app-spark',
  imports: [HxChart],
  changeDetection: ChangeDetectionStrategy.OnPush,
  styles: `
    :host {
      display: block;
      min-width: 0;
      margin-top: var(--h-space-3);
    }
  `,
  template: `<hx-chart type="line" [data]="data()" [options]="options()" height="3rem" [ariaLabel]="text()" />`,
})
export class Spark {
  readonly values = input.required<(number | null)[]>();
  readonly text = input.required<string>();

  protected readonly data = computed(() => {
    const values = this.values();
    return {
      labels: values.map((_, at) => String(at)),
      datasets: [
        {
          data: values,
          borderWidth: 2,
          // A day between two without a value has no line, so it gets a point.
          pointRadius: values.map((v, at) =>
            v !== null && (values[at - 1] ?? null) === null && (values[at + 1] ?? null) === null
              ? 2
              : 0,
          ),
        },
      ],
    };
  });
  protected readonly options = computed(() => ({
    animation: false,
    // Without it chart.js writes numbers in the language of the browser.
    locale: figureLocale(),
    events: [],
    layout: { padding: 3 },
    scales: { x: { display: false }, y: { display: false, beginAtZero: true } },
    plugins: { legend: { display: false }, tooltip: { enabled: false } },
  }));
}
