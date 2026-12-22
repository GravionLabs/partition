import { ChangeDetectionStrategy, Component, inject } from '@angular/core';
import { HelixPageHeader } from '@gravionlabs/helix-shell';
import { DashboardStore } from './data/dashboard.store';

/** The start page. Its content comes with the pages of the control room. */
@Component({
  selector: 'app-start',
  imports: [HelixPageHeader],
  changeDetection: ChangeDetectionStrategy.OnPush,
  template: `
    <helix-page-header title="Control room" subtitle="What needs a person?" />
    @if (store.empty()) {
      <h2>Nothing here yet</h2>
      <p>
        This instance shows you no worker and no item. Start a worker, or let the dispatcher accept
        an issue; it appears here by itself.
      </p>
    } @else {
      <p>This page shows no data yet.</p>
    }
  `,
})
export class Start {
  protected readonly store = inject(DashboardStore);
}
