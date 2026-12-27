import {
  afterNextRender,
  ChangeDetectionStrategy,
  Component,
  computed,
  effect,
  inject,
  Injector,
  linkedSignal,
  signal,
  untracked,
  viewChild,
} from '@angular/core';
import { toSignal } from '@angular/core/rxjs-interop';
import { ActivatedRoute, Router } from '@angular/router';
import { HxFlow, type HxFlowConnection, type HxFlowNode } from '@gravionlabs/helix-flow';
import { HxButton, HxPageHeader, HxSelect, HxSwitch } from '@gravionlabs/helix-ui';
import { injectFlowsPolled } from '../data/flows';
import { described } from './catalog';
import { ChangedIn } from './changed-in';
import { choiceKey, choiceQuery, readFlowChoice, type FlowChoice } from './choice';
import { FlowPanel } from './flow-panel';
import { graph, marked } from './graph';
import { RouteList } from './route-list';

/**
 * One version of a flow: drawn over what is left of the page, with a panel on its right that lists
 * what it is made of and the routes that lead to the flow.
 */
@Component({
  selector: 'app-flow-page',
  imports: [ChangedIn, FlowPanel, HxButton, HxFlow, HxPageHeader, HxSelect, HxSwitch, RouteList],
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
    .controls {
      display: flex;
      flex-wrap: wrap;
      align-items: center;
      gap: var(--h-space-2) var(--h-space-4);
      margin-bottom: var(--h-space-2);
    }
    .controls > div,
    .controls > label {
      display: flex;
      align-items: center;
      gap: var(--h-space-2);
    }
    /* What is left of the page, and at least 20rem: in a low window the page scrolls. */
    .body {
      flex: 1 0 20rem;
      display: grid;
      grid-template-columns: minmax(0, 1fr) clamp(15rem, 35%, 22rem);
      grid-template-rows: minmax(0, 1fr);
      gap: var(--h-space-4);
    }
    .body.alone {
      grid-template-columns: minmax(0, 1fr);
    }
    .graph {
      min-width: 0;
      border: 1px solid var(--h-content-border-color);
      border-radius: var(--h-border-radius-md);
    }
    hx-flow {
      display: block;
      height: 100%;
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
    /* Its content gives the page no height: it scrolls by itself. */
    aside {
      contain: size;
      overflow: auto;
      padding: 0 var(--h-space-1) 0 var(--h-space-4);
      border-left: 1px solid var(--h-content-border-color);
    }
    aside[hidden] {
      display: none;
    }
    @media (width < 640px) {
      .body {
        flex: none;
        grid-template-columns: minmax(0, 1fr);
        grid-template-rows: auto;
      }
      .graph {
        height: 24rem;
      }
      aside {
        contain: none;
        overflow: visible;
        padding: 0;
        border-left: 0;
      }
    }
  `,
  template: `
    <hx-page-header [title]="name()" />
    <app-changed-in />
    @if (flows.failed()) {
      <p role="alert">The flows cannot be read.</p>
    }
    @if (entry(); as entry) {
      <p>{{ purpose() }}</p>
      <div class="controls">
        <div>
          <label for="version">Version</label>
          <hx-select
            inputId="version"
            optionLabel="label"
            optionValue="value"
            [options]="versions()"
            [value]="version()?.version ?? null"
            (valueChange)="choose($any($event))"
          />
        </div>
        @if (version()) {
          <label>
            <input
              hx-switch
              type="checkbox"
              role="switch"
              [checked]="all()"
              (change)="all.set($any($event.target).checked)"
            />
            Draw all disturbances
          </label>
          <button
            hx-button
            severity="secondary"
            type="button"
            aria-controls="flow-panel"
            [attr.aria-expanded]="open()"
            (click)="open.set(!open())"
          >
            {{ open() ? 'Hide panel' : 'Show panel' }}
          </button>
        }
      </div>
      @if (version(); as version) {
        <div class="body" [class.alone]="!open()">
          <div class="graph">
            @if (drawn().nodes.length) {
              <hx-flow
                [label]="'Flow ' + entry.name + ', version ' + version.version"
                [nodes]="drawn().nodes"
                [connections]="marks().connections"
                [chosen]="marks().chosen"
                [nodeSize]="size"
                grid
                (nodeChosen)="chooseStep($event)"
                (connectionChosen)="chooseLine($event)"
                (nothingChosen)="chooseNothing()"
              />
            }
          </div>
          <aside id="flow-panel" aria-label="Flow details" [hidden]="!open()">
            <app-flow-panel
              [flow]="entry.name"
              [version]="version"
              [routes]="routes()"
              [choice]="choice()"
            />
          </aside>
        </div>
      } @else {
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
  private readonly injector = inject(Injector);
  private readonly params = toSignal(this.route.paramMap, { requireSync: true });
  private readonly queryParams = toSignal(this.route.queryParamMap, { requireSync: true });
  private readonly flow = viewChild(HxFlow);
  protected readonly flows = injectFlowsPolled();
  protected readonly size = { width: 180, height: 80 };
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
