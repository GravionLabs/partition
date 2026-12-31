import {
  ChangeDetectionStrategy,
  Component,
  computed,
  input,
  output,
} from "@angular/core";
import { RouterLink } from "@angular/router";
import { HxEmptyState, HxSkeleton } from "@gravionlabs/helix-ui";
import { Ago } from "../room/ago";
import { number } from "../room/format";
import { More, Prose } from "../room/reason";
import { day, timeOfDay } from "../room/time";
import { itemText } from "./item-text";
import { logSearch } from "./logs";
import { SessionDetails } from "./session-details";
import type { Entry, Session } from "./timeline";

/**
 * The entries of the timeline, under the days they happened on; before them the loading state, or
 * the empty state when there are none.
 */
@Component({
  selector: "app-timeline-entries",
  imports: [
    Ago,
    HxEmptyState,
    HxSkeleton,
    More,
    Prose,
    RouterLink,
    SessionDetails,
  ],
  changeDetection: ChangeDetectionStrategy.OnPush,
  styles: [
    itemText,
    `
      :host {
        display: block;
      }
      .reading {
        display: grid;
        gap: var(--h-space-3);
      }
      h3 {
        /* The global style takes the margin of a first child, and the first day is one here. */
        margin-top: 1.5rem;
        font-size: var(--h-font-size-md);
      }
      ol.timeline {
        margin: 0;
        padding: 0 0 0 1.5rem;
        list-style: none;
        border-left: 2px solid var(--h-content-border-color);
      }
      .timeline > li {
        margin-bottom: 1.25rem;
        scroll-margin-top: 5rem;
      }
      .when {
        display: flex;
        flex-wrap: wrap;
        gap: var(--h-space-1) var(--h-space-2);
        font-size: var(--h-font-size-sm);
        color: var(--h-text-muted-color);
      }
      /* An event is one line, and wraps where the place is narrow. */
      .event {
        display: flex;
        flex-wrap: wrap;
        align-items: baseline;
        column-gap: var(--h-space-3);
      }
      .event > .text {
        flex: 1 1 14rem;
        min-width: 0;
      }
      .event > app-more,
      .event > details {
        flex: 0 0 100%;
      }
      .details {
        padding-left: var(--h-space-4);
      }
      .details li {
        margin-top: var(--h-space-2);
      }
      .target {
        outline: 2px solid var(--h-primary-color);
        outline-offset: 0.25rem;
      }
      summary {
        cursor: pointer;
      }
    `,
  ],
  template: `
    @if (loading()) {
      <div class="reading" role="status">
        <span class="unseen">Reading what happened …</span>
        @for (entry of [1, 2, 3]; track entry) {
          <hx-skeleton height="4rem" />
        }
      </div>
    } @else if (!entries().length) {
      <hx-empty-state
        icon="pi pi-history"
        [headingLevel]="3"
        title="Nothing happened yet."
      />
    }
    @for (group of days(); track group.key) {
      <h3>{{ group.day }}</h3>
      <ol class="timeline">
        @for (entry of group.entries; track entry.id) {
          <li
            [attr.data-entry]="entry.id"
            [attr.data-step]="entry.step || null"
            [class.event]="entry.kind === 'note'"
            [class.target]="
              entry.id === fragment() ||
              (entry.kind === 'session' && entry.step === marked())
            "
            tabindex="-1"
          >
            <p class="when">
              <time [attr.datetime]="entry.time" aria-hidden="true">{{
                clock(entry.time)
              }}</time>
              <app-ago [at]="entry.time" [now]="now()" />
              <a
                [routerLink]="[]"
                [fragment]="entry.id"
                [attr.aria-label]="
                  'Link to the entry of ' + clock(entry.time)
                "
                (click)="show.emit(entry.id)"
                >Link</a
              >
              @if (entry.kind === "session") {
                @if (sessionLogs(entry); as link) {
                  <a
                    class="logs"
                    [href]="link"
                    target="_blank"
                    rel="noopener noreferrer"
                    [attr.aria-label]="'Open logs of ' + entry.id"
                    >Open logs</a
                  >
                }
              }
            </p>
            @if (entry.kind === "note") {
              <p class="text"><app-prose [text]="entry.text" /></p>
              @if (entry.reason) {
                <app-more [text]="entry.reason" />
              }
              @if (entry.details.length) {
                <details>
                  <summary class="more">
                    details ({{ number(entry.details.length) }} events)
                  </summary>
                  <ol class="details">
                    @for (detail of entry.details; track detail.id) {
                      <li
                        [attr.data-detail]="detail.id"
                        [class.target]="
                          detail.id === fragment() &&
                          detail.id !== entry.id
                        "
                        tabindex="-1"
                      >
                        <p class="when">
                          <time [attr.datetime]="detail.time">{{
                            clock(detail.time)
                          }}</time>
                          <a
                            [routerLink]="[]"
                            [fragment]="detail.id"
                            [attr.aria-label]="
                              'Link to the event of ' + clock(detail.time)
                            "
                            (click)="show.emit(detail.id)"
                            >Link</a
                          >
                        </p>
                        <p><app-prose [text]="detail.text" /></p>
                      </li>
                    }
                  </ol>
                </details>
              }
            } @else {
              <app-session-details
                [session]="entry"
                [repo]="repo()"
                [now]="now()"
              />
            }
          </li>
        }
      </ol>
    }
  `,
})
export class TimelineEntries {
  readonly entries = input.required<Entry[]>();
  /** Whether the history is still being read for the first time. */
  readonly loading = input(false);
  /** The repository of the item. */
  readonly repo = input.required<string>();
  readonly now = input.required<number>();
  /** The entry or event the address names. */
  readonly fragment = input<string | null>();
  /** The step whose sessions are marked. */
  readonly marked = input<string | null>(null);
  /** The address of the log viewer, when the dispatcher has one. */
  readonly logViewer = input<string>();
  /** The link to an entry or event that was chosen. */
  readonly show = output<string>();

  /** The entries under the day they happened on, the newest first. */
  protected readonly days = computed(() => {
    const days = new Map<string, { day: string; entries: Entry[] }>();
    for (const entry of this.entries()) {
      const time = Date.parse(entry.time);
      // Not the heading: it changes with the region, and a day drawn anew closes what is open.
      const key = new Date(time).toDateString();
      const group = days.get(key);
      if (group) {
        group.entries.push(entry);
      } else {
        days.set(key, { day: day(time), entries: [entry] });
      }
    }
    return [...days].map(([key, group]) => ({ key, ...group }));
  });
  protected readonly number = number;

  protected sessionLogs({ id }: Session): string | undefined {
    const viewer = this.logViewer();
    return viewer && logSearch(viewer, "job", id);
  }

  protected clock(time: string): string {
    return timeOfDay(Date.parse(time));
  }
}
