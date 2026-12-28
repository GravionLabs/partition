import {
  afterNextRender,
  ChangeDetectionStrategy,
  Component,
  computed,
  DestroyRef,
  effect,
  ElementRef,
  inject,
  input,
  model,
  output,
  viewChild,
  viewChildren,
} from '@angular/core';
import { HxFlow, HxFlowNodeTemplate } from '@gravionlabs/helix-flow';
import { HxBadge, HxSwitch, HxTooltip } from '@gravionlabs/helix-ui';
import type { ReadEvent, ReadFlowVersion } from '../data/read';
import { span } from '../room/time';
import { diagram, type StepNode } from './diagram';

/** The keys by which `hx-flow` moves and zooms. */
const moves = new Set(['ArrowLeft', 'ArrowRight', 'ArrowUp', 'ArrowDown', '+', '=', '-']);

/**
 * The way of an item through its flow, as a diagram with how often the item was in each step and
 * took each way, and whether a session runs in the step it is in. It takes the height that is left
 * to it, and fits the flow anew when its size changes, unless the person zoomed or moved the view.
 */
@Component({
  selector: 'app-flow-diagram',
  imports: [HxBadge, HxFlow, HxFlowNodeTemplate, HxSwitch, HxTooltip],
  changeDetection: ChangeDetectionStrategy.OnPush,
  styles: `
    :host {
      display: flex;
      flex-direction: column;
      margin-top: var(--h-space-4);
    }
    /* The switch, and beside it what the page puts there. */
    .controls {
      display: flex;
      flex-wrap: wrap;
      align-items: center;
      gap: var(--h-space-2) var(--h-space-4);
      margin-bottom: var(--h-space-2);
    }
    label {
      display: flex;
      align-items: center;
      gap: var(--h-space-2);
    }
    /* Without a height to take, or in a low window, it has its least height. */
    .frame {
      flex: 1 0 20rem;
      border: 1px solid var(--h-content-border-color);
      border-radius: var(--h-border-radius-md);
    }
    /* The whole of the node, so that the tooltip opens wherever the pointer is on it. */
    .step {
      position: absolute;
      inset: 0;
      display: flex;
      flex-direction: column;
      padding: var(--h-space-2) var(--h-space-3);
    }
    /* A pill, where the flow starts or ends, is narrower at its sides. */
    .step.pill {
      justify-content: center;
      padding-inline: 1.75rem;
    }
    .step .hx-flow-row {
      align-items: center;
    }
    .step .hx-flow-state,
    .step hx-badge {
      margin-inline-start: auto;
    }
    .step .hx-flow-state {
      display: flex;
      align-items: center;
      gap: var(--h-space-1);
      white-space: nowrap;
    }
    /* Stands still with reduced motion, as everything does (accessibility.css). */
    .running .pi {
      animation: beat 1.2s ease-in-out infinite;
    }
    @keyframes beat {
      50% {
        transform: scale(0.6);
      }
    }
  `,
  template: `
    <div class="controls">
      <label>
        <input
          hx-switch
          type="checkbox"
          role="switch"
          [checked]="all()"
          (change)="showAll($any($event.target).checked)"
        />
        Show all disturbances
      </label>
      <ng-content />
    </div>
    <hx-flow
      class="frame"
      label="Way of the item"
      [nodes]="drawn().nodes"
      [connections]="drawn().connections"
      [nodeSize]="size"
      grid
      (nodeChosen)="chosen.emit($event.id)"
      (wheel)="wheeled()"
      (pointermove)="dragged($event)"
      (click)="clicked($event)"
      (dblclick)="doubleClicked($event)"
      (keydown)="pressed($event)"
      (focusin)="focused($event)"
      (focusout)="hideTooltips()"
    >
      <ng-template [hxFlowNode]="drawn().nodes" let-node let-state="state">
        <div
          #step
          class="step"
          [class.pill]="node.shape !== 'card'"
          [hx-tooltip]="node.tip"
          [hxTooltipShowDelay]="tooltipDelay"
        >
          <span class="hx-flow-row">
            <span class="hx-flow-type">
              <span class="hx-flow-icon" aria-hidden="true"><span [class]="node.icon"></span></span>
              <span class="hx-flow-kind">{{ node.kind }}</span>
              @if (node.optional && !node.work) {
                <span class="hx-flow-optional">optional</span>
              }
            </span>
            @if (node.work === 'running') {
              <span class="hx-flow-state running">
                <span class="pi pi-play" aria-hidden="true"></span>
                running · {{ lasted(node.since!) }}
              </span>
            } @else if (node.work === 'waiting') {
              <span class="hx-flow-state">
                <span class="pi pi-clock" aria-hidden="true"></span>
                waiting
              </span>
            } @else {
              <span class="hx-flow-state">{{ state }}</span>
            }
          </span>
          <span class="hx-flow-row">
            <span class="hx-flow-label">{{ node.label }}</span>
            <!-- Beside the kind there is no room for it and the word of the work. -->
            @if (node.optional && node.work) {
              <span class="hx-flow-optional">optional</span>
            }
            @if (node.passes) {
              <hx-badge [value]="node.passes + '×'" />
            }
          </span>
        </div>
      </ng-template>
    </hx-flow>
  `,
})
export class FlowDiagram {
  readonly flow = input.required<ReadFlowVersion>();
  /** The step the item is in. */
  readonly current = input.required<string>();
  readonly events = input.required<ReadEvent[]>();
  /** The time by which a running session is measured, in milliseconds. */
  readonly now = input.required<number>();
  /** Whether every disturbance is drawn, also those the item did not meet. */
  readonly all = model(false);
  /** The name of the step a person chose. */
  readonly chosen = output<string>();

  protected readonly size = { width: 200, height: 80 };
  protected readonly drawn = computed(
    () =>
      diagram(this.flow(), this.current(), this.events(), this.all()) ?? {
        nodes: [] as StepNode[],
        connections: [],
      },
  );
  /** Lets hx-flow bring a step that got the focus into view before its tooltip is placed. */
  protected readonly tooltipDelay = 200;
  /** The person zoomed or moved the view: it is theirs until they fit it again. */
  protected touched = false;

  private readonly graph = viewChild.required(HxFlow);
  private readonly frame = viewChild.required(HxFlow, { read: ElementRef<HTMLElement> });
  /** The content of each step, and its tooltip, in the same order. */
  private readonly steps = viewChildren<ElementRef<HTMLElement>>('step');
  private readonly tooltips = viewChildren(HxTooltip);

  constructor() {
    // hx-flow fits the view anew when a step is added, as one the item just met is. It does so
    // with `fit(false)`; its button and key, which the person uses, call `fit()`.
    effect(() => {
      const graph = this.graph();
      const fit = graph.fit.bind(graph);
      graph.fit = (animated = true) => {
        if (animated) {
          this.touched = false;
        }
        if (!this.touched) {
          fit(animated);
        }
      };
    });
    // hx-flow itself fits no new size.
    let observer: ResizeObserver | undefined;
    afterNextRender(() => {
      if (typeof ResizeObserver !== 'undefined') {
        observer = new ResizeObserver(() => this.graph().fit(false));
        observer.observe(this.frame().nativeElement);
      }
    });
    inject(DestroyRef).onDestroy(() => observer?.disconnect());
  }

  /** How long a session has run that began at `since`; the clocks may put that just ahead. */
  protected lasted(since: number): string {
    return span(since, Math.max(since, this.now()));
  }

  /**
   * The keyboard reaches a step on the node of hx-flow, around the content that has the tooltip,
   * which therefore does not hear of it.
   */
  protected focused(event: FocusEvent): void {
    const node = event.target as Element;
    if (node.hasAttribute('data-node-id')) {
      const at = this.steps().findIndex((step) => node.contains(step.nativeElement));
      this.tooltips()[at]?.show();
    }
  }

  protected hideTooltips(): void {
    this.tooltips().forEach((tooltip) => tooltip.hide());
  }

  protected showAll(all: boolean): void {
    // Asked for by the person: the whole of what is shown then is fitted.
    this.touched = false;
    this.all.set(all);
  }

  protected wheeled(): void {
    this.touched = true;
    this.hideTooltips();
  }

  /** A drag moves the view; a press that only chooses a step does not. */
  protected dragged(event: PointerEvent): void {
    if (event.buttons) {
      this.touched = true;
    }
  }

  protected clicked(event: Event): void {
    // The zoom buttons of hx-flow, by their names.
    if ((event.target as Element).closest('button[aria-label^="Zoom"]')) {
      this.touched = true;
    }
  }

  /** A double click zooms, except on a step. */
  protected doubleClicked(event: Event): void {
    const target = event.target as Element;
    if (target.closest('f-flow') && !target.closest('[fNode]')) {
      this.touched = true;
    }
  }

  protected pressed(event: KeyboardEvent): void {
    if (moves.has(event.key)) {
      this.touched = true;
    }
    // A tooltip does not move with the view, and Escape closes it.
    if (moves.has(event.key) || event.key === 'Escape' || event.key === '0') {
      this.hideTooltips();
    }
  }
}
