import { ChangeDetectionStrategy, Component, computed, inject } from '@angular/core';
import { HelixPageHeader } from '@gravionlabs/helix-shell';
import { DashboardStore } from '../data/dashboard.store';
import { KeepFocus } from './keep-focus';
import { injectRepoFilter } from './page';
import { RepoFilter } from './repo-filter';
import { board } from './view';

/** The open items by step. */
@Component({
  selector: 'app-board',
  imports: [HelixPageHeader, KeepFocus, RepoFilter],
  changeDetection: ChangeDetectionStrategy.OnPush,
  styles: `
    /* At least as high as the page, so the columns reach its end. */
    :host {
      display: flex;
      flex-direction: column;
      box-sizing: border-box;
      min-width: 0;
      min-height: 100%;
    }
    /* Many columns scroll inside the board, not the page. */
    .columns {
      flex: 1 0 auto;
      display: grid;
      grid-auto-flow: column;
      grid-auto-columns: minmax(13rem, 1fr);
      gap: 0.75rem;
      overflow-x: auto;
      padding-bottom: 0.5rem;
    }
    section {
      min-width: 0;
      padding: 0.75rem;
      border: 1px solid var(--h-content-border-color);
      border-radius: var(--h-border-radius-md);
    }
    h2 {
      margin: 0 0 0.5rem;
      font-size: 1.125rem;
      overflow-wrap: anywhere;
    }
    h2 span {
      margin-left: 0.5rem;
      font-weight: 400;
      opacity: 0.8;
    }
    ul {
      list-style: none;
      margin: 0;
      padding: 0;
    }
    a {
      display: block;
      padding: 0.625rem 0.25rem;
      border-top: 1px solid var(--h-content-border-color);
      color: inherit;
      font-size: 0.875rem;
      text-decoration: none;
      overflow-wrap: anywhere;
    }
    a:hover .title {
      text-decoration: underline;
    }
    a:focus-visible {
      outline: 2px solid var(--h-primary-color);
      outline-offset: -2px;
    }
    .number {
      color: var(--h-primary-color);
      font-weight: 600;
      font-variant-numeric: tabular-nums;
    }
    .repo {
      display: block;
      opacity: 0.8;
    }
  `,
  template: `
    <helix-page-header title="Board" subtitle="Where is every item?" />
    @if (view(); as view) {
      <app-repo-filter [repo]="filter.repo()" [repos]="filter.repos()" />
      <p>
        Merged items: {{ view.merged }}
        @if (view.inactive) {
          · Closed or taken back: {{ view.inactive }}
        }
      </p>
      @if (view.columns.length) {
        <div class="columns" appKeepFocus>
          @for (column of view.columns; track column.step) {
            <section [attr.aria-label]="column.step">
              <h2>
                {{ column.step }} <span>{{ column.cards.length }}</span>
              </h2>
              <ul>
                @for (card of column.cards; track card.id) {
                  <li>
                    <a
                      [href]="card.href"
                      target="_blank"
                      rel="noopener noreferrer"
                      [attr.data-key]="card.key"
                    >
                      <span class="number">#{{ card.number }}</span
                      >&ngsp;
                      <span class="title">{{ card.title || 'No title' }}</span>
                      @if (filter.named()) {
                        <span class="repo">{{ card.repo }}</span>
                      }
                    </a>
                  </li>
                }
              </ul>
            </section>
          }
        </div>
      } @else {
        <p>No open item.</p>
      }
    }
  `,
})
export class Board {
  private readonly store = inject(DashboardStore);
  protected readonly filter = injectRepoFilter();
  protected readonly view = computed(() => {
    const state = this.store.state();
    return state && board(state, this.filter.repo());
  });
}
