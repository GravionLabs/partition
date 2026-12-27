import { ChangeDetectionStrategy, Component, input } from "@angular/core";
import { HxTag } from "@gravionlabs/helix-ui";
import type { ReadItem } from "../data/read";
import { number } from "../room/format";
import { ItemTrain } from "./item-train";

/** What the item is, as a row of tags. */
@Component({
  selector: "app-item-facts",
  imports: [HxTag, ItemTrain],
  host: { class: "facts" },
  changeDetection: ChangeDetectionStrategy.OnPush,
  styles: `
    :host {
      display: flex;
      flex-wrap: wrap;
      gap: var(--h-space-2);
      margin: 0 0 var(--h-space-3);
    }
    app-item-train {
      flex-basis: 100%;
    }
  `,
  template: `
    <hx-tag severity="secondary" [value]="name()" />
    @if (item(); as item) {
      <hx-tag severity="secondary" [value]="'step ' + item.step" />
      <hx-tag
        severity="secondary"
        [value]="'flow ' + item.flow.name + ' v' + item.flow.version"
      />
      <hx-tag
        [severity]="item.priority === 'high' ? 'warn' : 'secondary'"
        [value]="priorityWords(item.priority)"
      />
      <hx-tag severity="secondary" [value]="used(item)" />
      @if (item.train; as train) {
        <app-item-train [train]="train" />
      }
    }
  `,
})
export class ItemFacts {
  /** The repository and number of the item. */
  readonly name = input.required<string>();
  readonly item = input<ReadItem>();

  protected priorityWords(priority: "high" | "low" | undefined): string {
    const name = priority ?? "normal";
    return `${name[0].toUpperCase()}${name.slice(1)} priority`;
  }

  protected used(item: ReadItem): string {
    const budget = item.budget ? ` of ${number(item.budget)}` : "";
    const reviews = item.flow.name === "default" ? ", reviews not counted" : "";
    return `${number(item.sessions_used)}${budget} sessions used${reviews}`;
  }
}
