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
} from '@angular/core';
import { HxFlow, type HxFlowNode } from '@gravionlabs/helix-flow';
import { HxSwitch } from '@gravionlabs/helix-ui';
import type { ReadEvent, ReadFlowVersion } from '../data/read';
import { diagram } from './diagram';

/** The keys by which `hx-flow` moves and zooms. */
const moves = new Set(['ArrowLeft', 'ArrowRight', 'ArrowUp', 'ArrowDown', '+', '=', '-']);

/**
 * The way of an item through its flow, as a diagram. It takes the height that is left to it, and
 * fits the flow anew when its size changes, unless the person zoomed or moved the view.
 */
@Component({
  selector: 'app-flow-diagram',
  imports: [HxFlow, HxSwitch],
  changeDetection: ChangeDetectionStrategy.OnPush,
  styles: `
    :host {
      display: flex;
      flex-direction: column;
      margin-top: var(--h-space-4);
    }
    label {
      display: flex;
      align-items: center;
      gap: var(--h-space-2);
      margin-bottom: var(--h-space-2);
    }
    /* Without a height to take, or in a low window, it has its least height. */
    .frame {
      flex: 1 0 20rem;
      border: 1px solid var(--h-content-border-color);
      border-radius: var(--h-border-radius-md);
    }
  `,
  template: `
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
    <hx-flow
      class="frame"
      label="Way of the item"
      [nodes]="drawn().nodes"
      [connections]="drawn().connections"
      [nodeSize]="size"
      (nodeChosen)="chosen.emit($event.id)"
      (wheel)="touched = true"
      (pointermove)="dragged($event)"
      (click)="clicked($event)"
      (dblclick)="doubleClicked($event)"
      (keydown)="pressed($event)"
    />
  `,
})
export class FlowDiagram {
  readonly flow = input.required<ReadFlowVersion>();
  /** The step the item is in. */
  readonly current = input.required<string>();
  readonly events = input.required<ReadEvent[]>();
  /** Whether every disturbance is drawn, also those the item did not meet. */
  readonly all = model(false);
  /** The name of the step a person chose. */
  readonly chosen = output<string>();

  protected readonly size = { width: 160, height: 80 };
  protected readonly drawn = computed(
    () =>
      diagram(this.flow(), this.current(), this.events(), this.all()) ?? {
        nodes: [] as HxFlowNode[],
        connections: [],
      },
  );
  /** The person zoomed or moved the view: it is theirs until they fit it again. */
  protected touched = false;

  private readonly graph = viewChild.required(HxFlow);
  private readonly frame = viewChild.required(HxFlow, { read: ElementRef<HTMLElement> });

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

  protected showAll(all: boolean): void {
    // Asked for by the person: the whole of what is shown then is fitted.
    this.touched = false;
    this.all.set(all);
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
  }
}
