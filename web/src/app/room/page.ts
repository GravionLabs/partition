import { computed, DestroyRef, inject, Signal, signal } from '@angular/core';
import { toSignal } from '@angular/core/rxjs-interop';
import { ActivatedRoute } from '@angular/router';
import { map } from 'rxjs';
import { DashboardStore } from '../data/dashboard.store';
import { repositories } from './view';

/** How often the relative times move. */
export const tickEvery = 5_000;

/** The repository filter of a page, as its address has it; call it in an injection context. */
export function injectRepoFilter() {
  const store = inject(DashboardStore);
  const repo = toSignal(
    inject(ActivatedRoute).queryParamMap.pipe(map((query) => query.get('repo') ?? '')),
    { initialValue: '' },
  );
  const repos = computed(() => {
    const state = store.state();
    return state ? repositories(state, repo()) : [];
  });
  /** Whether an entry has to name its repository. */
  const named = computed(() => !repo() && repos().length > 1);
  return { repo, repos, named };
}

/** The time of the dispatcher, whose times the pages show; call it in an injection context. */
export function injectNow(): Signal<number> {
  const store = inject(DashboardStore);
  const readAt = computed(() => store.state()?.read_at);
  /** How far the clock of the dispatcher is ahead of this one. */
  const skew = computed(() => {
    const at = readAt();
    return at ? Date.parse(at) - Date.now() : 0;
  });
  const tick = signal(Date.now());
  const timer = setInterval(() => tick.set(Date.now()), tickEvery);
  inject(DestroyRef).onDestroy(() => clearInterval(timer));
  return computed(() => tick() + skew());
}
