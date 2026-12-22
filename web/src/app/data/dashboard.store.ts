import { computed } from '@angular/core';
import { patchState, signalStore, withComputed, withMethods, withState } from '@ngrx/signals';
import { applyEvent } from './apply';
import type { ReadEvent, ReadState } from './read';

export type View = 'loading' | 'signedOut' | 'ended' | 'unlinked' | 'unreachable' | 'ready';

/** `connecting` is the short while between two streams; `lost` is what the person is told. */
export type Connection = 'connecting' | 'live' | 'lost';

interface Dashboard {
  view: View;
  /** The id of an account that is linked to no user. */
  sub: string | null;
  state: ReadState | null;
  /** The last stream position the shown state contains. */
  position: number;
  connection: Connection;
  /** Counts the times the stream started anew: what was built from its events is stale. */
  generation: number;
}

/** The state of the dispatcher as the app shows it; the pages only read it. */
export const DashboardStore = signalStore(
  { providedIn: 'root' },
  withState<Dashboard>({
    view: 'loading',
    sub: null,
    state: null,
    position: 0,
    connection: 'connecting',
    generation: 0,
  }),
  withComputed(({ state }) => ({
    empty: computed(() => {
      const s = state();
      return (
        !!s && !s.workers.length && !s.items.length && !s.waiting_jobs.length && !s.leases.length
      );
    }),
  })),
  withMethods((store) => ({
    show(view: View, sub: string | null = null): void {
      patchState(store, { view, sub });
    },
    connected(connection: Connection): void {
      patchState(store, { connection });
    },
    /** Takes a state that was read; false for one older than what is shown. */
    replace(state: ReadState): boolean {
      if (state.position < store.position()) {
        return false;
      }
      patchState(store, { state, position: state.position, view: 'ready', sub: null });
      return true;
    },
    /** Applies an event of the stream; true when the state has to be read again. */
    apply(event: ReadEvent): boolean {
      const state = store.state();
      if (!state || event.position <= store.position()) {
        return false; // The state already contains it.
      }
      const applied = applyEvent(state, event);
      patchState(store, { state: applied.state, position: event.position });
      return applied.reread;
    },
    /** The stream starts anew, as after a restored database: any state is taken. */
    rewind(): void {
      patchState(store, { position: 0, generation: store.generation() + 1 });
    },
  })),
);
