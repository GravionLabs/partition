import { ChangeDetectionStrategy, Component, computed, inject } from '@angular/core';
import { HxMessage } from '@gravionlabs/helix-ui';
import { StateStore } from '../data/state.store';
import { Ago } from './ago';
import { injectNow } from './page';
import { unreadableKey, unreadableWords } from './unreadable';

/** The repositories the reader of GitHub cannot read, on every page (docs/web-app.md). */
@Component({
  selector: 'app-unreadable-banner',
  imports: [Ago, HxMessage],
  changeDetection: ChangeDetectionStrategy.OnPush,
  styles: `
    :host {
      display: block;
      overflow-wrap: anywhere;
    }
    hx-message {
      display: block;
      margin-bottom: var(--h-space-2);
    }
    p {
      margin: 0;
    }
    .announce {
      position: absolute;
      width: 1px;
      height: 1px;
      overflow: hidden;
      clip-path: inset(50%);
      white-space: nowrap;
    }
  `,
  template: `
    <!-- Names the repositories only: a message with its age would be said again as it grows. -->
    <span class="announce" role="status">{{ announced() }}</span>
    @for (entry of entries(); track entry.key) {
      <hx-message severity="warn" icon="pi pi-exclamation-triangle" aria-live="off">
        <p><strong>{{ entry.repo }} cannot be read</strong></p>
        <p>{{ entry.why }}</p>
        <p>{{ entry.todo }}</p>
        <p>Failing since <app-ago [at]="entry.since" [now]="now()" /></p>
      </hx-message>
    }
  `,
})
export class UnreadableBanner {
  private readonly store = inject(StateStore);
  protected readonly now = injectNow();
  protected readonly entries = computed(() =>
    (this.store.state()?.unreadable_repos ?? []).map((e) => ({
      key: unreadableKey(e),
      repo: e.repo,
      since: e.since,
      ...unreadableWords(e),
    })),
  );
  protected readonly announced = computed(() =>
    this.entries()
      .map((e) => `${e.repo} cannot be read.`)
      .join(' '),
  );
}
