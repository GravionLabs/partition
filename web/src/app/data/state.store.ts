import { computed, Injectable, signal } from '@angular/core';
import { applyEvent } from './apply';
import type { ReadEvent, ReadState } from './read';

export type View = 'loading' | 'signedOut' | 'ended' | 'unlinked' | 'unreachable' | 'ready';

/** `connecting` is the short while between two streams; `lost` is what the person is told. */
export type Connection = 'connecting' | 'live' | 'lost';

/** The state of the dispatcher as the app shows it; the pages only read it. */
@Injectable({ providedIn: 'root' })
export class StateStore {
  private readonly _view = signal<View>('loading');
  private readonly _sub = signal<string | null>(null);
  private readonly _state = signal<ReadState | null>(null);
  private readonly _read = signal<ReadState | null>(null);
  private readonly _position = signal(0);
  private readonly _connection = signal<Connection>('connecting');
  private readonly _generation = signal(0);
  private readonly _stateAt = signal(0);
  private readonly _skew = signal(0);
  private readonly _stale = signal(false);

  readonly view = this._view.asReadonly();
  /** The id of an account that is linked to no user. */
  readonly sub = this._sub.asReadonly();
  readonly state = this._state.asReadonly();
  /** The last state that was read, without what events changed since. */
  readonly read = this._read.asReadonly();
  /** The last stream position the shown state contains. */
  readonly position = this._position.asReadonly();
  readonly connection = this._connection.asReadonly();
  /** The last read of the state failed, so the shown one may be old. */
  readonly stale = this._stale.asReadonly();
  /** Counts the times the stream started anew: what was built from its events is stale. */
  readonly generation = this._generation.asReadonly();

  /**
   * The time of the dispatcher up to which the shown state is known to be current: when it was read,
   * or when the stream was last heard after that.
   */
  readonly stateAt = this._stateAt.asReadonly();
  /**
   * How far the clock of the dispatcher is ahead of this one, taken when a state arrives: taken
   * later, it would count the age of an old state as a difference of the clocks.
   */
  readonly skew = this._skew.asReadonly();

  readonly empty = computed(() => {
    const s = this._state();
    return (
      !!s && !s.workers.length && !s.items.length && !s.waiting_jobs.length && !s.leases.length
    );
  });

  show(view: View, sub: string | null = null): void {
    this._view.set(view);
    this._sub.set(sub);
  }

  connected(connection: Connection): void {
    this._connection.set(connection);
  }

  readFailed(failed: boolean): void {
    this._stale.set(failed);
  }

  /** Takes a state that was read; false for one older than what is shown. */
  replace(state: ReadState): boolean {
    if (state.position < this._position()) {
      return false;
    }
    if (state.read_at !== this._state()?.read_at) {
      const readAt = Date.parse(state.read_at);
      this._skew.set(readAt - Date.now());
      this._stateAt.set(readAt);
    }
    this._read.set(state);
    this._state.set(state);
    this._position.set(state.position);
    this.show('ready');
    return true;
  }

  /** The stream sent something: what is shown is current now. */
  heard(): void {
    if (this._state()) {
      this._stateAt.set(Date.now() + this._skew());
    }
  }

  /** Applies an event of the stream; true when the state has to be read again. */
  apply(event: ReadEvent): boolean {
    const state = this._state();
    if (!state || event.position <= this._position()) {
      return false; // The state already contains it.
    }
    const applied = applyEvent(state, event);
    this._state.set(applied.state);
    this._position.set(event.position);
    return applied.reread;
  }

  /** The stream starts anew, as after a restored database: any state is taken. */
  rewind(): void {
    this._position.set(0);
    this._generation.update((n) => n + 1);
  }
}
