import { ChangeDetectionStrategy, Component, input } from "@angular/core";
import { HxStatCard } from "@gravionlabs/helix-ui";
import { dollars, number } from "../room/format";
import { span } from "../room/time";
import { itemText } from "./item-text";
import type { summary } from "./summary";

/** The figures of the item. */
@Component({
  selector: "app-item-summary",
  imports: [HxStatCard],
  changeDetection: ChangeDetectionStrategy.OnPush,
  styles: [
    itemText,
    `
      :host {
        display: block;
      }
      .summary {
        display: grid;
        grid-template-columns: repeat(auto-fit, minmax(min(10rem, 100%), 1fr));
        gap: 1rem;
        margin-bottom: 1rem;
      }
    `,
  ],
  template: `
    <section class="summary" aria-label="Summary">
      <hx-stat-card label="Known cost" [value]="money(totals().costUsd)">
        <p class="more">
          known for {{ number(totals().sessionsWithCost) }} of
          {{ number(totals().sessionsEnded) }} sessions
        </p>
      </hx-stat-card>
      <hx-stat-card label="Wait time" [value]="length(totals().waitMs)">
        <p class="more">until the first session</p>
      </hx-stat-card>
      <hx-stat-card label="Time worked" [value]="length(totals().workedMs)" />
      <hx-stat-card label="Later waits" [value]="length(totals().laterWaitsMs)">
        <p class="more">after the first session</p>
      </hx-stat-card>
      <hx-stat-card label="Sessions" [value]="number(totals().sessions)">
        <p class="more">{{ perRole(totals().roles) }}</p>
      </hx-stat-card>
      <hx-stat-card
        label="Review rounds"
        [value]="number(totals().reviewRounds)"
      />
    </section>
  `,
})
export class ItemSummary {
  readonly totals = input.required<ReturnType<typeof summary>>();

  protected readonly number = number;

  protected money(usd: number | undefined): string {
    return usd === undefined ? "unknown" : dollars(usd);
  }

  protected length(ms: number): string {
    return span(0, ms);
  }

  protected perRole(roles: { role: string; sessions: number }[]): string {
    return (
      roles.map((r) => `${number(r.sessions)} ${r.role}`).join(" · ") ||
      "none yet"
    );
  }
}
