import { inject, Injectable, signal } from '@angular/core';
import { Api } from './api';
import type { ReadMe } from './read';

export const isAdmin = (me: ReadMe | null) => !!me?.roles.includes('admin');
export const isOperator = (me: ReadMe | null) => !!me?.roles.includes('operator');

/**
 * May take over, give back and limit what is of `user`: it needs the operator role, and for
 * another user's the admin role too.
 */
export const operates = (me: ReadMe | null, user: string | undefined) =>
  isOperator(me) && (isAdmin(me) || user === me?.user);

/**
 * May set priorities and settings of what is of `user`: the admin role for everything, the
 * operator role for one's own.
 */
export const changes = (me: ReadMe | null, user: string | undefined) =>
  isAdmin(me) || (isOperator(me) && user === me?.user);

/**
 * Who the person is to the dispatcher and what they may do (docs/read.md). The dispatcher checks
 * every write itself; this only decides what is offered.
 */
@Injectable({ providedIn: 'root' })
export class Me {
  private readonly api = inject(Api);
  private readonly answered = signal<ReadMe | null>(null);
  /** Counts `outdate` and `forget`: an answer asked for before them is not taken. */
  private asked = 0;
  private fresh = false;
  /** The `asked` of the read on its way. */
  private reading: number | null = null;

  /** Null until it is read, and after `forget`. */
  readonly me = this.answered.asReadonly();

  /** As `operates` above, for who the person is now. */
  operates(user: string | undefined): boolean {
    return operates(this.answered(), user);
  }

  /** As `changes` above, for who the person is now. */
  changes(user: string | undefined): boolean {
    return changes(this.answered(), user);
  }

  /** Reads it unless it is known or on its way; a failed read is tried again with the next call. */
  async read(): Promise<void> {
    const asked = this.asked;
    if (this.fresh || this.reading === asked) {
      return;
    }
    this.reading = asked;
    try {
      await this.load(AbortSignal.timeout(10_000));
    } catch {
      // Without an answer nothing more is offered.
    } finally {
      if (this.reading === asked) {
        this.reading = null;
      }
    }
  }

  /** Reads it now, whatever is known; fails without an answer. */
  async load(signal: AbortSignal): Promise<void> {
    const asked = this.asked;
    const response = await this.api.get('/v1/me', signal);
    if (!response.ok) {
      throw new Error(`me: ${response.status}`);
    }
    const me = (await response.json()) as ReadMe;
    if (asked === this.asked) {
      this.answered.set(me);
      this.fresh = true;
    }
  }

  /** The next `read` asks again; what is known holds until its answer. A page does this. */
  outdate(): void {
    this.asked++;
    this.fresh = false;
  }

  /** The roles may have changed, as after a refusal: nothing is offered until it is read again. */
  forget(): void {
    this.outdate();
    this.answered.set(null);
  }
}
