import {
  ChangeDetectionStrategy,
  Component,
  computed,
  input,
  TemplateRef,
} from "@angular/core";
import { NgTemplateOutlet } from "@angular/common";
import { HxMessage } from "@gravionlabs/helix-ui";
import type { ReadItem } from "../data/read";
import { HandoverHelp } from "../handover-help";
import { Ago } from "../room/ago";
import { handover, More, Prose } from "../room/reason";
import { itemText } from "./item-text";

/** Why a handed-over item needs a person, and what they can do. */
@Component({
  selector: "app-item-handover",
  imports: [Ago, HandoverHelp, HxMessage, More, NgTemplateOutlet, Prose],
  changeDetection: ChangeDetectionStrategy.OnPush,
  styles: [
    itemText,
    `
      /* Keeps its margins: they would collapse beside the timeline, but not in the column of the flow. */
      :host {
        display: flow-root;
      }
      .needs {
        display: block;
        margin-block: var(--h-space-4);
      }
      .solve {
        display: flex;
        flex-wrap: wrap;
        align-items: center;
        gap: var(--h-space-2);
        margin-block: var(--h-space-2);
      }
      .solve:empty {
        display: none;
      }
    `,
  ],
  template: `
    <!-- The banner of the guide. Not live: its age would be read again with every minute. -->
    <hx-message class="needs" severity="warn" icon="pi pi-user" aria-live="off">
      <p>
        <strong>Needs you.</strong>&ngsp;<app-prose [text]="reason().line" />
        @if (item().handover_since; as since) {
          &ngsp;·&ngsp;<app-ago [at]="since" [now]="now()" />
        }
      </p>
      @if (reason().detail; as detail) {
        <app-more [text]="detail" />
      }
      @if (solving(); as solving) {
        <div class="solve"><ng-container [ngTemplateOutlet]="solving" /></div>
      }
      <app-handover-help [code]="item().handover_code" />
    </hx-message>
    @if (byPerson()) {
      <p>A person merged it after the handover.</p>
    }
  `,
})
export class ItemHandover {
  readonly item = input.required<ReadItem>();
  readonly now = input.required<number>();
  readonly byPerson = input.required<boolean>();
  /** The button that solves the handover. */
  readonly solving = input<TemplateRef<unknown>>();

  protected readonly reason = computed(() =>
    handover(this.item().handover_code, this.item().handover_reason),
  );
}
