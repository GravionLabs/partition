import {
  afterRenderEffect,
  ChangeDetectionStrategy,
  Component,
  computed,
  DestroyRef,
  effect,
  inject,
  linkedSignal,
  signal,
  untracked,
  viewChild,
} from "@angular/core";
import { toSignal } from "@angular/core/rxjs-interop";
import { ActivatedRoute, Router } from "@angular/router";
import {
  HxPageHeader,
  type HxMenuItem,
} from "@gravionlabs/helix-ui";
import { flowVersion } from "../data/flow-version";
import { injectFlowsPolled } from "../data/flows";
import { StateStore } from "../data/state.store";
import { Me } from "../data/me";
import { PageTitle } from "../page-title";
import { injectNow } from "../room/page";
import { WaitsFor } from "../room/waits-for";
import { poimenLink } from "../room/view";
import {
  handoverAction,
  lastReview,
  lastSession,
} from "../room/handover-action";
import { diagram } from "./diagram";
import { ItemActions } from "./item-actions";
import { ItemEvents } from "./item-events";
import { ItemFacts } from "./item-facts";
import { ItemHandover } from "./item-handover";
import { ItemSteps } from "./item-steps";
import { ItemSummary } from "./item-summary";
import { ItemViews } from "./item-views";
import { itemText } from "./item-text";
import { PriorityChoice } from "./priority";
import { summary } from "./summary";
import { mergedByPerson, steps, timeline } from "./timeline";
import { wayBack } from "./way-back";
import { injectWide } from "./wide";

/** The address of an entry, or of an event folded into one. */
const address = /^(job|event)-\d+$/;

/** Whether a fragment names an entry or event, by its address or by what it is. */
function namesEntry(fragment: string): boolean {
  return address.test(fragment) || fragment === lastReview || fragment === lastSession;
}

/** The page of one item: what it is, where it stands and what happened to it. */
@Component({
  selector: "app-item",
  imports: [
    HxPageHeader,
    ItemActions,
    ItemFacts,
    ItemHandover,
    ItemSteps,
    ItemSummary,
    ItemViews,
    PriorityChoice,
    WaitsFor,
  ],
  providers: [ItemEvents],
  host: { "[class.fills]": "fills()" },
  changeDetection: ChangeDetectionStrategy.OnPush,
  styles: [
    itemText,
    `
      :host {
        display: block;
        overflow-wrap: anywhere;
      }
      /*
       * The frame of the pages gives the page the height the window leaves (pause-frame.ts). With the
       * diagram, what stands above it leaves it the rest; in a low window the page scrolls.
       */
      :host.fills {
        display: flex;
        flex-direction: column;
      }
      :host.fills > * {
        flex: none;
      }
      /* Margins do not collapse in a column of flex: nothing moves when the tab changes. */
      :host.fills > p,
      :host.fills > app-item-handover ::ng-deep > p {
        margin-top: 0;
      }
      :host.fills > app-item-views {
        display: flex;
        flex: 1 0 auto;
        flex-direction: column;
      }
    `,
  ],
  template: `
    @if (history.status() === "none") {
      <hx-page-header title="No such item" />
      <p>There is no item at this address, or you may not see it.</p>
    } @else {
      <hx-page-header
        [title]="item()?.title || '#' + ref().number"
      >
        <app-item-actions
          #actions
          hxPageActions
          class="actions"
          [ref]="ref()"
          [item]="item()"
          [stored]="stored()"
          [poimen]="poimen()"
          [logViewer]="logViewer()"
          [action]="action()"
          [asks]="asks()"
          (show)="show($event)"
          (takenOver)="taken.set($event)"
        />
      </hx-page-header>
      @if (asks()) {
        <app-item-handover
          [item]="item()!"
          [now]="now()"
          [byPerson]="byPerson()"
          [solving]="actions.solving()"
        />
      }
      <app-item-facts [name]="ref().repo + ' #' + ref().number" [item]="item()" />
      @if (totals(); as totals) {
        <app-item-summary [totals]="totals" />
      }
      @for (item of priority(); track item.repo + "#" + item.number) {
        <app-priority [target]="item" tagged />
      }
      @if (item()?.waits_for_blockers; as blockers) {
        <p><app-waits-for [repo]="ref().repo" [blockers]="blockers" /></p>
      }
      @if (!drawn() && !pending() && item()?.step !== "handover" && bar().length) {
        <app-item-steps [bar]="bar()" />
      }
      @if (item()?.step === "merged" && byPerson()) {
        <p>A person merged it after the handover.</p>
      }
      <app-item-views
        [of]="ref().repo + '#' + ref().number"
        [repo]="ref().repo"
        [drawn]="drawn()"
        [view]="view()"
        [pending]="pending()"
        (viewChange)="tab.set($event)"
        [loading]="history.status() === 'loading'"
        [events]="history.events()"
        [entries]="entries()"
        [now]="now()"
        [target]="target()"
        [logViewer]="logViewer()"
        (show)="show($event)"
      />
    }
  `,
})
export class ItemPage {
  protected readonly history = inject(ItemEvents);
  private readonly store = inject(StateStore);
  protected readonly now = injectNow();
  private readonly route = inject(ActivatedRoute);
  private readonly router = inject(Router);
  private readonly params = toSignal(this.route.paramMap, {
    requireSync: true,
  });
  protected readonly fragment = toSignal(this.route.fragment);
  /** The item and address already shown, so what arrives live moves nothing. */
  private shown = "";
  /** Whether the findings were there when it was shown. */
  private reviewed = false;

  protected readonly ref = computed(
    () => ({
      repo: `${this.params().get("owner")}/${this.params().get("name")}`,
      number: Number(this.params().get("number")),
    }),
    { equal: (a, b) => a.repo === b.repo && a.number === b.number },
  );
  /** The item as the state has it. */
  protected readonly stored = computed(() => {
    const { repo, number } = this.ref();
    return this.store
      .state()
      ?.items.find((i) => i.repo === repo && i.number === number);
  });
  /** The item the person took over here, until the state shows its handover. */
  protected readonly taken = signal("");
  /** The item as the page shows it: in handover from the answer of a take-over on. */
  protected readonly item = computed(() => {
    const item = this.stored();
    return item &&
      item.step !== "handover" &&
      this.taken() === `${item.repo}#${item.number}`
      ? {
          ...item,
          step: "handover",
          handover_reason: "You took it over.",
          // That of an earlier handover.
          handover_code: undefined,
        }
      : item;
  });
  /** The item as its priority is shown, at most one; an ended or inactive one keeps its value. */
  protected readonly priority = computed(() => {
    const item = this.stored();
    const fixed =
      !!item &&
      (!!item.inactive || ["merged", "closed", "done"].includes(item.step));
    return item ? [{ ...item, fixed }] : [];
  });
  /** Whether the item is handed over to a person; one that waits for blockers needs none. */
  protected readonly asks = computed(() => {
    const item = this.item();
    return item?.step === "handover" && !item.waits_for_blockers;
  });
  protected readonly poimen = computed(() => {
    const item = this.item();
    return item && poimenLink(item);
  });
  private readonly me = inject(Me);
  /** The address of the log viewer; only a dispatcher that has one says it. */
  protected readonly logViewer = computed(() => this.me.me()?.log_viewer_url);
  /** The step that solves the handover, chosen by its code. */
  protected readonly action = computed(() => {
    const item = this.item();
    const step = item && handoverAction(item, this.me);
    // An item without a review shows its last session; without any there is nothing to open.
    return step?.kind === "entry" &&
      this.history.status() === "ready" &&
      !this.entryOf(step.fragment)
      ? undefined
      : step;
  });
  /** The entry or event the address names, also one it names by what it is. */
  protected readonly target = computed(() =>
    this.entryOf(this.fragment() ?? ""),
  );
  /** The breadcrumb: the way back to the page the person came from, then the item itself. */
  protected readonly trail = computed<HxMenuItem[]>(() => {
    const { repo, number } = this.ref();
    return [
      untracked(() => wayBack(this.router, this.route, `/items/${repo}/${number}`)),
      { label: `#${number}` },
    ];
  });
  protected readonly entries = computed(() =>
    timeline(this.history.events(), this.history.findings()),
  );
  protected readonly bar = computed(() => {
    const item = this.item();
    // Before the whole history is read the bar would claim too little.
    return item && this.history.status() === "ready"
      ? steps(item.flow.name, item.step, this.history.events())
      : [];
  });
  /** The diagram of the way, on a wide page and for a flow the dispatcher describes. */
  protected readonly drawn = computed(() => {
    const item = this.item();
    const flow = this.flow();
    // Before the whole history is read it would claim too little.
    return this.wide() &&
      item &&
      flow &&
      this.history.status() === "ready" &&
      diagram(flow, item.step, this.history.events())
      ? { flow, current: item.step }
      : undefined;
  });
  /**
   * The tab the person opened; at first, and for each next item, the flow, unless the address
   * names an entry, which the timeline shows.
   */
  protected readonly tab = linkedSignal<object, unknown>({
    source: this.ref,
    computation: () =>
      untracked(() => (namesEntry(this.fragment() ?? "") ? "timeline" : "flow")),
  });
  /**
   * Whether it is not yet known if there is a diagram for the tab of the flow: the timeline shown
   * now would give way to it.
   */
  protected readonly pending = computed(
    () =>
      this.wide() &&
      this.tab() === "flow" &&
      (this.history.status() === "loading" ||
        (!this.flows.value() && !this.flows.failed())),
  );
  /** The view that is shown: the timeline also while there is no diagram. */
  protected readonly view = computed(() =>
    this.drawn() && this.tab() === "flow" ? "flow" : "timeline",
  );
  /** The diagram takes the height the window leaves; the timeline scrolls with the page. */
  protected readonly fills = computed(() => this.view() === "flow");
  private readonly views = viewChild(ItemViews);
  private readonly wide = injectWide();
  private readonly flows = injectFlowsPolled();
  /** The flow the item is drawn with, when the dispatcher describes it. */
  private readonly flow = computed(() => {
    const wanted = this.item()?.flow;
    const found = wanted && flowVersion(this.flows.value(), wanted);
    return found && found.steps.length ? found : undefined;
  });
  protected readonly byPerson = computed(
    () => !!mergedByPerson(this.history.events()),
  );
  /** The figures of the item, once its whole history is read: before, they would claim too little. */
  protected readonly totals = computed(() =>
    this.history.status() === "ready" && this.history.events().length
      ? summary(this.history.events(), this.entries(), this.now())
      : undefined,
  );

  constructor() {
    const title = inject(PageTitle);
    effect(() => {
      const { repo, number } = this.ref();
      const item = this.item();
      title.named.set(
        this.history.status() === "none"
          ? "No such item"
          : `#${number}${item?.title ? ` ${item.title}` : ""} · ${repo}`,
      );
    });
    effect(() => title.trail.set(this.trail()));
    inject(DestroyRef).onDestroy(() => {
      title.named.set("");
      title.trail.set(null);
    });
    // Roles may have changed since another page read them.
    this.me.outdate();
    // Also for who is offered no write: the links into the logs come with it.
    effect(() => {
      this.item();
      this.me.me();
      untracked(() => void this.me.read());
    });
    effect(() => {
      const { repo, number } = this.ref();
      untracked(() => this.history.open(repo, number));
    });
    // Once the whole history is there, the entry of the address is shown.
    afterRenderEffect(() => {
      const fragment = this.fragment() ?? "";
      const { repo, number } = this.ref();
      this.entries();
      const findings = !!this.history.findings();
      // An address that was left counts anew when it comes back.
      const wanted = fragment && `${repo}#${number}#${fragment}`;
      if (!wanted) {
        this.shown = "";
      }
      // The findings may arrive after the history, and a review has its details only with them:
      // it is shown once more then. A history that is read again moves nothing.
      const late = findings && !this.reviewed;
      if (
        this.history.status() === "ready" &&
        (wanted !== this.shown || late)
      ) {
        if (untracked(() => this.show(fragment))) {
          this.shown = wanted;
          this.reviewed = findings;
        }
      }
    });
    // What the state says counts again once it has followed the take-over.
    effect(() => {
      const item = this.stored();
      if (item?.step === "handover") {
        untracked(() => this.taken.set(""));
      }
    });
    // An item that appears after the page said there is none is read again.
    effect(() => {
      if (this.item()) {
        untracked(
          () => this.history.status() === "none" && this.history.reload(),
        );
      }
    });
  }

  /**
   * The id of the entry a fragment names: the last review, else the last session, and the last
   * session by what they are; every other fragment as it is.
   */
  private entryOf(fragment: string): string {
    if (fragment !== lastReview && fragment !== lastSession) {
      return fragment;
    }
    // The newest first.
    const sessions = this.entries().filter((e) => e.kind === "session");
    const review =
      fragment === lastReview && sessions.find((s) => s.role === "review");
    return (review || sessions[0])?.id ?? "";
  }

  /** Brings the entry or event a fragment names into view; false while there is none. */
  protected show(fragment: string): boolean {
    const id = this.entryOf(fragment);
    return address.test(id) && !!this.views()?.reveal(id);
  }
}
