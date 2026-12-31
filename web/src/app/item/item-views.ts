import {
  afterNextRender,
  ChangeDetectionStrategy,
  Component,
  computed,
  effect,
  ElementRef,
  inject,
  Injector,
  input,
  linkedSignal,
  output,
  signal,
  viewChild,
} from "@angular/core";
import {
  HxButton,
  HxSkeleton,
  HxSplitter,
  HxTab,
  HxTabList,
  HxTabs,
  HxTooltip,
} from "@gravionlabs/helix-ui";
import type { ReadEvent, ReadFlowVersion } from "../data/read";
import { number } from "../room/format";
import { FlowDiagram } from "./flow-diagram";
import { itemText } from "./item-text";
import { edge, fitting, injectPanel, narrowest, widest } from "./panel";
import type { Entry } from "./timeline";
import { TimelineEntries } from "./timeline-entries";
import { injectWide, roomyFrom } from "./wide";

/**
 * The diagram of the flow of an item and its timeline: in two tabs, or, where there is room, the
 * timeline as a panel on the right of the diagram, which its button folds to a strip and opens.
 */
@Component({
  selector: "app-item-views",
  imports: [
    FlowDiagram,
    HxButton,
    HxSkeleton,
    HxSplitter,
    HxTab,
    HxTabList,
    HxTabs,
    HxTooltip,
    TimelineEntries,
  ],
  host: { "[class.fills]": "view() === 'flow'" },
  changeDetection: ChangeDetectionStrategy.OnPush,
  styles: [
    itemText,
    `
      :host {
        display: block;
      }
      /* With the diagram, all of it takes the height the page gives (item.ts). */
      :host.fills,
      :host.fills > hx-tabs,
      :host.fills .views,
      :host.fills .views > section:not([hidden]),
      :host.fills app-flow-diagram {
        display: flex;
        flex: 1 0 auto;
        flex-direction: column;
      }
      :host.fills > hx-tabs > p:empty {
        margin: 0;
      }
      h2 {
        font-size: var(--h-font-size-lg);
      }
      .reading {
        display: grid;
        gap: var(--h-space-3);
        margin-top: var(--h-space-4);
      }
      /* Around the timeline: without the diagram beside it, it is not there for the layout. */
      .side {
        display: contents;
      }
      /* The diagram, its edge and the panel of the timeline, side by side. */
      :host.fills .views.split {
        flex-direction: row;
      }
      :host.fills .split > section[role="tabpanel"] {
        flex: 1 1 0;
        min-width: 0;
      }
      /*
       * In the narrowest windows with a panel, beside the navigation, the page is a few pixels short
       * of both least widths: the two reach into its padding.
       */
      @media (width < 72rem) {
        .views.paneled {
          margin-inline: calc(-1 * var(--h-space-4));
        }
      }
      .split > hx-splitter {
        margin-top: var(--h-space-4);
      }
      /* The button is beside what scrolls, and is all that is left of a folded panel. */
      :host.fills .split > .side {
        display: flex;
        flex: 0 0 auto;
        flex-direction: row-reverse;
        align-items: flex-start;
        margin-top: var(--h-space-4);
      }
      .split:not(.paneled) > .side {
        margin-inline-start: var(--h-space-2);
      }
      /* Its content gives the page no height: it scrolls by itself. */
      :host.fills .side > section.panel:not([hidden]) {
        display: block;
        flex: 1;
        align-self: stretch;
        min-width: 0;
        padding: 0 var(--h-space-2) 0 var(--h-space-4);
        contain: size;
        overflow: auto;
      }
      /* The first day stands in the line of the button. */
      .panel ::ng-deep app-timeline-entries h3:first-of-type {
        display: flex;
        align-items: center;
        min-height: var(--fold-height);
        margin: 0;
      }
      .side {
        --fold-height: 2rem;
      }
      .side > button {
        min-height: var(--fold-height);
      }
      /* The chevrons have the size of those that fold the navigation. */
      .side > button i {
        font-size: var(--h-font-size-lg);
      }
    `,
  ],
  template: `
  <hx-tabs #tabs [value]="view()" (valueChange)="viewChange.emit($event)">
    @if (drawn()) {
      <hx-tab-list aria-label="Views of the item">
        <hx-tab value="flow">Flow</hx-tab>
        <hx-tab value="timeline">Timeline</hx-tab>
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
    @if (pending()) {
      <div class="reading" role="status">
        <span class="unseen">Reading what happened …</span>
        @for (entry of [1, 2, 3]; track entry) {
          <hx-skeleton height="4rem" />
        }
      </div>
    }
    <!--
      The diagram stands before the timeline in the page, which makes the order of the focus that
      of what is seen: diagram, edge, panel. The timeline is there once, as tab or as panel.
    -->
    <div #views class="views" [class.split]="beside()" [class.paneled]="paneled()">
      @if (view() === "flow" && drawn(); as drawn) {
        <section
          [id]="tabs.panelId('flow')"
          role="tabpanel"
          [attr.aria-labelledby]="tabs.tabId('flow')"
        >
          <app-flow-diagram
            [flow]="drawn.flow"
            [current]="drawn.current"
            [events]="events()"
            [now]="now()"
            [(all)]="disturbances"
            (chosen)="choose($event)"
          />
        </section>
      }
      @if (paneled()) {
        <hx-splitter
          label="Width of the timeline"
          inverse
          [style.--hx-splitter-size.px]="edge"
          [value]="panelWidth()"
          [min]="narrowest"
          [max]="widestPanel()"
          (valueChange)="panel.change({ width: $event })"
        />
      }
      <div class="side" [style.width.px]="paneled() ? panelWidth() : null">
        @if (beside()) {
          <button
            hx-button
            severity="secondary"
            variant="text"
            size="small"
            type="button"
            [iconOnly]="true"
            [hx-tooltip]="foldName()"
            [attr.aria-label]="foldName()"
            [attr.aria-controls]="tabs.panelId('timeline')"
            [attr.aria-expanded]="panel.choice().open"
            (click)="panel.change({ open: !panel.choice().open })"
          >
            <i
              [class]="panel.choice().open ? 'pi pi-angle-double-right' : 'pi pi-angle-double-left'"
              aria-hidden="true"
            ></i>
          </button>
        }
        <!-- Without the diagram there is one view, and so no tabs. -->
        <section
          [id]="tabs.panelId('timeline')"
          [class.panel]="paneled()"
          [attr.role]="paneled() ? 'region' : drawn() ? 'tabpanel' : null"
          [attr.aria-labelledby]="
            drawn() && !paneled() ? tabs.tabId('timeline') : 'timeline'
          "
          [hidden]="pending() || (view() !== 'timeline' && !paneled())"
        >
          <!-- The tab shows the name already; the heading stays for a screen reader. -->
          <h2 id="timeline" [class.unseen]="drawn()">Timeline</h2>
          <app-timeline-entries
            [loading]="loading()"
            [entries]="entries()"
            [repo]="repo()"
            [now]="now()"
            [fragment]="target()"
            [marked]="marked()"
            [logViewer]="logViewer()"
            (show)="show.emit($event)"
          />
        </section>
      </div>
    </div>
  </hx-tabs>
  `,
})
export class ItemViews {
  /** The `repo#number` of the item; with another one the choices here begin anew. */
  readonly of = input.required<string>();
  /** The repository of the item. */
  readonly repo = input.required<string>();
  /** The flow and the step to draw, when there is a diagram. */
  readonly drawn = input<{ flow: ReadFlowVersion; current: string }>();
  /** The tab that is shown. */
  readonly view = input.required<"timeline" | "flow">();
  /** The tab the person, or a link to an entry, asks for. */
  readonly viewChange = output<unknown>();
  readonly loading = input(false);
  /** Whether it is not yet known if there is a diagram: then neither view is shown. */
  readonly pending = input(false);
  readonly events = input.required<ReadEvent[]>();
  readonly entries = input.required<Entry[]>();
  readonly now = input.required<number>();
  /** The entry or event the address names. */
  readonly target = input<string>();
  readonly logViewer = input<string>();
  /** The link to an entry or event that was chosen. */
  readonly show = output<string>();

  /** Whether the diagram shows all disturbances, kept while its tab is closed. */
  protected readonly disturbances = linkedSignal({
    source: this.of,
    computation: () => false,
  });
  /** The step a person chose in the diagram. */
  protected readonly chosen = linkedSignal({
    source: this.of,
    computation: () => "",
  });
  /** Its sessions are marked only while the diagram is there. */
  protected readonly marked = computed(() =>
    this.drawn() ? this.chosen() || null : null,
  );
  private readonly host = inject<ElementRef<HTMLElement>>(ElementRef);
  private readonly injector = inject(Injector);
  /** Whether the window has room for the timeline beside the diagram. */
  protected readonly roomy = injectWide(roomyFrom);
  protected readonly panel = injectPanel();
  /** Whether the diagram has the panel of the timeline, or its strip, beside it. */
  protected readonly beside = computed(() => this.view() === "flow" && this.roomy());
  /** Whether the timeline is shown in that panel. */
  protected readonly paneled = computed(
    () => this.beside() && this.panel.choice().open,
  );
  protected readonly foldName = computed(() =>
    this.panel.choice().open ? "Hide timeline" : "Show timeline",
  );
  private readonly views = viewChild.required<ElementRef<HTMLElement>>("views");
  /** The width that diagram and panel share. */
  private readonly room = signal(0);
  protected readonly edge = edge;
  protected readonly narrowest = narrowest;
  protected readonly widestPanel = computed(() => widest(this.room()));
  /** The width the person chose, as far as the window allows it now. */
  protected readonly panelWidth = computed(() =>
    fitting(this.panel.choice().width, this.room()),
  );

  constructor() {
    effect((onCleanup) => {
      const views = this.views().nativeElement;
      if (typeof ResizeObserver !== "undefined") {
        const measure = () => this.room.set(views.clientWidth);
        const observer = new ResizeObserver(measure);
        observer.observe(views);
        measure();
        onCleanup(() => observer.disconnect());
      }
    });
  }

  /**
   * Brings an entry into view, in the panel when it is open and else in the tab of the timeline,
   * opens the details it is folded into and, with `open`, those of a session.
   */
  reveal(id: string, focus = true, open = true): boolean {
    const page = this.host.nativeElement;
    // The first event of a transition shares the address of its entry.
    const entry = page.querySelector<HTMLElement>(`[data-entry="${id}"]`);
    const found =
      entry ?? page.querySelector<HTMLElement>(`[data-detail="${id}"]`);
    if (!found) {
      return false;
    }
    const session = open
      ? found.querySelector<HTMLDetailsElement>("details.session")
      : null;
    const folded = found.closest("details") ?? session;
    if (folded) {
      folded.open = true;
    }
    const reveal = () => {
      // An open session may be higher than the window: it is read from its top.
      found.scrollIntoView?.({ block: session ? "start" : "center" });
      if (focus) {
        found.focus({ preventScroll: true });
      }
    };
    if (!found.closest("[hidden]")) {
      // Asked for in the tab: it stays when a diagram appears, as in a window that gets wider.
      if (!this.paneled()) {
        this.viewChange.emit("timeline");
      }
      reveal();
    } else {
      // A hidden entry can neither be scrolled to nor take the focus.
      if (!this.paneled()) {
        this.viewChange.emit("timeline");
      }
      afterNextRender(reveal, { injector: this.injector });
    }
    return true;
  }

  /**
   * Shows the sessions of a step in the timeline: they are marked, and the newest is brought into
   * view. Where there is room that is in the panel, which opens for it, and the focus stays.
   */
  protected choose(step: string): void {
    this.chosen.set(step);
    const newest = this.sessionsOf(step)[0];
    if (newest) {
      const beside = this.roomy();
      if (beside) {
        this.panel.change({ open: true });
      }
      this.reveal(newest.id, !beside, false);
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
