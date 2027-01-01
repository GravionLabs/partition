import {
  ChangeDetectionStrategy,
  Component,
  computed,
  inject,
  input,
  linkedSignal,
  output,
  signal,
} from '@angular/core';
import { HxButton, HxCard, HxCheckbox, HxField, HxInput } from '@gravionlabs/helix-ui';
import { Api } from '../data/api';
import { Me } from '../data/me';
import { injectPolled } from '../data/poll';
import type { ReadListedIssue, ReadOpenIssues } from '../data/read';
import { Ago } from '../room/ago';
import { FilterSelect } from '../room/filter-select';
import { injectNow } from '../room/page';
import { issue } from '../room/view';
import { handoverRefusals, visible } from './handover';
import type { HandOverTarget } from './handover-dialog';
import type { HandOverSeveral } from './hand-several-dialog';

/** How often the list is read again; the dispatcher keeps the answer of GitHub for some minutes. */
export const openIssuesEvery = 60_000;

/** A list of the open issues, or why there is none. */
type Listed = ReadOpenIssues | { refused: string };

/**
 * The issues whose number, title or a label holds the text, that have the label, if one, and that
 * are refined, if only those are asked for.
 */
export function filterIssues(
  issues: ReadListedIssue[],
  text: string,
  label: string,
  refinedOnly = false,
): ReadListedIssue[] {
  const wanted = text.trim().toLowerCase();
  return issues.filter(
    (i) =>
      (!refinedOnly || i.refined === true) &&
      (!label || i.labels.includes(label)) &&
      (!wanted || `#${i.number} ${i.title}`.toLowerCase().includes(wanted)),
  );
}

/** The open issues of one repository that partition does not have yet. */
@Component({
  selector: 'app-open-issues',
  imports: [Ago, FilterSelect, HxButton, HxCard, HxCheckbox, HxField, HxInput],
  changeDetection: ChangeDetectionStrategy.OnPush,
  styles: `
    :host {
      display: block;
      min-width: 0;
    }
    hx-card {
      display: block;
      overflow-wrap: anywhere;
    }
    p {
      margin: var(--h-space-1) 0;
    }
    .muted {
      color: var(--h-text-muted-color);
    }
    .filters {
      display: flex;
      flex-wrap: wrap;
      align-items: flex-end;
      gap: var(--h-space-3);
      margin-bottom: var(--h-space-3);
    }
    .filters hx-field {
      flex: 1 1 14rem;
    }
    ul {
      margin: 0;
      padding: 0;
      list-style: none;
    }
    li + li {
      margin-top: var(--h-space-3);
      padding-top: var(--h-space-3);
      border-top: 1px solid var(--h-content-border-color);
    }
    .selection {
      display: flex;
      flex-wrap: wrap;
      align-items: center;
      gap: var(--h-space-3);
      margin-bottom: var(--h-space-3);
    }
    .selection label,
    .row {
      display: flex;
      gap: var(--h-space-2);
    }
    .selection label,
    .refined-only {
      align-items: center;
    }
    .refined-only {
      display: flex;
      gap: var(--h-space-2);
    }
    .row input {
      flex: none;
      margin-top: var(--h-space-1);
    }
    .row > div {
      min-width: 0;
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
    <hx-card [title]="'Open issues of ' + repo()" [headingLevel]="2">
      @if (refused(); as why) {
        <p role="alert">{{ why }}</p>
      } @else if (polled.failed()) {
        <p role="alert">
          The open issues cannot be read{{ list() ? ', so what is shown may be old' : '' }}.
        </p>
      }
      @if (list(); as list) {
        <div class="filters">
          <hx-field label="Filter by text">
            <input
              hx-input
              type="search"
              name="text"
              autocomplete="off"
              [value]="text()"
              (input)="text.set($any($event.target).value)"
            />
          </hx-field>
          <app-filter-select
            name="label"
            label="Label"
            [options]="labelOptions()"
            [value]="label()"
            (picked)="picked.set($event)"
          />
          <label class="refined-only">
            <input
              hx-checkbox
              type="checkbox"
              name="refined-only"
              [checked]="refinedOnly()"
              (change)="refinedOnly.set($any($event.target).checked)"
            />
            Refined only
          </label>
        </div>
        @if (mayHandOver() && list.issues.length) {
          <div class="selection">
            <label>
              <input
                hx-checkbox
                type="checkbox"
                name="all-shown"
                [checked]="allShown()"
                [indeterminate]="!allShown() && someShown()"
                [disabled]="!shown().length"
                (change)="selectShown($any($event.target).checked)"
              />
              Select all shown
            </label>
            @if (chosen().length) {
              <span class="count" role="status">
                {{ chosen().length }} selected{{
                  hidden() ? ', ' + hidden() + ' of them hidden by the filter' : ''
                }}
              </span>
              <button
                hx-button
                size="small"
                type="button"
                class="hand-selected"
                (click)="handOverSelected.emit({ repo: list.repo, numbers: chosen() })"
              >
                Hand over selected to partition
              </button>
              <button
                hx-button
                variant="text"
                severity="secondary"
                size="small"
                type="button"
                class="clear-selection"
                (click)="selected.set(none)"
              >
                Clear selection
              </button>
            }
          </div>
        }
        <ul>
          @for (i of shown(); track i.number) {
            <li class="row" [attr.data-open]="i.number">
              @if (mayHandOver()) {
                <input
                  hx-checkbox
                  type="checkbox"
                  [attr.aria-label]="'Select #' + i.number"
                  [checked]="selected().has(i.number)"
                  (change)="select([i.number], $any($event.target).checked)"
                />
              }
              <div>
                <p>
                  <a [href]="link(list.repo, i.number)" target="_blank" rel="noopener noreferrer"
                    >#{{ i.number }} {{ show(i.title) }}</a
                  >
                </p>
                <p class="muted">
                  Opened <app-ago [at]="i.created_at" [now]="now()" />
                  @if (i.labels.length) {
                    · {{ show(i.labels.join(', ')) }}
                  }
                  @if (i.refined) {
                    · <strong class="refined">Refined</strong>
                  }
                  @if (i.refine) {
                    · waits for the refinement
                  }
                </p>
                @if (mayHandOver()) {
                  <button
                    hx-button
                    severity="secondary"
                    size="small"
                    type="button"
                    class="hand-over"
                    [attr.aria-label]="'Hand over to partition: #' + i.number"
                    (click)="handOver.emit({ repo: list.repo, number: i.number })"
                  >
                    Hand over to partition
                  </button>
                }
              </div>
            </li>
          }
        </ul>
        @if (!shown().length) {
          <p class="none">
            {{ list.issues.length ? 'No issue passes the filter.' : 'No open issue is left.' }}
          </p>
        }
      } @else if (!polled.failed() && !refused()) {
        <p role="status">Reading the open issues …</p>
      }
    </hx-card>
  `,
})
export class OpenIssues {
  private readonly api = inject(Api);
  private readonly me = inject(Me);
  protected readonly now = injectNow();

  readonly repo = input.required<string>();
  readonly handOver = output<HandOverTarget>();
  readonly handOverSelected = output<HandOverSeveral>();

  /** Counts `reload`. */
  private readonly asked = signal(0);
  private anew = false;

  protected readonly polled = injectPolled<Listed>(openIssuesEvery, () => {
    const repo = this.repo();
    this.asked();
    return {
      key: repo,
      read: async (signal) => {
        const refresh = this.anew ? '&refresh=true' : '';
        this.anew = false;
        const response = await this.api.get(
          `/v1/open-issues?repo=${encodeURIComponent(repo)}${refresh}`,
          signal,
        );
        if (response.ok) {
          return (await response.json()) as ReadOpenIssues;
        }
        const body = (await response.json().catch(() => ({}))) as {
          error?: string;
        };
        const code = body.error ?? '';
        if (response.status === 404) {
          return {
            refused: Object.hasOwn(handoverRefusals, code)
              ? handoverRefusals[code]
              : 'This dispatcher cannot list open issues: it runs an older version of partition.',
          };
        }
        throw new Error(`open issues: ${response.status}`);
      },
    };
  });

  protected readonly list = computed(() => {
    const value = this.polled.value();
    return value && 'issues' in value ? value : null;
  });
  protected readonly refused = computed(() => {
    const value = this.polled.value();
    return value && 'refused' in value ? value.refused : '';
  });
  protected readonly text = linkedSignal({
    source: () => this.repo(),
    computation: () => '',
  });
  protected readonly picked = linkedSignal({
    source: () => this.repo(),
    computation: () => '',
  });
  protected readonly refinedOnly = linkedSignal({
    source: () => this.repo(),
    computation: () => false,
  });
  protected readonly labels = computed(() =>
    [...new Set(this.list()?.issues.flatMap((i) => i.labels) ?? [])].sort(),
  );
  /** A label that no issue has any more filters nothing. */
  protected readonly label = computed(() =>
    this.labels().includes(this.picked()) ? this.picked() : '',
  );
  protected readonly labelOptions = computed(() => [
    { value: '', label: 'Every label' },
    ...this.labels().map((l) => ({ value: l, label: visible(l) })),
  ]);
  protected readonly shown = computed(() =>
    filterIssues(this.list()?.issues ?? [], this.text(), this.label(), this.refinedOnly()),
  );
  /**
   * A person who is no admin sees the lists of the repositories of their own user and of those
   * granted to an operator, so the role of the operator is enough for every list they see.
   */
  protected readonly mayHandOver = computed(() => this.me.changes(this.me.me()?.user));

  protected readonly none: ReadonlySet<number> = new Set();
  /**
   * The issues selected to be handed over together, also those a filter hides. Another repository
   * clears it, and an issue that left the list is not selected when it comes back.
   */
  protected readonly selected = linkedSignal<
    { repo: string; list: ReadOpenIssues | null },
    ReadonlySet<number>
  >({
    source: () => ({ repo: this.repo(), list: this.list() }),
    computation: ({ repo, list }, previous) => {
      if (!previous || previous.source.repo !== repo) {
        return this.none;
      }
      if (!list) {
        return previous.value;
      }
      return new Set(list.issues.map((i) => i.number).filter((n) => previous.value.has(n)));
    },
  });
  /** The selected issues in the order of the list. */
  protected readonly chosen = computed(() =>
    (this.list()?.issues ?? []).map((i) => i.number).filter((n) => this.selected().has(n)),
  );
  protected readonly someShown = computed(() =>
    this.shown().some((i) => this.selected().has(i.number)),
  );
  protected readonly allShown = computed(
    () => this.shown().length > 0 && this.shown().every((i) => this.selected().has(i.number)),
  );
  protected readonly hidden = computed(
    () => this.chosen().length - this.shown().filter((i) => this.selected().has(i.number)).length,
  );

  protected readonly link = issue;
  protected readonly show = visible;

  protected selectShown(on: boolean): void {
    this.select(
      this.shown().map((i) => i.number),
      on,
    );
  }

  protected select(numbers: number[], on: boolean): void {
    const selected = new Set(this.selected());
    for (const number of numbers) {
      if (on) {
        selected.add(number);
      } else {
        selected.delete(number);
      }
    }
    this.selected.set(selected);
  }

  /** Reads GitHub anew, as after a handover. */
  reload(): void {
    this.anew = true;
    this.asked.update((n) => n + 1);
  }
}
