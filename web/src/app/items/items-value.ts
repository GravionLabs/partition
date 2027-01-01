import { ChangeDetectionStrategy, Component, computed, input } from '@angular/core';
import { RouterLink } from '@angular/router';
import { dollars, number } from '../room/format';
import { PriorityMark } from '../room/priority-mark';
import { date, span, timeOfDay } from '../room/time';
import { itemPage } from '../room/view';
import type { ItemEntry } from './list';

/** One value of an item, as the grid shows it in its column or in the block of the item. */
@Component({
  selector: 'app-items-value',
  imports: [PriorityMark, RouterLink],
  changeDetection: ChangeDetectionStrategy.OnPush,
  styles: `
    .number {
      font-weight: 600;
      font-variant-numeric: tabular-nums;
    }
    a {
      color: var(--h-primary-color);
    }
    a.title {
      color: inherit;
      text-decoration: underline;
    }
    .note {
      display: block;
      color: var(--h-text-muted-color);
      font-size: var(--h-font-size-sm);
    }
  `,
  template: `
    @let item = row();
    @switch (field()) {
      @case ('number') {
        <span class="number" [attr.data-item]="item.key">#{{ item.number }}</span>
      }
      @case ('title') {
        <a class="title" [routerLink]="page()" queryParamsHandling="preserve">{{
          item.title || 'No title'
        }}</a>
      }
      @case ('repo') {
        {{ item.repo }}
      }
      @case ('user') {
        {{ item.user }}
      }
      @case ('step') {
        {{ item.step }}
        @if (item.note) {
          <span class="note">{{ item.note }}</span>
        }
      }
      @case ('level') {
        @if (item.priority === 'normal') {
          Normal
        } @else {
          <app-priority-mark [priority]="item.priority" [raisedBy]="item.raisedBy" />
        }
      }
      @case ('sessions') {
        {{ number(item.sessions) }}
      }
      @case ('started') {
        {{ at(item.started) }}
      }
      @case ('finished') {
        {{ at(item.finished) }}
      }
      @case ('wait') {
        {{ length(item.wait) }}
      }
      @case ('worked') {
        {{ length(item.worked) }}
      }
      @case ('later') {
        {{ length(item.later) }}
      }
      @case ('rounds') {
        {{ item.rounds === null ? 'unknown' : number(item.rounds) }}
      }
      @case ('cost') {
        {{ item.cost === null ? 'unknown' : dollars(item.cost) }}
        @if (item.unpriced) {
          <span class="note">{{ number(item.unpriced) }} without a cost</span>
        }
      }
      @case ('pull') {
        @if (item.pull) {
          <a
            target="_blank"
            rel="noopener noreferrer"
            [href]="'https://github.com/' + item.repo + '/pull/' + item.pull"
            [attr.aria-label]="
              'Pull request ' + item.repo + ' #' + item.pull + ' on GitHub (opens in a new tab)'
            "
            >#{{ item.pull }}</a
          >
        } @else {
          None
        }
      }
    }
  `,
})
export class ItemsValue {
  readonly row = input.required<ItemEntry>();
  readonly field = input.required<string>();
  protected readonly number = number;
  protected readonly dollars = dollars;
  protected readonly page = computed(() => itemPage(this.row().repo, this.row().number));

  /** A time of the item; without one it is still to come, if the figures are read at all. */
  protected at(time: number | null): string {
    if (time === null) {
      return this.row().figures ? 'Not yet' : 'unknown';
    }
    return `${date(time)}, ${timeOfDay(time)}`;
  }

  protected length(seconds: number | null): string {
    return seconds === null ? 'unknown' : span(0, seconds * 1000);
  }
}
