import { ChangeDetectionStrategy, Component, computed, input } from '@angular/core';
import type { ReadSettingItems, ReadSettingSessions } from '../data/read-setting-figures';
import { decimal, dollars, number, percent } from '../room/format';

const noData = 'No data';

const shown = (value: number | null, write: (value: number) => string) =>
  value === null ? noData : write(value);

const knownFor = (text: string, known: number, of: number) =>
  text === noData ? text : `${text} (known for ${number(known)} of ${number(of)} sessions)`;

const whole = (value: number) => decimal(value, 0);

/**
 * The figures by the values of a setting, as the dispatcher answers them: one row per value, and
 * one per value and role. It judges no value.
 */
@Component({
  selector: 'app-setting-tables',
  changeDetection: ChangeDetectionStrategy.OnPush,
  styles: `
    :host {
      display: block;
      min-width: 0;
    }
    /* A table wider than the window scrolls in itself, also with the keyboard. */
    .scroll {
      overflow-x: auto;
    }
    table {
      width: 100%;
      border-collapse: collapse;
    }
    th,
    td {
      padding: var(--h-space-2);
      border-bottom: 1px solid var(--h-border-panel);
      text-align: left;
      vertical-align: top;
    }
    .little {
      display: block;
      font-weight: normal;
      color: var(--h-text-muted-color);
    }
  `,
  template: `
    @if (items().length) {
      <h2 id="by-value">By value</h2>
      <div class="scroll" role="region" aria-labelledby="by-value" tabindex="0">
        <table aria-labelledby="by-value">
          <thead>
            <tr>
              @for (title of itemTitles; track title) {
                <th scope="col">{{ title }}</th>
              }
            </tr>
          </thead>
          <tbody>
            @for (row of itemRows(); track row.value) {
              <tr [attr.data-value]="row.value">
                <th scope="row">
                  {{ row.value }}
                  @if (row.little) {
                    <span class="little">Too few items to compare</span>
                  }
                </th>
                @for (cell of row.cells; track $index) {
                  <td>{{ cell }}</td>
                }
              </tr>
            }
          </tbody>
        </table>
      </div>
    }
    @if (sessions().length) {
      <h2 id="by-role">By value and role</h2>
      <div class="scroll" role="region" aria-labelledby="by-role" tabindex="0">
        <table aria-labelledby="by-role">
          <thead>
            <tr>
              @for (title of sessionTitles; track title) {
                <th scope="col">{{ title }}</th>
              }
            </tr>
          </thead>
          <tbody>
            @for (row of sessionRows(); track row.key) {
              <tr [attr.data-value]="row.value" [attr.data-role]="row.role">
                <th scope="row">{{ row.value }}</th>
                <td>{{ row.role }}</td>
                @for (cell of row.cells; track $index) {
                  <td>{{ cell }}</td>
                }
              </tr>
            }
          </tbody>
        </table>
      </div>
    }
  `,
})
export class SettingTables {
  readonly items = input.required<ReadSettingItems[]>();
  readonly sessions = input.required<ReadSettingSessions[]>();

  protected readonly itemTitles = [
    'Value',
    'Items',
    'Merged items',
    'Cost per merged item',
    'Handover rate',
    'Review rounds per item',
  ];
  protected readonly sessionTitles = [
    'Value',
    'Role',
    'Sessions',
    'Mean start tokens',
    'Cache write tokens per session',
    'Cache read tokens per session',
    'Cost per session',
  ];

  protected readonly itemRows = computed(() =>
    this.items().map((i) => ({
      value: i.value,
      little: i.says_little,
      cells: [
        number(i.items),
        number(i.merged_items),
        knownFor(
          shown(i.cost_usd_per_merged_item, dollars),
          i.cost_per_merged_item_coverage.known_sessions,
          i.cost_per_merged_item_coverage.sessions,
        ),
        shown(i.handover_rate, percent),
        shown(i.review_rounds_per_item, (v) => decimal(v, 2)),
      ],
    })),
  );

  protected readonly sessionRows = computed(() =>
    this.sessions().map((s) => {
      const mean = (value: number | null, without: number, write: (value: number) => string) =>
        knownFor(shown(value, write), s.sessions - without, s.sessions);
      return {
        key: `${s.value} ${s.role}`,
        value: s.value,
        role: s.role,
        cells: [
          number(s.sessions),
          mean(s.mean_start_tokens, s.sessions_without_start_tokens, whole),
          mean(s.mean_cache_write_tokens, s.sessions_without_cache_write_tokens, whole),
          mean(s.mean_cache_read_tokens, s.sessions_without_cache_read_tokens, whole),
          mean(s.mean_cost_usd, s.sessions_without_cost, dollars),
        ],
      };
    }),
  );
}
