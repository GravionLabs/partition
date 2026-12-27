import { ChangeDetectionStrategy, Component, computed, input } from "@angular/core";
import type { ReadItemTrain } from "../data/read";
import { number } from "../room/format";

/** Which merge train the item is on, or why it is on none, with the run of CI of the train. */
@Component({
  selector: "app-item-train",
  changeDetection: ChangeDetectionStrategy.OnPush,
  styles: `
    :host {
      display: block;
    }
    p {
      margin: var(--h-space-1) 0 0;
    }
    a {
      margin-left: var(--h-space-2);
      white-space: nowrap;
    }
  `,
  template: `
    <p>
      {{ where() }}
      @if (train().reason; as reason) {
        {{ reason }}
      }
      @if (run(); as url) {
        <a [href]="url" target="_blank" rel="noopener">CI run of the train</a>
      }
    </p>
  `,
})
export class ItemTrain {
  readonly train = input.required<ReadItemTrain>();

  /** The run of CI, only an address of the web. */
  protected readonly run = computed(() => {
    const url = this.train().ci_url;
    return url?.startsWith("https://") ? url : undefined;
  });

  protected readonly where = computed(() => {
    const { base, number: n, state } = this.train();
    const of = base ? ` of ${base}` : "";
    if (state === "waiting") {
      return `Waits for the next merge train${of}.`;
    }
    const train = n ? `merge train ${number(n)}${of}` : "";
    if (state) {
      return `On ${train}, which is ${state}.`;
    }
    if (train) {
      return `On no merge train; it was on ${train}.`;
    }
    return this.train().reason
      ? "On no merge train."
      : "On no merge train yet: it gets on once a merge of it would be made now.";
  });
}
