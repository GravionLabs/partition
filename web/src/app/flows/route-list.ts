import { ChangeDetectionStrategy, Component, computed, input } from '@angular/core';
import { RouterLink } from '@angular/router';
import type { ReadFlows } from '../data/read';
import { described } from './catalog';

type Route = ReadFlows['routes'][number];

/** The routes that lead to a flow. */
@Component({
  selector: 'app-route-list',
  imports: [RouterLink],
  changeDetection: ChangeDetectionStrategy.OnPush,
  styles: `
    :host {
      display: block;
      overflow-wrap: anywhere;
    }
    h2 {
      margin: 0 0 var(--h-space-2);
      font-size: var(--h-font-size-lg);
    }
    ul {
      margin: 0;
      padding: 0;
      list-style: none;
    }
    li + li {
      margin-top: var(--h-space-3);
    }
    p {
      margin: var(--h-space-1) 0;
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
    <h2>Routes to this flow</h2>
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
            <a [routerLink]="['/flows', flow(), route.version]" queryParamsHandling="preserve"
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
  `,
})
export class RouteList {
  readonly flow = input.required<string>();
  readonly routes = input.required<Route[]>();

  protected readonly noRoute = computed(() => {
    switch (described(this.flow()).group) {
      case 'tasks':
        return 'No route leads to a task flow: no issue is given to it.';
      case 'release':
        return 'No route leads to this flow: a release is requested for a repository.';
      default:
        return 'No route you may see leads to this flow.';
    }
  });
}
