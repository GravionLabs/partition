import {
  ChangeDetectionStrategy,
  Component,
  computed,
  input,
  output,
  signal,
  TemplateRef,
  viewChild,
} from "@angular/core";
import { NgTemplateOutlet } from "@angular/common";
import { RouterLink } from "@angular/router";
import { HxButton, HxTooltip } from "@gravionlabs/helix-ui";
import type { ReadItem } from "../data/read";
import type { HandoverAction } from "../room/handover-action";
import { GiveBack } from "./give-back";
import { HandOver } from "./hand-over";
import { Solve } from "./solve";
import { logSearch } from "./logs";

/** What a person has to know before they open poimen: a browser does not say when nothing opens. */
export const poimenHint =
  "poimen has to be installed on this computer: a browser does not say when nothing opens.";

/**
 * The one place for the actions of the item: a later one, such as the approval of #384, is added
 * here, and gets its place in the choice of the main action (`main`). Where the item needs a person
 * (`asks`), the main action is not shown here but by the reason, which takes it from `solving`.
 */
@Component({
  selector: "app-item-actions",
  imports: [GiveBack, HandOver, HxButton, HxTooltip, NgTemplateOutlet, RouterLink, Solve],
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
    app-give-back,
    app-solve {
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
    /* Also beside the reason, where the rules of the host do not reach. */
    .hint {
      flex: 1 0 100%;
      order: 1;
      margin: 0;
      font-size: var(--h-font-size-sm);
    }
    .hint:empty {
      position: absolute;
    }
  `,
  template: `
    @for (key of [ref().repo + "#" + ref().number]; track key) {
      <app-hand-over [item]="item()" (takenOver)="takenOver.emit(key)" />
    }
    <ng-template #stepButton>
      @if (action(); as step) {
        @if (step.kind === "link") {
          <a
            hx-button
            [severity]="main() === 'action' ? 'primary' : 'secondary'"
            [href]="step.href"
            target="_blank"
            rel="noopener noreferrer"
            [attr.aria-label]="step.name"
            >{{ step.label }}</a
          >
        } @else if (step.kind === "entry") {
          <a
            hx-button
            [severity]="main() === 'action' ? 'primary' : 'secondary'"
            [routerLink]="[]"
            queryParamsHandling="preserve"
            [fragment]="step.fragment"
            [attr.aria-label]="step.name"
            (click)="show.emit(step.fragment)"
            >{{ step.label }}</a
          >
        }
      }
    </ng-template>
    <ng-template #poimenButton>
      @if (poimen(); as link) {
        <a
          hx-button
          [severity]="main() === 'poimen' ? 'primary' : 'secondary'"
          [href]="link"
          [hx-tooltip]="hint"
          [attr.aria-label]="
            'Open in poimen: ' + ref().repo + ' #' + ref().number
          "
          (click)="opened.set(link)"
          >Open in poimen</a
        >
        <p class="hint" role="status">{{ opened() === link ? hint : "" }}</p>
      }
    </ng-template>
    <ng-template #pullButton>
      @if (otherPull(); as pull) {
        <a
          hx-button
          [severity]="main() === 'pull' ? 'primary' : 'secondary'"
          [href]="pullUrl(pull)"
          target="_blank"
          rel="noopener noreferrer"
          >Open pull request #{{ pull }}</a
        >
      }
    </ng-template>
    <ng-template #issueButton>
      @if (actionHref() !== issueUrl()) {
        <a
          hx-button
          [severity]="main() === 'issue' ? 'primary' : 'secondary'"
          [href]="issueUrl()"
          target="_blank"
          rel="noopener noreferrer"
          >Open issue</a
        >
      }
    </ng-template>
    <!-- The main action, for the reason why the item needs a person. -->
    <ng-template #solve>
      @switch (main()) {
        @case ("action") {
          <ng-container [ngTemplateOutlet]="stepButton" />
        }
        @case ("give-back") {
          <ng-container [ngTemplateOutlet]="giveBack()?.button() ?? null" />
        }
        @case ("poimen") {
          <ng-container [ngTemplateOutlet]="poimenButton" />
        }
        @case ("pull") {
          <ng-container [ngTemplateOutlet]="pullButton" />
        }
        @case ("issue") {
          <ng-container [ngTemplateOutlet]="issueButton" />
        }
      }
      <ng-container [ngTemplateOutlet]="trier()?.button() ?? null" />
    </ng-template>

    @if (!moved("action")) {
      <ng-container [ngTemplateOutlet]="stepButton" />
    }
    @if (!moved("poimen")) {
      <ng-container [ngTemplateOutlet]="poimenButton" />
    }
    @for (key of [ref().repo + "#" + ref().number]; track key) {
      <app-give-back
        [item]="stored()"
        [main]="main() === 'give-back'"
        [elsewhere]="moved('give-back')"
      />
      <app-solve [item]="stored()" [elsewhere]="asks()" />
    }
    @if (itemLogs(); as link) {
      <a
        hx-button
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
    @if (!moved("pull")) {
      <ng-container [ngTemplateOutlet]="pullButton" />
    }
    @if (!moved("issue")) {
      <ng-container [ngTemplateOutlet]="issueButton" />
    }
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
  /** The step that solves the handover, chosen by its code. */
  readonly action = input<HandoverAction>();
  /** Whether the page says that the item needs a person. */
  readonly asks = input(false);
  /** The fragment of the entry the person asked for with that step. */
  readonly show = output<string>();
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
    const step = this.action();
    if (step?.kind === "give_back") {
      return "give-back";
    }
    if (step && step.kind !== "poimen") {
      return "action";
    }
    if (this.poimen()) {
      return "poimen";
    }
    return this.item()?.pull ? "pull" : "issue";
  });
  protected readonly hint = poimenHint;
  /** The link to poimen the person clicked. */
  protected readonly opened = signal("");
  protected readonly giveBack = viewChild(GiveBack);
  protected readonly trier = viewChild(Solve);
  private readonly solve = viewChild<TemplateRef<unknown>>("solve");
  /** The main action, to stand with the reason; none while the item needs nobody. */
  readonly solving = computed(() =>
    this.asks() && this.main() !== "hand-over" ? this.solve() : undefined,
  );

  /** Whether this action stands with the reason instead of here. */
  protected moved(main: string): boolean {
    return this.asks() && this.main() === main;
  }

  protected readonly issueUrl = computed(
    () => `https://github.com/${this.ref().repo}/issues/${this.ref().number}`,
  );

  protected readonly actionHref = computed(() => {
    const step = this.action();
    return step?.kind === "link" ? step.href : undefined;
  });
  /** The pull request, when the main action does not lead to it already. */
  protected readonly otherPull = computed(() => {
    const pull = this.item()?.pull;
    return pull && this.actionHref() !== this.pullUrl(pull) ? pull : undefined;
  });

  protected pullUrl(pull: number): string {
    return `https://github.com/${this.ref().repo}/pull/${pull}`;
  }
}
