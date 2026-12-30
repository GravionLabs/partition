import {
  booleanAttribute,
  ChangeDetectionStrategy,
  Component,
  computed,
  ElementRef,
  inject,
  input,
  output,
  signal,
} from '@angular/core';
import type { Column, Line } from './activity';
import { dateParts } from './format';
import { timeOfDay } from './time';

/** A column a person chose, by the repository of its line ("" for every one) and its start. */
export interface Chosen {
  repo: string;
  from: number;
}

export interface Row {
  repo: string;
  line: Line;
}

const hours = (count: number) => count * 4;

const weekday = (at: number) => dateParts(at, { weekday: 'short' })('weekday');

/** What a column says to a screen reader. */
export function describe(c: Column): string {
  const when = `${timeOfDay(c.from)} to ${timeOfDay(c.to)}`;
  if (c.future) {
    return `${when}: to come`;
  }
  const what = [
    c.merges.length && `${c.merges.length} merged`,
    c.idle && 'idle',
    c.red && 'red base',
    c.person && 'needs a person',
  ].filter(Boolean);
  return `${when}: ${what.join(', ') || 'quiet'}`;
}

/** The hours of the axis of a line, every third one, with the column they begin at. */
function axisOf(line: Line): { at: number; span: number; label: string }[] {
  const count = line.columns.length;
  return line.columns.flatMap(({ from }, at) => {
    const time = new Date(from);
    const marked = time.getMinutes() === 0 && time.getHours() % 3 === 0;
    // A figure at the very end of the line would stick out of it.
    return marked && count - at >= 4
      ? [{ at, span: Math.min(hours(3), count - at), label: String(time.getHours()).padStart(2, '0') }]
      : [];
  });
}

/**
 * The lines of the time grid as one grid for the keyboard: Tab reaches one column, the arrows,
 * Home and End move between them, Enter or a click chooses one.
 */
@Component({
  selector: 'app-activity-lines',
  changeDetection: ChangeDetectionStrategy.OnPush,
  styles: `
    :host {
      display: block;
    }
    .line,
    .axis {
      display: grid;
      grid-template-columns: 2.5rem repeat(var(--columns), minmax(0, 1fr));
      column-gap: 1px;
    }
    .line {
      margin-bottom: var(--h-space-1);
    }
    .axis,
    .name,
    .repo {
      font-size: 0.75rem;
      color: var(--h-text-muted-color);
    }
    .axis span {
      grid-row: 1;
      height: 1rem;
      white-space: nowrap;
    }
    .name {
      align-self: end;
    }
    .repo {
      overflow-wrap: anywhere;
      margin-top: var(--h-space-2);
    }
    .cell {
      display: flex;
      flex-direction: column;
      min-width: 0;
      cursor: pointer;
    }
    .cell.future {
      cursor: default;
    }
    .cell[aria-selected='true'] {
      background: var(--h-highlight-background);
      outline: 1px solid var(--h-text-color);
    }
    .cell:focus-visible {
      outline: 2px solid var(--h-primary-color);
      outline-offset: 1px;
    }
    .area {
      display: flex;
      flex-direction: column;
      justify-content: flex-end;
      height: 2.5rem;
    }
    .repos .area {
      height: 1.5rem;
    }
    /* A past column has a base line; one to come is empty. */
    .cell:not(.future) .area {
      border-bottom: 1px solid var(--h-content-border-color);
    }
    .area.idle {
      background: repeating-linear-gradient(
        45deg,
        transparent 0 2px,
        var(--h-text-muted-color) 2px 3px,
        transparent 3px 5px
      );
    }
    .bar {
      background: var(--h-text-color);
    }
    .strip {
      height: 0.375rem;
      margin-top: 1px;
    }
    .red {
      background: var(--h-badge-danger-background);
    }
    .person {
      background: var(--h-badge-warn-background);
    }
    /* The marks are colors alone to the eye, which forced colors would take away. */
    .bar,
    .strip,
    .area {
      forced-color-adjust: none;
    }
  `,
  host: { '[class.repos]': 'split()' },
  template: `
    <div role="grid" [attr.aria-label]="label()" [style.--columns]="columns()">
      <!-- Not by its start: the line of a narrow window moves on, and the focus stays. -->
      @for (row of rows(); track row.repo + $index; let r = $index) {
        @if (heading(r); as repo) {
          <div class="repo" aria-hidden="true">{{ repo }}</div>
        }
        @if (axis(r); as ticks) {
          <div class="axis" aria-hidden="true">
            @for (tick of ticks; track tick.at) {
              <span [style.grid-column]="tick.at + 2 + ' / span ' + tick.span">{{ tick.label }}</span>
            }
          </div>
        }
        <div role="row" class="line">
          <span role="rowheader" class="name" [attr.aria-label]="rowName(row)">{{
            day(row.line)
          }}</span>
          @for (c of row.line.columns; track c.from; let i = $index) {
            <div
              role="gridcell"
              class="cell"
              [class.future]="c.future"
              [attr.data-at]="r + ':' + i"
              [attr.data-from]="c.from"
              [tabindex]="isActive(row, c) ? 0 : -1"
              [attr.aria-label]="describe(c)"
              [attr.aria-selected]="isChosen(row, c)"
              (click)="choose(row, c)"
              (keydown)="key($event, row, c)"
              (focus)="active.set({ repo: row.repo, from: c.from })"
            >
              <span class="area" [class.idle]="c.idle && !split()">
                @if (c.merges.length) {
                  <span class="bar" [style.height.%]="(100 * c.merges.length) / most()"></span>
                }
              </span>
              @if (split()) {
                <span class="strip" [class.red]="c.red"></span>
                <span class="strip" [class.person]="c.person"></span>
              } @else {
                <span class="strip" [class.red]="c.red" [class.person]="!c.red && c.person"></span>
              }
            </div>
          }
        </div>
      }
    </div>
  `,
})
export class ActivityLines {
  readonly rows = input.required<Row[]>();
  readonly label = input.required<string>();
  /** The most merges of a column of the whole grid. */
  readonly most = input.required<number>();
  /** The lines of the repositories: red and needing a person have a line each. */
  readonly split = input(false, { transform: booleanAttribute });
  /** The narrow window, whose one line is the last hours. */
  readonly narrow = input(false);
  readonly chosen = input<Chosen | null>(null);
  readonly picked = output<Chosen>();

  protected readonly describe = describe;
  protected readonly active = signal<Chosen | null>(null);
  private readonly host: HTMLElement = inject(ElementRef).nativeElement;

  /** As many columns as the longest line has, so that all lines share one width of a column. */
  protected readonly columns = computed(() =>
    Math.max(1, ...this.rows().map((r) => r.line.columns.length)),
  );

  /** The column Tab reaches: the one last focused, else the latest of the last line of today. */
  private readonly tabStop = computed<Chosen | null>(() => {
    const rows = this.rows();
    const at = this.active();
    if (
      at &&
      rows.some((r) => r.repo === at.repo && r.line.columns.some((c) => c.from === at.from && !c.future))
    ) {
      return at;
    }
    const first = rows.find((r) => r.repo === rows[0]?.repo && r.line.columns.some((c) => !c.future));
    const own = first ? rows.filter((r) => r.repo === first.repo) : [];
    for (const row of own.reverse()) {
      const last = row.line.columns.filter((c) => !c.future).at(-1);
      if (last) {
        return { repo: row.repo, from: last.from };
      }
    }
    return null;
  });

  protected isActive(row: Row, c: Column): boolean {
    const at = this.tabStop();
    return at?.repo === row.repo && at.from === c.from;
  }

  protected isChosen(row: Row, c: Column): boolean {
    const at = this.chosen();
    return at?.repo === row.repo && at.from === c.from;
  }

  protected day(line: Line): string {
    return this.narrow() ? '12 h' : weekday(line.start);
  }

  protected rowName(row: Row): string {
    const day = this.narrow() ? 'Last 12 hours' : weekday(row.line.start);
    return row.repo ? `${row.repo}, ${day}` : day;
  }

  /** The repository, above its first line. */
  protected heading(r: number): string | null {
    const rows = this.rows();
    return rows[r].repo && rows[r].repo !== rows[r - 1]?.repo ? rows[r].repo : null;
  }

  /**
   * The hours above the first line, and above a line whose hours lie elsewhere (a change of the
   * clocks). The lines of the repositories have those of the lines above them.
   */
  protected axis(r: number) {
    const own = axisOf(this.rows()[r].line);
    if (r === 0) {
      return this.split() ? null : own;
    }
    const before = axisOf(this.rows()[r - 1].line);
    const same = JSON.stringify(own) === JSON.stringify(before);
    return same ? null : own;
  }

  protected choose(row: Row, c: Column): void {
    if (!c.future) {
      this.active.set({ repo: row.repo, from: c.from });
      this.picked.emit({ repo: row.repo, from: c.from });
    }
  }

  /** Enter chooses; the arrows, Home and End move the focus. A column to come takes none. */
  protected key(event: KeyboardEvent, row: Row, column: Column): void {
    const at = (event.target as HTMLElement).dataset['at'];
    if (!at) {
      return;
    }
    let [r, i] = at.split(':').map(Number);
    const rows = this.rows();
    switch (event.key) {
      case 'Enter':
        event.preventDefault();
        this.choose(row, column);
        return;
      case 'ArrowLeft':
        i--;
        break;
      case 'ArrowRight':
        i++;
        break;
      case 'ArrowUp':
        r--;
        break;
      case 'ArrowDown':
        r++;
        break;
      case 'Home':
        i = 0;
        break;
      case 'End':
        i = Infinity;
        break;
      default:
        return;
    }
    event.preventDefault();
    const columns = rows[r]?.line.columns;
    if (!columns) {
      return;
    }
    // The columns to come are the last of a line.
    const last = columns.filter((c) => !c.future).length - 1;
    i = Math.max(0, Math.min(i, last));
    this.host.querySelector<HTMLElement>(`[data-at="${r}:${i}"]`)?.focus();
  }
}
