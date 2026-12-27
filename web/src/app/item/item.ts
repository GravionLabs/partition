import {
  afterNextRender,
  afterRenderEffect,
  ChangeDetectionStrategy,
  Component,
  computed,
  DestroyRef,
  effect,
  ElementRef,
  inject,
  Injector,
  signal,
  untracked,
} from "@angular/core";
import { toSignal } from "@angular/core/rxjs-interop";
import { ActivatedRoute, Router } from "@angular/router";
import {
  HxButton,
  HxPageHeader,
  HxTab,
  HxTabList,
  HxTabs,
  type HxMenuItem,
} from "@gravionlabs/helix-ui";
import { injectFlows } from "../data/flows";
import { StateStore } from "../data/state.store";
import { Me } from "../data/me";
import { PageTitle } from "../page-title";
import { injectNow } from "../room/page";
import { WaitsFor } from "../room/waits-for";
import { number } from "../room/format";
import { poimenLink } from "../room/view";
import {
  handoverAction,
  lastReview,
  lastSession,
} from "../room/handover-action";
import { AllowedPathsOfItem } from "./allowed-paths";
import { diagram } from "./diagram";
import { FlowDiagram } from "./flow-diagram";
import { ItemActions } from "./item-actions";
import { ItemEvents } from "./item-events";
import { ItemFacts } from "./item-facts";
import { ItemHandover } from "./item-handover";
import { ItemSteps } from "./item-steps";
import { ItemSummary } from "./item-summary";
import { itemText } from "./item-text";
import { PriorityChoice } from "./priority";
import { summary } from "./summary";
import { mergedByPerson, steps, timeline, type Entry } from "./timeline";
import { TimelineEntries } from "./timeline-entries";
import { wayBack } from "./way-back";
import { injectWide } from "./wide";

/** The address of an entry, or of an event folded into one. */
const address = /^(job|event)-\d+$/;

/** The page of one item: what it is, where it stands and what happened to it. */
@Component({
  selector: "app-item",
  imports: [
    AllowedPathsOfItem,
    FlowDiagram,
    HxButton,
    HxPageHeader,
    HxTab,
    HxTabList,
    HxTabs,
    ItemActions,
    ItemFacts,
    ItemHandover,
    ItemSteps,
    ItemSummary,
    PriorityChoice,
    TimelineEntries,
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
      :host.fills > hx-tabs > p:empty {
        margin: 0;
      }
      :host.fills > hx-tabs,
      :host.fills > hx-tabs > section:not([hidden]),
      :host.fills app-flow-diagram {
        display: flex;
        flex: 1 0 auto;
        flex-direction: column;
      }
      h2 {
        font-size: 1.125rem;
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
          hxPageActions
          class="actions"
          [ref]="ref()"
          [item]="item()"
          [stored]="stored()"
          [poimen]="poimen()"
          [logViewer]="logViewer()"
          [action]="action()"
          (show)="show($event)"
          (takenOver)="taken.set($event)"
        />
      </hx-page-header>
      <app-item-facts [name]="ref().repo + ' #' + ref().number" [item]="item()" />
      @if (totals(); as totals) {
        <app-item-summary [totals]="totals" />
      }
      @for (item of priority(); track item.repo + "#" + item.number) {
        <app-priority [target]="item" tagged />
      }
      @for (key of [ref().repo + "#" + ref().number]; track key) {
        <app-allowed-paths
          [repo]="ref().repo"
          [number]="ref().number"
          [events]="history.events()"
          [now]="now()"
          [waiting]="
            item()?.step === 'handover' &&
            item()?.handover_code === 'protected_path'
          "
        />
      }
      @if (item()?.waits_for_blockers; as blockers) {
        <p><app-waits-for [repo]="ref().repo" [blockers]="blockers" /></p>
      } @else if (item()?.step === "handover") {
        <app-item-handover
          [item]="item()!"
          [now]="now()"
          [byPerson]="byPerson()"
          [poimen]="poimen()"
        />
      }
      @if (!drawn() && item()?.step !== "handover" && bar().length) {
        <app-item-steps [bar]="bar()" />
      }
      @if (item()?.step === "merged" && byPerson()) {
        <p>A person merged it after the handover.</p>
      }
      <hx-tabs #tabs [value]="view()" (valueChange)="tab.set($event)">
        @if (drawn()) {
          <hx-tab-list aria-label="Views of the item">
            <hx-tab value="timeline">Timeline</hx-tab>
            <hx-tab value="flow">Flow</hx-tab>
          </hx-tab-list>
          <p class="more" role="status">
            @if (chosen(); as step) {
              {{ marks(step) }}
              <button
                hx-button
                severity="secondary" size="small"
                type="button"
                (click)="chosen.set('')"
              >
                Clear
              </button>
            }
          </p>
        }
        <!-- Without the diagram there is one view, and so no tabs. -->
        <section
          [id]="tabs.panelId('timeline')"
          [attr.role]="drawn() ? 'tabpanel' : null"
          [attr.aria-labelledby]="drawn() ? tabs.tabId('timeline') : 'timeline'"
          [hidden]="view() !== 'timeline'"
        >
          <!-- The tab shows the name already; the heading stays for a screen reader. -->
          <h2 id="timeline" [class.unseen]="drawn()">Timeline</h2>
          <app-timeline-entries
            [loading]="history.status() === 'loading'"
            [entries]="entries()"
            [repo]="ref().repo"
            [now]="now()"
            [fragment]="target()"
            [marked]="marked()"
            [logViewer]="logViewer()"
            (show)="show($event)"
          />
        </section>
        @if (view() === "flow" && drawn(); as drawn) {
          <section
            [id]="tabs.panelId('flow')"
            role="tabpanel"
            [attr.aria-labelledby]="tabs.tabId('flow')"
          >
            <app-flow-diagram
              [flow]="drawn.flow"
              [current]="drawn.current"
              [events]="history.events()"
              [(all)]="disturbances"
              (chosen)="choose($event)"
            />
          </section>
        }
      </hx-tabs>
    }
  `,
})
export class ItemPage {
  protected readonly history = inject(ItemEvents);
  private readonly store = inject(StateStore);
  protected readonly now = injectNow();
  private readonly route = inject(ActivatedRoute);
  private readonly router = inject(Router);
  private readonly host = inject<ElementRef<HTMLElement>>(ElementRef);
  private readonly params = toSignal(this.route.paramMap, {
    requireSync: true,
  });
  protected readonly fragment = toSignal(this.route.fragment);
  /** The item and address already shown, so what arrives live moves nothing. */
  private shown = "";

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
  /** The tab the person opened. */
  protected readonly tab = signal<unknown>("timeline");
  /** The view that is shown: the timeline also while there is no diagram. */
  protected readonly view = computed(() =>
    this.drawn() && this.tab() === "flow" ? "flow" : "timeline",
  );
  /** The diagram takes the height the window leaves; the timeline scrolls with the page. */
  protected readonly fills = computed(() => this.view() === "flow");
  /** Whether the diagram shows all disturbances, kept while its tab is closed. */
  protected readonly disturbances = signal(false);
  /** The step a person chose in the diagram. */
  protected readonly chosen = signal("");
  /** Its sessions are marked only while the diagram is there. */
  protected readonly marked = computed(() =>
    this.drawn() ? this.chosen() || null : null,
  );
  private readonly injector = inject(Injector);
  private readonly wide = injectWide();
  private readonly flows = injectFlows();
  /** The flow of the item in its version, when the dispatcher describes it. */
  private readonly flow = computed(() => {
    const wanted = this.item()?.flow;
    const found =
      wanted &&
      this.flows()
        ?.flows.find((f) => f.name === wanted.name)
        ?.versions.find((v) => v.version === wanted.version);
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
      untracked(() => {
        this.chosen.set("");
        this.tab.set("timeline");
        this.disturbances.set(false);
        this.history.open(repo, number);
      });
    });
    // Once the whole history is there, the entry of the address is shown.
    afterRenderEffect(() => {
      const fragment = this.fragment() ?? "";
      const { repo, number } = this.ref();
      this.entries();
      // An address that was left counts anew when it comes back.
      const wanted = fragment && `${repo}#${number}#${fragment}`;
      if (!wanted) {
        this.shown = "";
      }
      if (this.history.status() === "ready" && wanted !== this.shown) {
        if (untracked(() => this.show(fragment))) {
          this.shown = wanted;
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

  /** Brings an entry into view, in the tab of the timeline, and opens the details it is folded into. */
  protected show(fragment: string): boolean {
    const id = this.entryOf(fragment);
    if (!address.test(id)) {
      return false;
    }
    const page = this.host.nativeElement;
    // The first event of a transition shares the address of its entry.
    const entry = page.querySelector<HTMLElement>(`[data-entry="${id}"]`);
    const found =
      entry ?? page.querySelector<HTMLElement>(`[data-detail="${id}"]`);
    if (!found) {
      return false;
    }
    const folded = found.closest("details");
    if (folded) {
      folded.open = true;
    }
    const reveal = () => {
      found.scrollIntoView?.({ block: "center" });
      found.focus({ preventScroll: true });
    };
    if (this.view() === "timeline") {
      reveal();
    } else {
      // A hidden entry can neither be scrolled to nor take the focus.
      this.tab.set("timeline");
      afterNextRender(reveal, { injector: this.injector });
    }
    return true;
  }

  /** Shows the sessions of a step in the timeline: they are marked, and the newest is brought into view. */
  protected choose(step: string): void {
    this.chosen.set(step);
    const newest = this.sessionsOf(step)[0];
    if (newest) {
      this.show(newest.id);
    }
  }

  protected marks(step: string): string {
    const n = this.sessionsOf(step).length;
    return n
      ? `${number(n)} ${n === 1 ? "session" : "sessions"} of the step ${step} marked in the timeline.`
      : `No session ran in the step ${step}.`;
  }

  private sessionsOf(step: string): Entry[] {
    return this.entries().filter(
      (e) => e.kind === "session" && e.step === step,
    );
  }
}
