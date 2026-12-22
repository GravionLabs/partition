import { ChangeDetectionStrategy, Component, computed, inject } from '@angular/core';
import { HelixPageHeader } from '@gravionlabs/helix-shell';
import { DashboardStore } from '../data/dashboard.store';
import { KeepFocus } from './keep-focus';
import { injectNow, injectRepoFilter } from './page';
import { RepoFilter } from './repo-filter';
import { Rows } from './rows';
import { Today } from './today';
import { room } from './view';
import { Workers } from './workers';

/** The start page: what needs a person, what runs, what waits, and the workers. */
@Component({
  selector: 'app-control-room',
  imports: [HelixPageHeader, KeepFocus, RepoFilter, Rows, Today, Workers],
  changeDetection: ChangeDetectionStrategy.OnPush,
  styles: `
    :host {
      display: block;
      container-type: inline-size;
    }
    .columns {
      display: grid;
      grid-template-columns: minmax(0, 1fr);
      gap: 2rem;
    }
    @container (width >= 56rem) {
      .columns {
        grid-template-columns: minmax(0, 1fr) 18rem;
      }
    }
    .lists {
      container-type: inline-size;
      min-width: 0;
    }
    h2 {
      margin: 1.5rem 0 0.5rem;
      font-size: 1.125rem;
    }
    h2 span {
      margin-left: 0.5rem;
      font-weight: 400;
      opacity: 0.8;
    }
    section:first-child h2,
    aside h2 {
      margin-top: 0;
    }
    /* The only colored area. */
    .needs {
      padding: 0.75rem 1rem;
      border-radius: var(--h-border-radius-md);
      background: var(--h-amber-100);
      color: var(--h-amber-900);
      --h-primary-color: var(--h-amber-900);
      --h-content-border-color: var(--h-amber-300);
    }
    :host-context(.app-dark) .needs {
      background: var(--h-amber-950);
      color: var(--h-amber-200);
      --h-primary-color: var(--h-amber-200);
      --h-content-border-color: var(--h-amber-800);
    }
  `,
  template: `
    <helix-page-header title="Control room" subtitle="What needs a person?" />
    @if (nothing()) {
      <h2>Nothing here yet</h2>
      <p>
        This instance shows you no worker and no item. Start a worker, or let the dispatcher accept
        an issue; it appears here by itself.
      </p>
    } @else if (store.state(); as state) {
      <app-repo-filter [repo]="filter.repo()" [repos]="filter.repos()" />
      @if (lists(); as lists) {
        <div class="columns">
          <div class="lists" appKeepFocus>
            <section class="needs" aria-labelledby="needs">
              <h2 id="needs">
                Needs you <span>{{ lists.needs.length }}</span>
              </h2>
              <app-rows
                [rows]="lists.needs"
                empty="Nothing needs you."
                [now]="now()"
                [repos]="filter.named()"
              />
            </section>
            <section aria-labelledby="running">
              <h2 id="running">
                Running <span>{{ lists.running.length }}</span>
              </h2>
              <app-rows
                [rows]="lists.running"
                empty="Nothing is running."
                [now]="now()"
                [repos]="filter.named()"
              />
            </section>
            <section aria-labelledby="waiting">
              <h2 id="waiting">
                Waiting <span>{{ lists.waiting.length }}</span>
              </h2>
              <app-rows
                [rows]="lists.waiting"
                empty="Nothing is waiting."
                [now]="now()"
                [repos]="filter.named()"
              />
              @if (unread().length) {
                <p>
                  Not read yet, so what waits there is unknown:
                  {{ unread().join(', ') }}.
                </p>
              }
            </section>
          </div>
          <aside>
            <section aria-labelledby="workers">
              <h2 id="workers">
                Workers <span>{{ state.workers.length }}</span>
              </h2>
              <app-workers [workers]="state.workers" [now]="now()" />
            </section>
            <app-today [repo]="filter.repo()" [now]="now()" />
          </aside>
        </div>
      }
    }
  `,
})
export class ControlRoom {
  protected readonly store = inject(DashboardStore);
  protected readonly filter = injectRepoFilter();
  protected readonly now = injectNow();
  protected readonly nothing = computed(
    () => this.store.empty() && !this.store.state()?.blocked_issues?.length,
  );
  protected readonly lists = computed(() => {
    const state = this.store.state();
    return state && room(state, this.filter.repo());
  });
  protected readonly unread = computed(() =>
    (this.store.state()?.unread_repos ?? []).filter(
      (r) => !this.filter.repo() || r === this.filter.repo(),
    ),
  );
}
