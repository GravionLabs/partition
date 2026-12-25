import { ChangeDetectionStrategy, Component, computed, inject, signal } from '@angular/core';
import { toSignal } from '@angular/core/rxjs-interop';
import { ActivatedRoute, Router, RouterLink } from '@angular/router';
import { HxFlow } from '@gravionlabs/helix-flow';
import { HxCard, HxPageHeader, HxPanel, HxSelect, HxSwitch, HxTag } from '@gravionlabs/helix-ui';
import { injectFlowsPolled } from '../data/flows';
import type { ReadFlowVersion } from '../data/read';
import { described } from './catalog';
import { ChangedIn } from './changed-in';
import { graph } from './graph';

type Step = ReadFlowVersion['steps'][number];

const kinds: Record<Step['kind'], string> = {
  start: 'the start',
  session: 'a session',
  wait: 'waits',
  merge: 'the merge',
  person: 'waits for a person',
  end: 'an end',
};

function kindWords(step: Step): string {
  const roles = [step.role, ...(step.other_roles ?? [])].filter(Boolean);
  const kind = kinds[step.kind] ?? step.kind;
  return roles.length ? `${kind} of the role ${roles.join(' or ')}` : kind;
}

/** One version of a flow: drawn, as text, and the routes that lead to the flow. */
@Component({
  selector: 'app-flow-page',
  imports: [
    ChangedIn,
    HxCard,
    HxFlow,
    HxPageHeader,
    HxPanel,
    HxSelect,
    HxSwitch,
    HxTag,
    RouterLink,
  ],
  changeDetection: ChangeDetectionStrategy.OnPush,
  styles: `
    :host {
      display: block;
      min-width: 0;
    }
    hx-card {
      display: block;
      margin-bottom: var(--h-space-4);
      overflow-wrap: anywhere;
    }
    .controls {
      display: flex;
      flex-wrap: wrap;
      align-items: center;
      gap: var(--h-space-2) var(--h-space-4);
      margin-bottom: var(--h-space-2);
    }
    .controls > * {
      display: flex;
      align-items: center;
      gap: var(--h-space-2);
    }
    .frame {
      margin-bottom: var(--h-space-4);
      border: 1px solid var(--h-content-border-color);
      border-radius: var(--h-border-radius-md);
    }
    ul {
      margin: 0;
      padding: 0;
      list-style: none;
    }
    hx-panel {
      display: block;
      margin-top: var(--h-space-4);
    }
    li + li {
      margin-top: var(--h-space-3);
    }
    p {
      margin: var(--h-space-1) 0;
    }
    .muted {
      color: var(--h-text-muted-color);
    }
    a {
      color: var(--h-primary-color);
    }
    a:focus-visible {
      outline: 2px solid var(--h-primary-color);
      outline-offset: 2px;
    }
  `,
  template: `
    <hx-page-header [title]="name()" [breadcrumb]="trail()" />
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
        }
      </div>
      @if (version(); as version) {
        @if (drawn().nodes.length) {
          <hx-flow
            class="frame"
            [label]="'Flow ' + entry.name + ', version ' + version.version"
            [nodes]="drawn().nodes"
            [connections]="drawn().connections"
            [nodeSize]="size"
          />
        }
        <hx-card title="Steps" [headingLevel]="2" data-part="steps">
          <ul>
            @for (step of version.steps; track step.name) {
              <li [attr.data-step]="step.name">
                <strong>{{ step.name }}</strong>
                &ngsp;<span class="muted">· {{ words(step) }}</span>
                @if (step.optional) {
                  &ngsp;<hx-tag severity="secondary" value="A policy may switch it off" />
                }
              </li>
            } @empty {
              <li>The dispatcher describes no step of this version.</li>
            }
          </ul>
        </hx-card>
        <hx-card title="Transitions" [headingLevel]="2" data-part="transitions">
          <ul>
            @for (t of normal(); track $index) {
              <li>
                <strong>{{ t.from }} → {{ t.to }}</strong>
                <p>{{ t.cause }}</p>
              </li>
            } @empty {
              <li>The dispatcher describes no transition of this version.</li>
            }
          </ul>
          @if (disturbances().length) {
            <hx-panel
              [header]="'Disturbances (' + disturbances().length + ')'"
              toggleable
              [collapsed]="true"
            >
              <ul>
                @for (t of disturbances(); track $index) {
                  <li>
                    <strong>{{ t.from === '*' ? 'every step' : t.from }} → {{ t.to }}</strong>
                    <p>{{ t.cause }}</p>
                  </li>
                }
              </ul>
            </hx-panel>
          }
        </hx-card>
      } @else {
        <p role="alert">There is no version {{ asked() }} of this flow.</p>
      }
      <hx-card title="Routes to this flow" [headingLevel]="2" data-part="routes">
        <ul>
          @for (route of routes(); track $index) {
            <li class="route">
              <strong>{{
                route.repo && route.label
                  ? route.repo + ', label ' + route.label
                  : route.repo
                    ? 'Repository ' + route.repo
                    : route.label
                      ? 'Label ' + route.label
                      : 'Default route: every other issue'
              }}</strong>
              <p>
                Policy {{ route.policy }} · new items start on
                <a
                  [routerLink]="['/flows', entry.name, route.version]"
                  queryParamsHandling="preserve"
                  >version {{ route.version }}</a
                >
              </p>
              <p>Steps switched off: {{ route.steps_off.join(', ') || 'none' }}</p>
              <p>Additional gates: {{ route.gates.join(', ') || 'none' }}</p>
            </li>
          } @empty {
            <li class="none">{{ noRoute() }}</li>
          }
        </ul>
      </hx-card>
    } @else if (flows.value()) {
      <p role="alert">There is no flow {{ name() }}.</p>
    } @else if (!flows.failed()) {
      <p role="status">Reading the flows …</p>
    }
  `,
})
export class FlowPage {
  private readonly router = inject(Router);
  private readonly params = toSignal(inject(ActivatedRoute).paramMap, {
    requireSync: true,
  });
  protected readonly flows = injectFlowsPolled();
  protected readonly size = { width: 160, height: 80 };
  protected readonly all = signal(false);
  protected readonly words = kindWords;

  protected readonly name = computed(() => this.params().get('name') ?? '');
  /** The version of the address; null for the latest. */
  protected readonly asked = computed(() => this.params().get('version'));
  protected readonly trail = computed(() => [
    {
      label: 'Flows',
      routerLink: '/flows',
      queryParamsHandling: 'preserve' as const,
    },
    { label: this.name() },
  ]);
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
  protected readonly normal = computed(() =>
    (this.version()?.transitions ?? []).filter((t) => !t.disturbance),
  );
  protected readonly disturbances = computed(() =>
    (this.version()?.transitions ?? []).filter((t) => t.disturbance),
  );
  protected readonly routes = computed(() =>
    (this.flows.value()?.routes ?? []).filter((r) => r.flow === this.name()),
  );
  protected readonly noRoute = computed(() => {
    switch (described(this.name()).group) {
      case 'tasks':
        return 'No route leads to a task flow: no issue is given to it.';
      case 'release':
        return 'No route leads to this flow: a release is requested for a repository.';
      default:
        return 'No route you may see leads to this flow.';
    }
  });

  protected choose(version: number | null): void {
    if (version !== null && version !== this.version()?.version) {
      void this.router.navigate(['/flows', this.name(), version], {
        queryParamsHandling: 'preserve',
      });
    }
  }
}
