import {
  ChangeDetectionStrategy,
  Component,
  computed,
  input,
  output,
  viewChild,
} from "@angular/core";
import { HxButton } from "@gravionlabs/helix-ui";
import type { ReadItem } from "../data/read";
import { GiveBack } from "./give-back";
import { HandOver } from "./hand-over";
import { logSearch } from "./logs";

/**
 * The one place for the actions of the item: a later one, such as the approval of #384, is added
 * here, and gets its place in the choice of the main action (`main`).
 */
@Component({
  selector: "app-item-actions",
  imports: [GiveBack, HandOver, HxButton],
  changeDetection: ChangeDetectionStrategy.OnPush,
  styles: `
    :host {
      display: flex;
      flex-wrap: wrap;
      align-items: center;
      gap: var(--h-space-2);
    }
    a[hx-button] {
      text-decoration: none;
    }
    /* Their buttons stand in the row of actions, and what they answer below it. */
    app-hand-over,
    app-give-back {
      display: contents;
    }
    :host ::ng-deep [role="status"] {
      flex: 1 0 100%;
      order: 1;
      margin: 0;
    }
    /* Out of the flow while it says nothing, so that it takes no gap; it stays a live region. */
    :host ::ng-deep [role="status"]:empty {
      position: absolute;
    }
  `,
  template: `
    @for (key of [ref().repo + "#" + ref().number]; track key) {
      <app-hand-over [item]="item()" (takenOver)="takenOver.emit(key)" />
    }
    @if (poimen(); as link) {
      <a
        hx-button
        [variant]="main() === 'poimen' ? 'filled' : 'outlined'"
        [severity]="main() === 'poimen' ? 'primary' : 'secondary'"
        [href]="link"
        [attr.aria-label]="
          'Open in poimen: ' + ref().repo + ' #' + ref().number
        "
        >Open in poimen</a
      >
    }
    @for (key of [ref().repo + "#" + ref().number]; track key) {
      <app-give-back [item]="stored()" />
    }
    @if (itemLogs(); as link) {
      <a
        hx-button
        variant="outlined"
        severity="secondary"
        [href]="link"
        target="_blank"
        rel="noopener noreferrer"
        [attr.aria-label]="
          'Open logs of ' + ref().repo + ' #' + ref().number
        "
        >Open logs</a
      >
    }
    @if (item()?.pull; as pull) {
      <a
        hx-button
        [variant]="main() === 'pull' ? 'filled' : 'outlined'"
        [severity]="main() === 'pull' ? 'primary' : 'secondary'"
        [href]="pullUrl(pull)"
        target="_blank"
        rel="noopener noreferrer"
        >Open pull request #{{ pull }}</a
      >
    }
    <a
      hx-button
      [variant]="main() === 'issue' ? 'filled' : 'outlined'"
      [severity]="main() === 'issue' ? 'primary' : 'secondary'"
      [href]="issueUrl()"
      target="_blank"
      rel="noopener noreferrer"
      >Open issue</a
    >
  `,
})
export class ItemActions {
  /** The repository and number of the item. */
  readonly ref = input.required<{ repo: string; number: number }>();
  /** The item as the page shows it. */
  readonly item = input<ReadItem>();
  /** The item as the state has it. */
  readonly stored = input<ReadItem>();
  readonly poimen = input<string>();
  /** The address of the log viewer, when the dispatcher has one. */
  readonly logViewer = input<string>();
  /** The `repo#number` of the item the person took over. */
  readonly takenOver = output<string>();

  protected readonly itemLogs = computed(() => {
    const viewer = this.logViewer();
    const { repo, number } = this.ref();
    return viewer && logSearch(viewer, "item", `${repo}#${number}`);
  });
  private readonly handOver = viewChild(HandOver);
  /** The one main action, by the state of the item. */
  protected readonly main = computed(() => {
    if (this.handOver()?.shown()) {
      return "hand-over";
    }
    if (this.poimen()) {
      return "poimen";
    }
    return this.item()?.pull ? "pull" : "issue";
  });
  protected readonly issueUrl = computed(
    () => `https://github.com/${this.ref().repo}/issues/${this.ref().number}`,
  );

  protected pullUrl(pull: number): string {
    return `https://github.com/${this.ref().repo}/pull/${pull}`;
  }
}
