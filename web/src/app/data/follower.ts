import { DOCUMENT } from '@angular/common';
import { DestroyRef, inject, Injectable } from '@angular/core';
import { Subject } from 'rxjs';
import { Session } from '../auth/session';
import { Notifications } from '../notify/notifications';
import { Api, SessionEnded } from './api';
import { StateStore } from './state.store';
import type { ReadEvent, ReadState } from './read';
import { MessageParser } from './sse';

/** How often the state is read while the page is visible, or notifications are on. */
export const pollEvery = 15_000;
/** The waits before the next try, the last one repeated. */
const waits = [1_000, 2_000, 4_000, 8_000, 16_000, 30_000];
/** A stream that held this long was fine: the next one is opened at once. */
const held = 5_000;
/** The dispatcher writes at least every 15 s; a silent stream is dead. */
const silence = 40_000;
/** A request without an answer after this long is given up. */
const answerWithin = 10_000;

/** Signs in and then keeps the store up to date with the dispatcher. */
@Injectable({ providedIn: 'root' })
export class Follower {
  private readonly session = inject(Session);
  private readonly api = inject(Api);
  private readonly store = inject(StateStore);
  private readonly document = inject(DOCUMENT);
  private readonly notifications = inject(Notifications);

  /** Every event of the stream, also one the shown state already contains. */
  readonly events = new Subject<ReadEvent>();

  /** Ends everything of the current run. */
  private run = new AbortController();
  /** The id of the last message of the stream that was handled; null before the first state. */
  private cursor: number | null = null;
  private reading: Promise<void> | null = null;
  private again = false;
  private failures = 0;
  private wake: (() => void) | null = null;

  constructor() {
    const read = () => {
      if (this.store.view() === 'ready') {
        void this.refresh();
      }
    };
    const visible = () => {
      if (this.document.visibilityState === 'visible') {
        read();
      }
    };
    // A hidden tab reads on the interval only to notify.
    const poll = setInterval(() => (this.notifications.on() ? read() : visible()), pollEvery);
    this.document.addEventListener('visibilitychange', visible);
    inject(DestroyRef).onDestroy(() => {
      clearInterval(poll);
      this.document.removeEventListener('visibilitychange', visible);
      this.stop();
    });
  }

  async start(): Promise<void> {
    const signal = this.restart();
    for (;;) {
      const start = await this.session.start();
      if (signal.aborted) {
        return;
      }
      if (start === 'signedIn') {
        this.failures = 0;
        return this.follow(signal);
      }
      if (start === 'signedOut') {
        return this.store.show('signedOut');
      }
      if (start === 'redirecting') {
        return;
      }
      this.store.show('unreachable');
      await this.sleep(signal);
      if (signal.aborted) {
        return;
      }
    }
  }

  /** Leaves for the sign-in; while the provider cannot be reached, says so and tries again. */
  async signIn(): Promise<void> {
    const signal = this.restart();
    while (!signal.aborted) {
      if ((await this.session.signIn()) || signal.aborted) {
        return;
      }
      this.store.show('unreachable');
      await this.sleep(signal);
    }
  }

  /** "Try now": ends the wait. "Try again": reads anew for an account that was not linked. */
  retry(): void {
    if (this.wake) {
      this.wake();
    } else if (this.store.view() === 'unlinked') {
      void this.follow(this.restart());
    }
  }

  stop(): void {
    this.run.abort();
  }

  /** Reads the state anew, as after a write. */
  reread(): Promise<void> {
    return this.run.signal.aborted ? Promise.resolve() : this.refresh();
  }

  private restart(): AbortSignal {
    this.stop();
    this.run = new AbortController();
    this.cursor = null;
    this.reading = null;
    this.again = false;
    this.failures = 0;
    this.store.rewind();
    this.store.readFailed(false);
    this.store.connected('connecting');
    return this.run.signal;
  }

  private async follow(signal: AbortSignal): Promise<void> {
    while (!signal.aborted) {
      if (this.cursor === null) {
        await this.refresh();
        if (this.cursor === null) {
          await this.fail(signal);
          continue;
        }
      }
      const stream = new AbortController();
      const abort = () => stream.abort();
      signal.addEventListener('abort', abort, { once: true });
      let opened: number | null = null;
      let silent: boolean;
      // Until the headers are here; read() watches the stream after that.
      const unanswered = setTimeout(abort, answerWithin);
      try {
        const response = await this.api.get(`/v1/events?after=${this.cursor}`, stream.signal);
        if (response.status === 409) {
          this.cursor = null;
          this.store.rewind();
          continue;
        }
        if (response.status === 403) {
          await this.refused(response);
        } else if (response.ok && response.body) {
          opened = Date.now();
          this.store.connected('live');
          // Roles or the link may have changed, and a heartbeat is no event.
          void this.refresh();
          clearTimeout(unanswered);
          await this.read(response.body, stream);
        }
      } catch (error) {
        if (error instanceof SessionEnded) {
          this.end('ended');
        }
      } finally {
        clearTimeout(unanswered);
        signal.removeEventListener('abort', abort);
        // Aborted before this line: given up for want of an answer or of a sign of life.
        silent = stream.signal.aborted;
        stream.abort();
      }
      if (signal.aborted) {
        return;
      }
      if (opened !== null && Date.now() - opened >= held) {
        this.failures = 0;
        if (!silent) {
          this.store.connected('connecting');
          continue;
        }
      }
      await this.fail(signal);
    }
  }

  private async read(body: ReadableStream<Uint8Array>, stream: AbortController): Promise<void> {
    const reader = body.getReader();
    const cancel = () => void reader.cancel().catch(() => undefined);
    stream.signal.addEventListener('abort', cancel, { once: true });
    const parser = new MessageParser();
    const decoder = new TextDecoder();
    let watchdog = setTimeout(() => stream.abort(), silence);
    try {
      while (!stream.signal.aborted) {
        const { done, value } = await reader.read();
        if (done || stream.signal.aborted) {
          return;
        }
        clearTimeout(watchdog);
        watchdog = setTimeout(() => stream.abort(), silence);
        for (const message of parser.push(decoder.decode(value, { stream: true }))) {
          const event = JSON.parse(message) as ReadEvent;
          const reread = this.store.apply(event);
          this.cursor = event.position;
          this.events.next(event);
          if (reread) {
            void this.refresh();
          }
        }
        // After its events: what arrived is applied now.
        this.store.heard();
      }
    } finally {
      clearTimeout(watchdog);
      cancel();
    }
  }

  /** Reads the state; one read at a time, and one more when asked for during it. */
  private refresh(): Promise<void> {
    if (this.reading) {
      this.again = true;
      return this.reading;
    }
    const signal = this.run.signal;
    const reading: Promise<void> = (async () => {
      do {
        this.again = false;
        await this.readState(signal);
      } while (this.again && !signal.aborted);
    })().finally(() => {
      if (this.reading === reading) {
        this.reading = null;
      }
    });
    this.reading = reading;
    return reading;
  }

  private async readState(signal: AbortSignal): Promise<void> {
    // Bounds the answer with its body: every later read waits for this one.
    const request = new AbortController();
    const abort = () => request.abort();
    signal.addEventListener('abort', abort, { once: true });
    const unanswered = setTimeout(abort, answerWithin);
    try {
      const response = await this.api.get('/v1/state', request.signal);
      if (signal.aborted) {
        return;
      }
      if (response.status === 403) {
        // Ends the view for an account without a link; any other refusal is a failed read.
        this.store.readFailed(true);
        await this.refused(response);
        return;
      }
      if (!response.ok) {
        this.store.readFailed(true);
        return;
      }
      const state = (await response.json()) as ReadState;
      if (signal.aborted) {
        return;
      }
      this.store.readFailed(false);
      if (this.store.replace(state)) {
        this.cursor ??= state.position;
      } else {
        // Events overtook the read: read once more, but not in a tight loop.
        setTimeout(() => !signal.aborted && void this.refresh(), 1_000);
      }
    } catch (error) {
      if (signal.aborted) {
        return;
      }
      if (error instanceof SessionEnded) {
        this.end('ended');
      } else {
        this.store.readFailed(true);
      }
    } finally {
      clearTimeout(unanswered);
      signal.removeEventListener('abort', abort);
    }
  }

  private async refused(response: Response): Promise<void> {
    const body = (await response.json().catch(() => ({}))) as {
      error?: string;
      sub?: string;
    };
    if (body.error === 'account_not_linked') {
      this.end('unlinked', body.sub);
    }
  }

  private end(view: 'ended' | 'unlinked', sub?: string): void {
    this.stop();
    this.store.show(view, sub ?? null);
  }

  private async fail(signal: AbortSignal): Promise<void> {
    if (signal.aborted) {
      return;
    }
    if (this.store.view() !== 'ready') {
      this.store.show('unreachable');
    }
    this.store.connected('lost');
    await this.sleep(signal);
  }

  private sleep(signal: AbortSignal): Promise<void> {
    const ms = waits[Math.min(this.failures++, waits.length - 1)];
    return new Promise((resolve) => {
      const done = () => {
        clearTimeout(timer);
        signal.removeEventListener('abort', done);
        this.wake = null;
        resolve();
      };
      const timer = setTimeout(done, ms);
      signal.addEventListener('abort', done, { once: true });
      this.wake = done;
    });
  }
}
