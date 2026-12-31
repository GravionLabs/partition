/**
 * What the time grid of the control room and the page of the activity by repository share: the
 * read of GET /v1/activity, and the lines with the column a person chose.
 */
import { DOCUMENT } from '@angular/common';
import { computed, DestroyRef, inject, signal, type Signal } from '@angular/core';
import { Api } from '../data/api';
import { injectPolled, type Polled } from '../data/poll';
import type { ReadActivity } from '../data/read-activity';
import { activityGrid, activityPeriod, columnMs, type Column, type Grid } from './activity';
import type { Chosen, Row } from './activity-lines';
import { narrowBelow } from './board';
import { readEvery } from './today';

const none: ReadActivity = { version: 1, since: '', until: '', read_at: '', merges: [], spans: [] };

/** Yesterday and today, read every minute while the page is visible; in an injection context. */
export function injectActivity(): Polled<ReadActivity> {
  const api = inject(Api);
  return injectPolled<ReadActivity>(readEvery, () => {
    const query = new URLSearchParams(activityPeriod(Date.now())).toString();
    return {
      key: query,
      read: async (signal) => {
        const response = await api.get(`/v1/activity?${query}`, signal);
        if (!response.ok) {
          throw new Error(`activity: ${response.status}`);
        }
        return (await response.json()) as ReadActivity;
      },
    };
  });
}

/**
 * The lines `rowsOf` takes from the grid, for one line in a narrow window, and the chosen column
 * among them; in an injection context.
 */
export function injectActivityView(of: {
  activity: Signal<ReadActivity | null>;
  /** The time of the dispatcher. */
  now: Signal<number>;
  /** The repository of the filter, "" for every one. */
  repo: Signal<string>;
  rowsOf: (grid: Grid) => Row[];
}) {
  const narrow = signal(false);
  const media = inject(DOCUMENT).defaultView!.matchMedia(narrowBelow);
  const resize = () => narrow.set(media.matches);
  resize();
  media.addEventListener('change', resize);
  inject(DestroyRef).onDestroy(() => media.removeEventListener('change', resize));

  /** The column of now: within it the grid stays as it is. */
  const quarter = computed(() => Math.floor(of.now() / columnMs) * columnMs);
  const grid = computed(() =>
    activityGrid(of.activity() ?? none, quarter(), of.repo(), narrow()),
  );
  const rows = computed(() => of.rowsOf(grid()));
  const chosen = signal<Chosen | null>(null);
  /** The chosen column, none when it left the lines, as with a new day. */
  const column = computed<Column | undefined>(() => {
    const at = chosen();
    return at
      ? rows()
          .filter((r) => r.repo === at.repo)
          .flatMap((r) => r.line.columns)
          .find((c) => c.from === at.from)
      : undefined;
  });
  return { narrow, grid, rows, chosen, column };
}
