import {
  ChangeDetectionStrategy,
  Component,
  ElementRef,
  afterRenderEffect,
  computed,
  effect,
  inject,
  untracked,
} from '@angular/core';
import { toSignal } from '@angular/core/rxjs-interop';
import { ActivatedRoute, type Params, Router, RouterLink } from '@angular/router';
import {
  HxCell,
  type HxColumn,
  HxColumnHeader,
  HxDataTable,
  HxEmptyState,
  HxInput,
  HxPageHeader,
  HxSelect,
  HxTableEmpty,
} from '@gravionlabs/helix-ui';
import { Me } from '../data/me';
import { StateStore } from '../data/state.store';
import { number } from '../room/format';
import { injectRepoFilter } from '../room/page';
import { PriorityMark } from '../room/priority-mark';
import { RepoFilter } from '../room/repo-filter';
import { itemPage } from '../room/view';
import { readChoice } from './choice';
import { entry, fitting, type ItemEntry } from './list';

/** The rows of one page of the table. */
export const pageSize = 50;

/** The choice "Mine" among the users. No user is named so: Postgres takes no NUL in a text. */
const own = '\0mine';

/**
 * Every item the person may see in one table, the merged and closed ones too, searched, filtered
 * and sorted as the address says. A row opens the page of its item. In a narrow window a row is a
 * block and the column headings, which sort, wrap above the rows.
 */
@Component({
  selector: 'app-items-page',
  imports: [
    HxCell,
    HxColumnHeader,
    HxDataTable,
    HxEmptyState,
    HxInput,
    HxPageHeader,
    HxSelect,
    HxTableEmpty,
    PriorityMark,
    RepoFilter,
    RouterLink,
  ],
  changeDetection: ChangeDetectionStrategy.OnPush,
  styles: `
    :host {
      display: flex;
      flex-direction: column;
      container-type: inline-size;
      min-width: 0;
      /* The page is as high as the window leaves it; the rows scroll within the table. */
      height: 100%;
      min-height: 0;
      overflow-wrap: anywhere;
    }
    :host > * {
      flex: none;
    }
    /* In a very low window the page scrolls, so that some rows stay to be seen. */
    :host > hx-data-table {
      display: flex;
      flex: 0 1 auto;
      flex-direction: column;
      min-height: 20rem;
    }
    :host ::ng-deep .hx-data-table-frame {
      display: flex;
      flex-direction: column;
      min-height: 0;
    }
    :host ::ng-deep .hx-data-table-scroll {
      min-height: 0;
      /* A row that gets the focus is not left behind the headings. */
      scroll-padding-top: 5rem;
    }
    :host ::ng-deep .hx-data-table-paginator {
      flex: none;
    }
    /* A heading breaks between words only; the cells may break a long name. */
    :host ::ng-deep th {
      overflow-wrap: normal;
      vertical-align: top;
    }
    /* The filter of a column stands below its heading. */
    :host ::ng-deep .hx-data-table-header-content {
      flex-direction: column;
      align-items: flex-start;
      gap: var(--h-space-1);
    }
    input[type='search'] {
      width: 100%;
      min-width: 0;
      max-width: 20rem;
      font-weight: normal;
    }
    hx-select {
      min-width: 0;
      max-width: 100%;
      font-weight: normal;
    }
    .count {
      margin: 0 0 var(--h-space-2);
      color: var(--h-text-muted-color);
    }
    .number {
      font-weight: 600;
      font-variant-numeric: tabular-nums;
    }
    a {
      color: var(--h-primary-color);
    }
    a.title {
      color: inherit;
      text-decoration: none;
    }
    a.title:hover {
      text-decoration: underline;
    }
    .note {
      display: block;
      color: var(--h-text-muted-color);
      font-size: var(--h-font-size-sm);
    }
    .label {
      display: none;
      color: var(--h-text-muted-color);
    }
    @container (width < 56rem) {
      /* The headings take much of a narrow window: there the page scrolls, not the table. */
      :host > hx-data-table {
        flex: none;
      }
      :host ::ng-deep .hx-table-sticky thead th {
        position: static;
      }
      :host ::ng-deep :is(table, thead, tbody, tr, td, th) {
        display: block;
        box-sizing: border-box;
        width: auto !important;
      }
      /* The headings stay as the buttons that sort. */
      :host ::ng-deep thead tr {
        display: flex;
        flex-wrap: wrap;
      }
      /* Many pages have more buttons than one line holds. */
      :host ::ng-deep :is(.hx-paginator, .hx-paginator-pages) {
        flex-wrap: wrap;
      }
      :host ::ng-deep tbody tr {
        padding: var(--h-space-2) 0;
        border-bottom: 1px solid var(--h-content-border-color);
      }
      :host ::ng-deep tbody td {
        padding-block: 0;
        border: 0;
        text-align: start;
      }
      .label {
        display: inline;
        margin-inline-end: var(--h-space-2);
      }
      .note {
        display: inline;
        margin-inline-start: var(--h-space-2);
      }
    }
  `,
  template: `
    <hx-page-header title="Items" subtitle="What was delivered, and what is on its way?">
      <div hxPageActions class="page-actions">
        <app-repo-filter [repo]="filter.repo()" [repos]="filter.repos()" [reset]="{ page: null }" />
      </div>
    </hx-page-header>
    <p class="count" role="status">
      @if (rows().length === entries().length) {
        {{ number(rows().length) }} {{ rows().length === 1 ? 'item' : 'items' }}
      } @else {
        {{ number(rows().length) }} of {{ number(entries().length) }} items
      }
    </p>
    @if (!entries().length) {
      <hx-empty-state icon="pi pi-list" [title]="empty()" />
    } @else {
    <hx-data-table
      ariaLabel="Items"
      size="small"
      dataKey="key"
      scrollHeight="100%"
      [columns]="columns"
      [value]="rows()"
      [sortField]="choice().sort"
      [sortOrder]="choice().order"
      (sortFieldChange)="change({ sort: $event })"
      (sortOrderChange)="change({ dir: $event === -1 ? 'desc' : null })"
      paginator
      [rows]="size"
      [first]="first()"
      (firstChange)="turn($event)"
      selectionMode="single"
      (selectionChange)="open($event)"
    >
      <ng-template hxColumnHeader="title">
        <input
          hx-input
          size="small"
          id="search"
          type="search"
          placeholder="Number or title"
          aria-label="Search by number or title"
          [value]="choice().q"
          (input)="change({ q: $any($event.target).value })"
        />
      </ng-template>
      @for (select of selects(); track select.name) {
        <ng-template [hxColumnHeader]="select.column">
          <hx-select
            size="small"
            [inputId]="select.name"
            [ariaLabel]="select.label"
            optionLabel="label"
            optionValue="value"
            [options]="select.options"
            [value]="select.value"
            (valueChange)="pickOption(select.name, $any($event))"
          />
        </ng-template>
      }
      <!-- The headings stay when nothing fits: the filters are in them. -->
      <ng-template hxTableEmpty>
        <hx-empty-state icon="pi pi-list" [title]="empty()" />
      </ng-template>
      <ng-template hxCell="number" let-row>
        <span class="number" [attr.data-item]="row.key">#{{ row.number }}</span>
      </ng-template>
      <ng-template hxCell="title" let-row>
        <a class="title" [routerLink]="page(row)" queryParamsHandling="preserve">{{
          row.title || 'No title'
        }}</a>
      </ng-template>
      <ng-template hxCell="repo" let-row>
        <span class="label">Repository</span>{{ row.repo }}
      </ng-template>
      <ng-template hxCell="user" let-row>
        <span class="label">User</span>{{ row.user }}
      </ng-template>
      <ng-template hxCell="step" let-row>
        <span class="label">Step</span>{{ row.step }}
        @if (row.note) {
          <span class="note">{{ row.note }}</span>
        }
      </ng-template>
      <ng-template hxCell="level" let-row>
        @if (row.priority === 'normal') {
          <span class="label">Priority</span>Normal
        } @else {
          <app-priority-mark [priority]="row.priority" [raisedBy]="row.raisedBy" />
        }
      </ng-template>
      <ng-template hxCell="sessions" let-row>
        <span class="label">Sessions</span>{{ number(row.sessions) }}
      </ng-template>
      <ng-template hxCell="pull" let-row>
        <span class="label">Pull request</span>
        @if (row.pull) {
          <a
            target="_blank"
            rel="noopener noreferrer"
            [href]="'https://github.com/' + row.repo + '/pull/' + row.pull"
            [attr.aria-label]="
              'Pull request ' + row.repo + ' #' + row.pull + ' on GitHub (opens in a new tab)'
            "
            >#{{ row.pull }}</a
          >
        } @else {
          None
        }
      </ng-template>
    </hx-data-table>
    }
  `,
})
export class ItemsPage {
  private readonly store = inject(StateStore);
  private readonly me = inject(Me);
  private readonly host = inject<ElementRef<HTMLElement>>(ElementRef).nativeElement;
  private readonly router = inject(Router);
  private readonly route = inject(ActivatedRoute);
  protected readonly filter = injectRepoFilter();
  protected readonly number = number;
  protected readonly size = pageSize;

  private readonly query = toSignal(this.route.queryParamMap, {
    initialValue: this.route.snapshot.queryParamMap,
  });
  protected readonly choice = computed(() => readChoice(this.query()));
  protected readonly entries = computed(() => (this.store.state()?.items ?? []).map(entry));
  protected readonly rows = computed(() =>
    fitting(this.entries(), this.filter.repo(), this.choice(), this.me.me()?.user),
  );
  /** A page behind the last one shows the last one. */
  protected readonly first = computed(() => {
    const pages = Math.max(1, Math.ceil(this.rows().length / pageSize));
    return (Math.min(this.choice().page, pages) - 1) * pageSize;
  });
  protected readonly empty = computed(() => {
    if (!this.entries().length) {
      return 'There is no item you may see.';
    }
    if (this.choice().mine && !this.me.me()) {
      return 'Which items are yours is not read yet.';
    }
    return 'No item fits the search and the filters.';
  });

  protected readonly selects = computed(() => {
    const { step, user, priority, mine } = this.choice();
    // What the address chose stays to be seen, also when no item has it.
    const of = (values: string[], chosen: string) =>
      [...new Set([...values, chosen])].filter(Boolean).sort();
    // The empty value is the choice of all.
    const offered = (all: string, values: string[], before: { value: string; label: string }[] = []) => [
      { value: '', label: all },
      ...before,
      ...values.map((value) => ({ value, label: value })),
    ];
    return [
      {
        name: 'step',
        column: 'step',
        label: 'Filter by step',
        value: step,
        options: offered(
          'All steps',
          of(
            this.entries().map((e) => e.step),
            step,
          ),
        ),
      },
      {
        name: 'user',
        column: 'user',
        label: 'Filter by user',
        value: mine ? own : user,
        options: offered(
          'All users',
          of(
            this.entries().map((e) => e.user),
            user,
          ),
          [{ value: own, label: 'Mine' }],
        ),
      },
      {
        name: 'priority',
        column: 'level',
        label: 'Filter by priority',
        value: priority,
        options: offered('All priorities', ['high', 'normal', 'low']),
      },
    ];
  });

  protected readonly columns: HxColumn[] = [
    { field: 'number', header: 'Number', sortable: true },
    { field: 'title', header: 'Title', sortable: true },
    { field: 'repo', header: 'Repository', sortable: true },
    { field: 'user', header: 'User', sortable: true },
    { field: 'step', header: 'Step', sortable: true },
    { field: 'level', header: 'Priority', sortable: true },
    { field: 'sessions', header: 'Sessions', sortable: true },
    { field: 'pull', header: 'Pull request', sortable: true },
  ];

  /** What `change` collects for one navigation: the table changes several things at once. */
  private pending: Params | null = null;

  constructor() {
    // Roles may have changed since another page read them.
    this.me.outdate();
    // Who the person is; a failed read is tried again with the next state.
    effect(() => {
      this.store.state();
      untracked(() => void this.me.read());
    });
    // Other rows are read from the first one on.
    afterRenderEffect(() => {
      this.choice();
      const scroller = this.host.querySelector('.hx-data-table-scroll');
      if (scroller) {
        scroller.scrollTop = 0;
      }
    });
  }

  protected page(row: ItemEntry): string[] {
    return itemPage(row.repo, row.number);
  }

  protected open(row: unknown): void {
    // A click on the row that is picked already takes the pick back.
    if (row) {
      void this.router.navigate(this.page(row as ItemEntry));
    }
  }

  protected pickOption(name: string, value: string): void {
    if (name === 'user') {
      this.change(value === own ? { user: null, mine: 1 } : { user: value, mine: null });
    } else {
      this.change({ [name]: value });
    }
  }

  protected turn(first: number): void {
    this.write({ page: first ? first / pageSize + 1 : null });
  }

  /** A change of the search, a filter or the sorting starts at the first page. */
  protected change(params: Params): void {
    this.write({ ...params, page: null });
  }

  private write(params: Params): void {
    if (!this.pending) {
      queueMicrotask(() => {
        const queryParams = Object.fromEntries(
          Object.entries(this.pending!).map(([name, value]) => [name, value || null]),
        );
        this.pending = null;
        // No entry in the history per key typed: back leaves the page.
        void this.router.navigate([], {
          relativeTo: this.route,
          queryParams,
          queryParamsHandling: 'merge',
          replaceUrl: true,
        });
      });
      this.pending = {};
    }
    Object.assign(this.pending, params);
  }
}
