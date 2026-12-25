import { ChangeDetectionStrategy, Component, input } from '@angular/core';
import { RouterLink } from '@angular/router';
import type { ReadLease, ReadWorker } from '../data/read';
import { number } from './format';
import { Ago } from './ago';
import { GitHubLink } from './github-link';
import { itemPage, silent } from './view';

/** The workers with their slots, tags, last heartbeat and accounts at a limit. */
@Component({
  selector: 'app-workers',
  imports: [Ago, GitHubLink, RouterLink],
  changeDetection: ChangeDetectionStrategy.OnPush,
  styles: `
    ul {
      list-style: none;
      margin: 0;
      padding: 0;
    }
    li {
      border-top: 1px solid var(--h-content-border-color);
      padding: 0.75rem 0;
      overflow-wrap: anywhere;
    }
    p {
      margin: 0.125rem 0;
      font-size: 0.875rem;
      opacity: 0.8;
    }
    /* Side by side, as on the page of the workers. */
    :host(.wide) ul {
      display: grid;
      grid-template-columns: repeat(auto-fill, minmax(min(16rem, 100%), 1fr));
      column-gap: 2rem;
    }
    .session {
      display: flex;
      align-items: center;
      gap: 0.25rem;
    }
    a {
      color: var(--h-primary-color);
    }
    a:focus-visible {
      outline: 2px solid var(--h-primary-color);
      outline-offset: 2px;
    }
    .slots {
      display: flex;
      gap: 0.25rem;
      margin: 0.5rem 0;
    }
    .slots i {
      flex: 1;
      height: 0.75rem;
      border: 1px solid var(--h-primary-color);
      border-radius: 3px;
    }
    .slots .on {
      background: var(--h-primary-color);
    }
    .silent {
      margin-left: 0.5rem;
      padding: 0 0.5rem;
      border: 1px solid currentColor;
      border-radius: var(--h-border-radius-md);
      font-size: 0.875rem;
    }
  `,
  template: `
    @if (workers().length) {
      <ul>
        @for (w of workers(); track w.user + '/' + w.name) {
          <li>
            <strong>{{ w.name }}</strong>
            @if (isSilent(w)) {
              <span class="silent">silent</span>
            }
            <div class="slots" aria-hidden="true">
              @for (slot of slots(w); track $index) {
                <i [class.on]="slot"></i>
              }
            </div>
            <p>
              {{ number(w.used) }} of {{ number(w.slots) }} slots in use · user
              {{ w.user }}
            </p>
            <p>Tags: {{ w.tags.join(', ') || 'none' }}</p>
            @if (sessions()) {
              @let held = heldBy(w);
              @for (s of held.shown; track s.lease) {
                <p class="session">
                  <span>
                    <a
                      [routerLink]="page(s)"
                      queryParamsHandling="preserve"
                      [attr.data-key]="s.repo + '#' + s.number"
                      >{{ repos() ? s.repo : '' }}#{{ s.number }} {{ s.role }}</a
                    >, since <app-ago [at]="s.since" [now]="now()" />
                  </span>
                  <app-github-link [repo]="s.repo" [number]="s.number" />
                </p>
              }
              @if (held.outside) {
                <p>
                  {{ number(held.outside) }}
                  {{ held.outside === 1 ? 'session' : 'sessions' }} outside this filter
                </p>
              } @else if (!held.shown.length) {
                <p>No session.</p>
              }
            }
            <p>
              @if (w.last_seen) {
                Last heartbeat <app-ago [at]="w.last_seen" [now]="now()" />
              } @else {
                Never seen
              }
            </p>
            @for (limit of w.accounts_at_limit; track limit.harness + '/' + limit.account) {
              <p>
                At its limit: {{ limit.harness }} account {{ limit.account }}
                @if (limit.resets_at) {
                  , resets <app-ago [at]="limit.resets_at" [now]="now()" />
                }
              </p>
            }
          </li>
        }
      </ul>
    } @else {
      <p>No worker.</p>
    }
  `,
})
export class Workers {
  protected readonly number = number;
  readonly workers = input.required<ReadWorker[]>();
  readonly now = input.required<number>();
  /** The sessions of all workers; without them none is listed. */
  readonly sessions = input<ReadLease[]>();
  /** The repository whose sessions are listed, "" for every one. */
  readonly repo = input('');
  /** Whether each session names its repository. */
  readonly repos = input(false);

  protected heldBy(worker: ReadWorker): { shown: ReadLease[]; outside: number } {
    const held = (this.sessions() ?? []).filter(
      (s) => s.user === worker.user && s.worker === worker.name,
    );
    const shown = held.filter((s) => !this.repo() || s.repo === this.repo());
    return { shown, outside: held.length - shown.length };
  }

  protected page(session: ReadLease): string[] {
    return itemPage(session.repo, session.number);
  }

  protected isSilent(worker: ReadWorker): boolean {
    return silent(worker, this.now());
  }

  protected slots(worker: ReadWorker): boolean[] {
    return Array.from({ length: worker.slots }, (_, i) => i < worker.used);
  }
}
