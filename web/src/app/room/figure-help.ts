import {
  afterNextRender,
  booleanAttribute,
  ChangeDetectionStrategy,
  Component,
  computed,
  ElementRef,
  inject,
  input,
} from '@angular/core';
import { HxButton, HxPopover, HxTooltip } from '@gravionlabs/helix-ui';
import { Docs } from '../data/docs';

/**
 * Every figure of Today and of the cards of the dashboard by the name the app shows: what it is, in
 * one sentence, and its section of docs/figures.md. The test of site/ reads this list from the
 * source, so write each entry as text.
 */
export const figureHelp = {
  'Merged': {
    sentence: 'The items partition merged in the period.',
    section: 'merged',
  },
  'Merged by hand': {
    sentence: 'The items merged in the period that a person merged, not partition.',
    section: 'merged-by-hand',
  },
  'Handed over': {
    sentence: 'How often an item was handed to a person in the period; one item can count twice.',
    section: 'handed-over',
  },
  'Lead time': {
    sentence:
      'The median time from when partition accepted an issue to its merge, of the items partition merged.',
    section: 'lead-time',
  },
  'Wait time': {
    sentence:
      'The median time from the acceptance of an issue to the start of the first session for it.',
    section: 'wait-time',
  },
  'Delivery time': {
    sentence: 'The median time from the start of the first session for an issue to its merge.',
    section: 'delivery-time',
  },
  'Known cost': {
    sentence:
      'The cost the sessions started in the period reported, a lower bound where some reported none.',
    section: 'known-cost',
  },
  'Lead time, 85th percentile': {
    sentence:
      'The time from acceptance to merge that 85 of 100 items partition merged did not exceed.',
    section: 'lead-time-85th-percentile',
  },
  'Conflicts per merged item': {
    sentence:
      'The conflicts with the base of the items merged in the period, divided by their number.',
    section: 'conflicts-per-merged-item',
  },
  'First-pass rate': {
    sentence: 'The share of the first reviews of an item that approved.',
    section: 'first-pass-rate',
  },
  'Review rounds': {
    sentence: 'The reviews that ended with a verdict, divided by the items in work in the period.',
    section: 'review-rounds',
  },
  'Findings per item': {
    sentence: 'The new review findings per item merged in the period.',
    section: 'findings-per-item',
  },
  'Escaped faults': {
    sentence:
      'The bug issues that name an item merged in the period as their cause, per merged item.',
    section: 'escaped-faults',
  },
  'Reverted merges': {
    sentence: 'The items whose merge a person took back in the period.',
    section: 'reverted-merges',
  },
  'Cost per item': {
    sentence:
      'The known cost of the sessions of the merged items, divided by their number, a lower bound.',
    section: 'cost-per-item',
  },
  'Median wait for the first session': {
    sentence:
      'The median time a merged item waited from its acceptance to its first session, with reasons.',
    section: 'median-wait-for-the-first-session',
  },
  'Handover rate': {
    sentence:
      'The share of the items in work that were handed over to a person, by rule or not.',
    section: 'handover-rate',
  },
  'Conflicts': {
    sentence: 'How often a conflict with the base was found, before a review or at a merge.',
    section: 'conflicts',
  },
  'Repair sessions': {
    sentence: 'The sessions that repair a disturbance, started in the period.',
    section: 'repair-sessions',
  },
  'Stopped sessions': {
    sentence: 'The sessions started in the period that were cancelled before their result.',
    section: 'stopped-sessions',
  },
  'Lease losses': {
    sentence: 'The sessions whose worker was not heard from until the lease expired.',
    section: 'lease-losses',
  },
  'Time a base was red': {
    sentence: 'The longest time the base branch of one repository was seen red.',
    section: 'time-a-base-was-red',
  },
  'Flaky checks': {
    sentence: 'The checks that failed and later passed on the same commit in the period.',
    section: 'flaky-checks',
  },
  'Releases released': {
    sentence: 'The releases that ended in the period as released.',
    section: 'releases-released',
  },
  'Release success rate': {
    sentence: 'The released releases, divided by those released, failed and stopped.',
    section: 'release-success-rate',
  },
  'Median time to release': {
    sentence: 'The median time from the request of a release to the release.',
    section: 'median-time-to-release',
  },
} as const;

export type FigureName = keyof typeof figureHelp;

/**
 * The help button of a figure: the sentence as a tooltip, and on a click or a key a popover with
 * the sentence and the way to the description.
 */
@Component({
  selector: 'app-figure-help',
  imports: [HxButton, HxPopover, HxTooltip],
  changeDetection: ChangeDetectionStrategy.OnPush,
  host: { '[class.in-card]': 'inCard()' },
  styles: `
    :host {
      display: inline-block;
      vertical-align: middle;
    }
    /* In a card the button may hang into the padding, so that it wraps no name. */
    :host(.in-card) {
      margin-inline-end: -1.25rem;
    }
    button {
      display: inline-flex;
      align-items: center;
      justify-content: center;
      width: 1.5rem;
      min-width: 0;
      height: 1.5rem;
      min-height: 0;
      margin-block: -0.25rem;
      padding: 0;
      border: 0;
      border-radius: 50%;
      background: none;
      color: var(--h-text-muted-color);
      font-size: 0.875rem;
      cursor: pointer;
    }
    button:focus-visible,
    a:focus-visible {
      outline: 2px solid var(--h-primary-color);
      outline-offset: 2px;
    }
    .help {
      max-width: 18rem;
      font-size: var(--h-font-size-sm);
    }
    p {
      margin: 0;
    }
    a {
      display: inline-block;
      margin-top: var(--h-space-2);
      color: var(--h-primary-color);
      text-decoration: underline;
    }
  `,
  template: `
    <button
      hx-button
      type="button"
      variant="text"
      severity="secondary"
      rounded
      iconOnly
      aria-haspopup="dialog"
      [attr.aria-expanded]="popover.open()"
      [attr.aria-label]="label()"
      [hx-tooltip]="help().sentence"
      [hxTooltipDisabled]="popover.open()"
      (click)="popover.toggle($event)"
    >
      <i class="pi pi-question-circle" aria-hidden="true"></i>
    </button>
    <hx-popover #popover [ariaLabel]="label()">
      <div class="help">
        <p>{{ help().sentence }}</p>
        @if (href(); as href) {
          <!-- The popover is at the end of the page: Tab goes on from the button, not from there. -->
          <a
            [href]="href"
            target="_blank"
            rel="noopener"
            (keydown.tab)="popover.hide()"
            (keydown.shift.tab)="$event.preventDefault(); popover.hide()"
            >Read more</a
          >
        }
      </div>
    </hx-popover>
  `,
})
export class FigureHelp {
  readonly name = input.required<FigureName>();
  /**
   * Stands in the card around it, beside its name: `hx-stat-card` takes its label as text and has
   * no slot there.
   */
  readonly inCard = input(false, { transform: booleanAttribute });

  private readonly docs = inject(Docs);
  private readonly host = inject<ElementRef<HTMLElement>>(ElementRef).nativeElement;
  protected readonly help = computed(() => figureHelp[this.name()]);
  protected readonly label = computed(
    () => `About ${this.name().charAt(0).toLowerCase()}${this.name().slice(1)}`,
  );
  protected readonly href = computed(() => this.docs.url('figures', this.help().section));

  constructor() {
    afterNextRender(() => {
      if (this.inCard()) {
        this.host.closest('hx-stat-card')?.querySelector('.hx-stat-card-label')?.append(this.host);
      }
    });
  }
}
