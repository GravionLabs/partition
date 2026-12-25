import { ChangeDetectionStrategy, Component, computed } from '@angular/core';
import { RouterLink } from '@angular/router';
import { HxCard, HxEmptyState, HxPageHeader } from '@gravionlabs/helix-ui';
import { injectFlowsPolled } from '../data/flows';
import { described, groups } from './catalog';
import { ChangedIn } from './changed-in';

/** The registered flows, in groups, each with what it is for. */
@Component({
  selector: 'app-flows-page',
  imports: [ChangedIn, HxCard, HxEmptyState, HxPageHeader, RouterLink],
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
    ul {
      margin: 0;
      padding: 0;
      list-style: none;
    }
    li + li {
      margin-top: var(--h-space-3);
    }
    li p {
      margin: var(--h-space-1) 0 0;
      color: var(--h-text-muted-color);
    }
    a {
      color: var(--h-primary-color);
      font-weight: 600;
    }
    a:focus-visible {
      outline: 2px solid var(--h-primary-color);
      outline-offset: 2px;
    }
  `,
  template: `
    <hx-page-header title="Flows" subtitle="What happens to an item?" />
    <app-changed-in />
    @if (flows.failed()) {
      <p role="alert">The flows cannot be read.</p>
    }
    @if (flows.value()) {
      @for (group of grouped(); track group.group) {
        <hx-card [title]="group.title" [headingLevel]="2" [attr.data-group]="group.group">
          <ul>
            @for (flow of group.flows; track flow.name) {
              <li [attr.data-flow]="flow.name">
                <a [routerLink]="['/flows', flow.name]" queryParamsHandling="preserve">{{
                  flow.name
                }}</a>
                <p>{{ flow.purpose }}</p>
              </li>
            }
          </ul>
        </hx-card>
      } @empty {
        <hx-empty-state icon="pi pi-sitemap" title="The dispatcher has no flow." />
      }
    } @else if (!flows.failed()) {
      <p role="status">Reading the flows …</p>
    }
  `,
})
export class FlowsPage {
  protected readonly flows = injectFlowsPolled();
  protected readonly grouped = computed(() => {
    const all = (this.flows.value()?.flows ?? []).map((f) => ({
      name: f.name,
      ...described(f.name),
    }));
    return groups
      .map((g) => ({ ...g, flows: all.filter((f) => f.group === g.group) }))
      .filter((g) => g.flows.length);
  });
}
