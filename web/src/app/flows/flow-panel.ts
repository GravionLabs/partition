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
  signal,
  untracked,
  viewChild,
} from '@angular/core';
import { NgTemplateOutlet } from '@angular/common';
import { RouterLink } from '@angular/router';
import { HxList, HxListRow, HxPanel } from '@gravionlabs/helix-ui';
import type { ReadFlows, ReadFlowVersion } from '../data/read';
import type { Card } from '../room/board-view';
import { fromSteps } from '../item/diagram';
import { choiceKey, choiceQuery, type FlowChoice } from './choice';
import { RouteList } from './route-list';

type Step = ReadFlowVersion['steps'][number];
type Transition = ReadFlowVersion['transitions'][number];

/** The transitions from one step to another; two disturbances may differ by their cause alone. */
interface Way {
  from: string;
  to: string;
  key: string;
  transitions: Transition[];
}

const kinds: Record<Step['kind'], string> = {
  start: 'the start',
  session: 'a session',
  wait: 'waits',
  merge: 'the merge',
  person: 'waits for a person',
  end: 'an end',
};

const rolesOf = (step: Step) => [step.role, ...(step.other_roles ?? [])].filter(Boolean);

function kindWords(step: Step): string {
  const roles = rolesOf(step);
  const kind = kinds[step.kind] ?? step.kind;
  return roles.length ? `${kind} of the role ${roles.join(' or ')}` : kind;
}

function ways(transitions: Transition[]): Way[] {
  const found = new Map<string, Way>();
  for (const t of transitions) {
    const key = choiceKey({ from: t.from, to: t.to });
    const way = found.get(key) ?? { from: t.from, to: t.to, key, transitions: [] };
    way.transitions.push(t);
    found.set(key, way);
  }
  return [...found.values()];
}

/**
 * The way from one step to another as a line of the graph stands for it: the transitions between
 * the two and those from every step, which leave the first one too. Where there are only the
 * latter, it is the way from every step, as its row of the list has it.
 */
function wayOf(version: ReadFlowVersion, from: string, to: string): Way | undefined {
  const every = fromSteps(version, '*', to).includes(from) ? '*' : from;
  const transitions = version.transitions.filter(
    (t) => t.to === to && (t.from === from || t.from === every),
  );
  if (!transitions.length) {
    return undefined;
  }
  const start = transitions.some((t) => t.from === from) ? from : every;
  return { from: start, to, key: choiceKey({ from: start, to }), transitions };
}

/**
 * The lists of a version of a flow (steps, transitions, routes) and, for a choice of the address,
 * the properties of a step, with its open items where the page shows them, or of a transition. A
 * choice the version does not have shows the lists.
 * When the choice changes, the focus goes to the properties, or back to the row of what was open.
 */
@Component({
  selector: 'app-flow-panel',
  imports: [HxList, HxListRow, HxPanel, NgTemplateOutlet, RouteList, RouterLink],
  changeDetection: ChangeDetectionStrategy.OnPush,
  styles: `
    :host {
      display: block;
      overflow-wrap: anywhere;
    }
    h2,
    h3 {
      margin: var(--h-space-4) 0 var(--h-space-2);
      font-size: var(--h-font-size-lg);
    }
    h3 {
      font-size: var(--h-font-size-md);
    }
    section:first-child > h2 {
      margin-top: 0;
    }
    ul {
      margin: 0;
      padding: 0;
      list-style: none;
    }
    li + li {
      margin-top: var(--h-space-1);
    }
    a[hx-list-row] {
      display: block;
      text-decoration: none;
    }
    .cause {
      display: block;
      color: var(--h-text-muted-color);
    }
    hx-panel,
    app-route-list {
      display: block;
      margin-top: var(--h-space-4);
    }
    dt {
      color: var(--h-text-muted-color);
    }
    dd {
      margin: 0 0 var(--h-space-2);
    }
    .muted {
      color: var(--h-text-muted-color);
    }
    .back {
      display: inline-block;
      margin-bottom: var(--h-space-2);
      color: var(--h-primary-color);
    }
    .back:focus-visible,
    h2:focus-visible {
      outline: 2px solid var(--h-primary-color);
      outline-offset: 2px;
    }
  `,
  template: `
    <ng-template #row let-way>
      <a
        hx-list-row
        [routerLink]="[]"
        [queryParams]="query({ from: way.from, to: way.to })"
        queryParamsHandling="merge"
        [attr.data-key]="way.key"
        [current]="way.key === marked() ? 'true' : false"
      >
        <strong>{{ name(way.from) }} → {{ way.to }}</strong>
        @for (t of way.transitions; track $index) {
          &ngsp;<span class="cause">{{ t.cause }}</span>
        }
      </a>
    </ng-template>

    @if (shownStep() || shownWay()) {
      <a
        class="back"
        [routerLink]="[]"
        [queryParams]="query(null)"
        queryParamsHandling="merge"
        >Back to the lists</a
      >
    }
    @if (shownStep(); as step) {
      <section data-part="step">
        <h2 #heading tabindex="-1">{{ step.name }}</h2>
        <dl>
          <dt>Kind</dt>
          <dd>{{ kind(step) }}</dd>
          <dt>Roles</dt>
          <dd>{{ roles(step) }}</dd>
        </dl>
        @if (items(); as cards) {
          <section data-part="items">
            <h3>Open items</h3>
            @if (cards.length) {
              <hx-list aria-label="Open items">
                <ul>
                  @for (card of cards; track card.row.id) {
                    <li>
                      <a
                        hx-list-row
                        [routerLink]="card.row.route"
                        [queryParams]="leaving"
                        queryParamsHandling="merge"
                      >
                        <strong>#{{ card.row.number }}</strong>
                        &ngsp;<span>{{ card.row.title || 'No title' }}</span>
                        @if (named()) {
                          &ngsp;<span class="cause">{{ card.row.repo }}</span>
                        }
                      </a>
                    </li>
                  }
                </ul>
              </hx-list>
            } @else {
              <p class="muted">None.</p>
            }
          </section>
        }
        @for (side of sides(); track side.title) {
          <section [attr.data-part]="side.part">
            <h3>{{ side.title }}</h3>
            @if (side.transitions.length) {
              <hx-list [attr.aria-label]="side.title">
                <ul>
                  @for (t of side.transitions; track $index) {
                    <li>
                      <a
                        hx-list-row
                        [routerLink]="[]"
                        [queryParams]="query({ from: t.from, to: t.to })"
                        queryParamsHandling="merge"
                      >
                        <strong>{{ name(t.from) }} → {{ t.to }}</strong>
                        &ngsp;<span class="cause">{{ t.cause }}</span>
                      </a>
                    </li>
                  }
                </ul>
              </hx-list>
            } @else {
              <p class="muted">None.</p>
            }
          </section>
        }
      </section>
    } @else if (shownWay(); as way) {
      <section data-part="transition">
        <h2 #heading tabindex="-1">{{ name(way.from) }} → {{ way.to }}</h2>
        <dl>
          <dt>From</dt>
          <dd>{{ name(way.from) }}</dd>
          <dt>To</dt>
          <dd>{{ way.to }}</dd>
        </dl>
        <ul>
          @for (t of way.transitions; track $index) {
            <li>
              <dl>
                @if (t.from !== way.from) {
                  <dt>From</dt>
                  <dd>{{ name(t.from) }}</dd>
                }
                <dt>Cause</dt>
                <dd>{{ t.cause }}</dd>
                <dt>Disturbance</dt>
                <dd>{{ t.disturbance ? 'Yes' : 'No' }}</dd>
              </dl>
            </li>
          }
        </ul>
      </section>
    } @else {
      <section data-part="steps">
        <h2>Steps</h2>
        @if (version().steps.length) {
          <hx-list aria-label="Steps">
            <ul>
              @for (step of version().steps; track step.name) {
                <li [attr.data-step]="step.name">
                  <a
                    hx-list-row
                    [routerLink]="[]"
                    [queryParams]="query({ step: step.name })"
                    queryParamsHandling="merge"
                    [attr.data-key]="key(step.name)"
                    [current]="key(step.name) === marked() ? 'true' : false"
                  >
                    <strong>{{ step.name }}</strong>
                    &ngsp;<span class="muted">· {{ words(step) }}</span>
                  </a>
                </li>
              }
            </ul>
          </hx-list>
        } @else {
          <p>The dispatcher describes no step of this version.</p>
        }
      </section>
      <section data-part="transitions">
        <h2>Transitions</h2>
        @if (normal().length) {
          <hx-list aria-label="Transitions">
            <ul>
              @for (way of normal(); track way.key) {
                <li><ng-container *ngTemplateOutlet="row; context: { $implicit: way }" /></li>
              }
            </ul>
          </hx-list>
        } @else {
          <p>The dispatcher describes no transition of this version.</p>
        }
        @if (disturbances().length) {
          <hx-panel
            [header]="'Disturbances (' + disturbanceCount() + ')'"
            toggleable
            [collapsed]="folded()"
            (collapsedChange)="folded.set($event)"
          >
            <hx-list aria-label="Disturbances">
              <ul>
                @for (way of disturbances(); track way.key) {
                  <li><ng-container *ngTemplateOutlet="row; context: { $implicit: way }" /></li>
                }
              </ul>
            </hx-list>
          </hx-panel>
        }
      </section>
      <app-route-list data-part="routes" [flow]="flow()" [routes]="routes()" />
    }
  `,
})
export class FlowPanel {
  readonly flow = input.required<string>();
  readonly version = input.required<ReadFlowVersion>();
  readonly routes = input.required<ReadFlows['routes']>();
  /** The choice of the address, whether the version has it or not. */
  readonly choice = input.required<FlowChoice | null>();
  /** The open items of the chosen step; null where the page shows no items. */
  readonly items = input<Card[] | null>(null);
  /** Whether an item has to name its repository. */
  readonly named = input(false);

  protected readonly query = choiceQuery;
  /** What a link to an item leaves of the address: the repository filter, not this page's own. */
  protected readonly leaving = { ...choiceQuery(null), items: null };
  protected readonly words = kindWords;
  /** The key of the row of what was open. */
  protected readonly marked = signal<string | null>(null);
  protected readonly folded = signal(true);

  private readonly host = inject<ElementRef<HTMLElement>>(ElementRef).nativeElement;
  private readonly injector = inject(Injector);
  private readonly heading = viewChild<ElementRef<HTMLElement>>('heading');
  /** The key of the last choice; undefined before the first, which moves no focus. */
  private previous: string | null | undefined;
  /** The key of the row of the last choice. */
  private row: string | null = null;

  protected readonly shownStep = computed(() => {
    const choice = this.choice();
    return choice && 'step' in choice
      ? this.version().steps.find((s) => s.name === choice.step)
      : undefined;
  });
  protected readonly shownWay = computed(() => {
    const choice = this.choice();
    if (!choice || 'step' in choice) {
      return undefined;
    }
    return wayOf(this.version(), choice.from, choice.to);
  });
  /** The ways into and out of the chosen step; a way from every step leaves it too. */
  protected readonly sides = computed(() => {
    const version = this.version();
    const step = this.shownStep()?.name ?? '';
    return [
      {
        part: 'in',
        title: 'Ways in',
        transitions: version.transitions.filter((t) => t.to === step),
      },
      {
        part: 'out',
        title: 'Ways out',
        transitions: version.transitions.filter((t) =>
          fromSteps(version, t.from, t.to).includes(step),
        ),
      },
    ];
  });
  protected readonly normal = computed(() =>
    ways(this.version().transitions.filter((t) => !t.disturbance)),
  );
  protected readonly disturbances = computed(() =>
    ways(this.version().transitions.filter((t) => t.disturbance)),
  );
  protected readonly disturbanceCount = computed(
    () => this.version().transitions.filter((t) => t.disturbance).length,
  );

  constructor() {
    effect(() => {
      const choice = this.choice();
      const key = choice && choiceKey(choice);
      // A line of the graph may open the way from every step, whose row has another key.
      const row = this.shownWay()?.key ?? key;
      untracked(() => this.follow(key, row));
    });
  }

  protected key(step: string): string {
    return choiceKey({ step });
  }

  protected name(from: string): string {
    return from === '*' ? 'every step' : from;
  }

  protected kind(step: Step): string {
    return kinds[step.kind] ?? step.kind;
  }

  protected roles(step: Step): string {
    return rolesOf(step).join(' or ') || 'none';
  }

  private follow(key: string | null, row: string | null): void {
    const previous = this.previous;
    const left = this.row;
    this.previous = key;
    this.row = row;
    if (previous === undefined || previous === key) {
      return;
    }
    if (key === null) {
      this.marked.set(left);
      // A row of the folded disturbances has to be in sight to take the focus.
      if (
        this.disturbances().some((w) => w.key === left) &&
        !this.normal().some((w) => w.key === left)
      ) {
        this.folded.set(false);
      }
    }
    afterNextRender(
      () => {
        const target =
          key === null
            ? [...this.host.querySelectorAll<HTMLElement>('[data-key]')].find(
                (row) => row.dataset['key'] === left,
              )
            : this.heading()?.nativeElement;
        target?.focus();
      },
      { injector: this.injector },
    );
  }
}
