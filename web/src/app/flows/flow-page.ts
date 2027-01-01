import {
  afterNextRender,
  ChangeDetectionStrategy,
  Component,
  computed,
  effect,
  ElementRef,
  inject,
  Injector,
  linkedSignal,
  signal,
  untracked,
  viewChild,
} from '@angular/core';
import { toSignal } from '@angular/core/rxjs-interop';
import { ActivatedRoute, Router, RouterLink } from '@angular/router';
import {
  HxFlow,
  type HxFlowConnection,
  type HxFlowNode,
  HxFlowNodeTemplate,
} from '@gravionlabs/helix-flow';
import { HxButton, HxPageHeader, HxTooltip } from '@gravionlabs/helix-ui';
import { injectFlowsPolled } from '../data/flows';
import { StateStore } from '../data/state.store';
import { runningTag } from '../room/board-view';
import { number } from '../room/format';
import { injectRepoFilter } from '../room/page';
import { RepoFilter } from '../room/repo-filter';
import { described } from './catalog';
import { ChangedIn } from './changed-in';
import { choiceKey, choiceQuery, readFlowChoice, type FlowChoice } from './choice';
import { FlowControls } from './flow-controls';
import { FlowPanel } from './flow-panel';
import { graph, marked } from './graph';
import { nodeSize } from './kinds';
import { keepReadable } from './readable';
import { flowItems, type ItemNode, unsaid, withItems } from './numbers';
import { RouteList } from './route-list';

/**
 * One version of a flow: drawn over what is left of the page, with a panel on its right that lists
 * what it is made of and the routes that lead to the flow. Of a flow that delivers issues the graph
 * also shows where its open items are, until **Show items** is off (`?items=off` of the address).
 */
@Component({
  selector: 'app-flow-page',
  imports: [
    ChangedIn,
    FlowControls,
    FlowPanel,
    HxButton,
    HxFlow,
    HxFlowNodeTemplate,
    HxPageHeader,
    HxTooltip,
    RepoFilter,
    RouteList,
    RouterLink,
  ],
  changeDetection: ChangeDetectionStrategy.OnPush,
  styles: `
    /* The frame of the pages gives the page the height the window leaves (pause-frame.ts). */
    :host {
      display: flex;
      flex-direction: column;
      min-width: 0;
    }
    :host > * {
      flex: none;
    }
    p {
      margin: 0 0 var(--h-space-2);
    }
    /* What the flow is for stands beside its name, and below it where there is no room. */
    :host ::ng-deep .hx-page-header-text {
      display: flex;
      flex-wrap: wrap;
      align-items: baseline;
      column-gap: var(--h-space-3);
    }
    app-flow-controls {
      padding: var(--h-space-2) var(--h-space-3);
    }
    /* What is left of the page, and at least 20rem: in a low window the page scrolls. */
    .body {
      flex: 1 0 20rem;
      display: grid;
      grid-template-columns: minmax(0, 1fr) clamp(15rem, 35%, 22rem);
      grid-template-rows: minmax(0, 1fr);
      gap: var(--h-space-4);
      /* With reduced motion every property changes by a transition (accessibility.css): the
         columns would still have their old width where the drawing is fitted to the new one. */
      transition-property: none !important;
    }
    .body.alone {
      grid-template-columns: minmax(0, 1fr) auto;
    }
    .graph,
    .side {
      display: flex;
      flex-direction: column;
      min-width: 0;
      border: 1px solid var(--h-content-border-color);
      border-radius: var(--h-border-radius-md);
    }
    hx-flow {
      display: block;
      flex: 1 1 0;
      min-height: 0;
    }
    p > a {
      color: var(--h-primary-color);
      text-decoration: underline;
    }
    /* What a node shows, in the node of hx-flow. */
    .hx-flow-row {
      align-items: center;
    }
    .running {
      display: flex;
      align-items: center;
      gap: var(--h-space-1);
      margin-inline-start: auto;
      white-space: nowrap;
    }
    .others {
      font-size: var(--h-font-size-sm);
      color: var(--h-text-muted-color);
      white-space: nowrap;
    }
    /* Only the lines of a chosen way have a label: they are drawn as thick as one chosen line. */
    :host ::ng-deep .hx-flow-connection:has(.hx-flow-connection-label) .f-connection-path {
      stroke-width: 4;
    }
    /* Helix 23.19 shows the focus of a line by a faint band alone, under 3 to 1. */
    :host ::ng-deep .hx-flow-connection:focus-visible .f-connection-selection {
      stroke: var(--h-primary-color);
      stroke-opacity: 1;
      stroke-width: 8;
    }
    @media (forced-colors: active) {
      :host ::ng-deep .hx-flow-connection:focus-visible .f-connection-selection {
        stroke: Highlight;
      }
    }
    /* The button stays above what scrolls, and is all that is left of a folded panel. */
    .side > button {
      align-self: flex-end;
      margin: var(--h-space-1);
    }
    /* Its content gives the page no height: it scrolls by itself. */
    aside {
      flex: 1;
      min-height: 0;
      contain: size;
      overflow: auto;
      padding: 0 var(--h-space-3) var(--h-space-3);
    }
    aside[hidden] {
      display: none;
    }
    @media (width < 640px) {
      .body,
      .body.alone {
        flex: none;
        grid-template-columns: minmax(0, 1fr);
        grid-template-rows: auto;
      }
      hx-flow {
        flex: none;
        height: 24rem;
      }
      aside {
        contain: none;
        overflow: visible;
      }
      /* The panel is below the drawing: it folds up and down. */
      .side > button i {
        rotate: -90deg;
      }
    }
  `,
  template: `
    <hx-page-header [title]="name()" [subtitle]="entry() ? purpose() : undefined">
      @if (counted()) {
        <div hxPageActions class="page-actions">
          <app-repo-filter [repo]="filter.repo()" [repos]="filter.repos()" />
        </div>
      }
    </hx-page-header>
    <app-changed-in />
    @if (flows.failed()) {
      <p role="alert">The flows cannot be read.</p>
    }
    @if (entry(); as entry) {
      @if (version(); as version) {
        @if (items(); as items) {
          @for (other of items.elsewhere; track other.version) {
            <p data-part="elsewhere">
              {{ countOf(other.count, 'open item follows', 'open items follow') }}
              @if (other.known) {
                <a
                  [routerLink]="['/flows', entry.name, other.version]"
                  queryParamsHandling="preserve"
                  >version {{ other.version }}</a
                >.
              } @else {
                version {{ other.version }}, which the dispatcher no longer describes.
              }
            </p>
          }
          @if (items.hidden) {
            <p data-part="hidden">
              {{ countOf(items.hidden, 'open item is', 'open items are') }} in steps that are not
              shown.
            </p>
          }
        }
        <div class="body" [class.alone]="!open()">
          <div class="graph">
            <app-flow-controls
              [versions]="versions()"
              [version]="version.version"
              [counted]="counted()"
              [showItems]="showItems()"
              [(all)]="all"
              (versionChosen)="choose($event)"
              (itemsSwitched)="switchItems($event)"
            />
            @if (drawn().nodes.length) {
              <hx-flow
                [label]="'Flow ' + entry.name + ', version ' + version.version"
                [nodes]="nodes()"
                [connections]="lines()"
                [chosen]="marks().chosen"
                [nodeSize]="size"
                grid
                (nodeChosen)="chooseStep($event)"
                (connectionChosen)="chooseLine($event)"
                (nothingChosen)="chooseNothing()"
              >
                <ng-template [hxFlowNode]="nodes()" let-node>
                  <span class="hx-flow-row">
                    <span class="hx-flow-type">
                      <span class="hx-flow-icon" aria-hidden="true"
                        ><span [class]="node.icon"></span
                      ></span>
                      <span class="hx-flow-kind">{{ node.kind }}</span>
                    </span>
                    @if (node.running) {
                      <span class="running">
                        <span [class]="runningIcon" aria-hidden="true"></span>
                        {{ node.running }}
                      </span>
                    }
                  </span>
                  <span class="hx-flow-label">{{ node.label }}</span>
                  @if (node.others) {
                    <span class="others">{{ node.others }}</span>
                  }
                </ng-template>
              </hx-flow>
            }
          </div>
          <div class="side">
            <button
              hx-button
              severity="secondary"
              size="small"
              type="button"
              [iconOnly]="true"
              [hx-tooltip]="foldName()"
              [attr.aria-label]="foldName()"
              aria-controls="flow-panel"
              [attr.aria-expanded]="open()"
              (click)="open.set(!open())"
            >
              <i [class]="open() ? 'pi pi-angle-right' : 'pi pi-angle-left'" aria-hidden="true"></i>
            </button>
            <aside id="flow-panel" aria-label="Flow details" [hidden]="!open()">
              <app-flow-panel
                [flow]="entry.name"
                [version]="version"
                [routes]="routes()"
                [choice]="choice()"
                [items]="chosenItems()"
                [named]="filter.named()"
              />
            </aside>
          </div>
        </div>
      } @else {
        <app-flow-controls
          [versions]="versions()"
          [version]="null"
          (versionChosen)="choose($event)"
        />
        <p role="alert">There is no version {{ asked() }} of this flow.</p>
        <app-route-list data-part="routes" [flow]="entry.name" [routes]="routes()" />
      }
    } @else if (flows.value()) {
      <p role="alert">There is no flow {{ name() }}.</p>
    } @else if (!flows.failed()) {
      <p role="status">Reading the flows …</p>
    }
  `,
})
export class FlowPage {
  private readonly router = inject(Router);
  private readonly route = inject(ActivatedRoute);
  private readonly params = toSignal(this.route.paramMap, {
    requireSync: true,
  });
  private readonly queryParams = toSignal(this.route.queryParamMap, {
    requireSync: true,
  });
  private readonly flow = viewChild(HxFlow);
  private readonly frame = viewChild(HxFlow, { read: ElementRef<HTMLElement> });
  private readonly injector = inject(Injector);
  private readonly store = inject(StateStore);
  protected readonly filter = injectRepoFilter();
  protected readonly runningIcon = runningTag.icon;
  protected readonly flows = injectFlowsPolled();
  /** The same with and without items, so that `hx-flow` does not fit again for them. */
  protected readonly size = nodeSize;
  protected readonly all = signal(false);

  protected readonly name = computed(() => this.params().get('name') ?? '');
  /** The version of the address; null for the latest. */
  protected readonly asked = computed(() => this.params().get('version'));
  protected readonly choice = computed(() => readFlowChoice(this.queryParams()), {
    equal: (a, b) => (a && choiceKey(a)) === (b && choiceKey(b)),
  });
  /** Whether the panel is shown; a choice opens it. */
  protected readonly open = linkedSignal<unknown, boolean>({
    source: this.choice,
    computation: (choice, previous) => !!choice || (previous?.value ?? true),
  });
  protected readonly foldName = computed(() => (this.open() ? 'Hide panel' : 'Show panel'));
  protected readonly entry = computed(() =>
    this.flows.value()?.flows.find((f) => f.name === this.name()),
  );
  protected readonly purpose = computed(() => described(this.name()).purpose);
  /** The latest first. */
  protected readonly versions = computed(() => {
    const entry = this.entry();
    return (entry?.versions ?? [])
      .map((v) => v.version)
      .sort((a, b) => b - a)
      .map((v) => ({
        value: v,
        label: v === entry!.latest ? `${v} (latest)` : `${v}`,
      }));
  });
  protected readonly version = computed(() => {
    const entry = this.entry();
    const asked = this.asked();
    return entry?.versions.find((v) =>
      asked === null ? v.version === entry.latest : String(v.version) === asked,
    );
  });
  protected readonly drawn = computed(() => {
    const version = this.version();
    return version ? graph(version, this.all()) : { nodes: [], connections: [] };
  });
  /** Tasks and releases are no items: their flows show neither numbers nor the switch. */
  protected readonly counted = computed(() => {
    const { group } = described(this.name());
    return group !== 'tasks' && group !== 'release';
  });
  protected readonly showItems = computed(() => this.queryParams().get('items') !== 'off');
  /** Where the open items are; null where the page shows none, or as long as it has no state. */
  protected readonly items = computed(() => {
    const state = this.store.state();
    const version = this.version();
    return state && version && this.counted() && this.showItems()
      ? flowItems(
          state,
          this.flows.value(),
          { name: this.name(), version: version.version },
          this.drawn().nodes,
          this.filter.repo(),
        )
      : null;
  });
  protected readonly nodes = computed((): readonly ItemNode[] => {
    const items = this.items();
    return items ? withItems(this.drawn().nodes, items) : this.drawn().nodes;
  });
  protected readonly lines = computed(() => {
    const { connections } = this.marks();
    // Only a node with a state makes hx-flow give its lines one.
    return this.nodes().some((n) => n.state) ? unsaid(connections) : connections;
  });
  /** The items of the chosen step, for the panel; null where the page shows none. */
  protected readonly chosenItems = computed(() => {
    const items = this.items();
    const choice = this.choice();
    return items && choice && 'step' in choice ? (items.steps.get(choice.step) ?? []) : null;
  });
  protected readonly marks = computed(() => {
    const version = this.version();
    return version
      ? marked(version, this.drawn(), this.choice(), this.all())
      : { connections: [], chosen: null };
  });
  protected readonly routes = computed(() =>
    (this.flows.value()?.routes ?? []).filter((r) => r.flow === this.name()),
  );

  constructor() {
    effect(() => {
      const graph = this.flow();
      const frame = this.frame();
      if (graph && frame) {
        untracked(() => keepReadable(graph, frame.nativeElement));
      }
    });
    // hx-flow fits a new height, but no new width: it is asked to when the panel opens or closes.
    let shown: boolean | undefined;
    effect(() => {
      const open = this.open();
      if (shown !== undefined && shown !== open) {
        untracked(() =>
          afterNextRender(() => this.flow()?.fit(false), { injector: this.injector }),
        );
      }
      shown = open;
    });
  }

  protected countOf(count: number, one: string, many: string): string {
    return `${number(count)} ${count === 1 ? one : many}`;
  }

  protected switchItems(shown: boolean): void {
    void this.router.navigate([], {
      relativeTo: this.route,
      queryParams: { items: shown ? null : 'off' },
      queryParamsHandling: 'merge',
    });
  }

  protected chooseStep(node: HxFlowNode): void {
    this.open.set(true);
    this.show({ step: node.id });
  }

  protected chooseLine({ from, to }: HxFlowConnection): void {
    this.open.set(true);
    this.show({ from, to });
  }

  protected chooseNothing(): void {
    if (this.choice()) {
      this.show(null);
    }
  }

  private show(choice: FlowChoice | null): void {
    void this.router.navigate([], {
      relativeTo: this.route,
      queryParams: choiceQuery(choice),
      queryParamsHandling: 'merge',
    });
  }

  protected choose(version: number | null): void {
    if (version !== null && version !== this.version()?.version) {
      void this.router.navigate(['/flows', this.name(), version], {
        queryParamsHandling: 'preserve',
      });
    }
  }
}
