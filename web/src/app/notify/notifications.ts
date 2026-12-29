import { DOCUMENT } from '@angular/common';
import {
  computed,
  DestroyRef,
  effect,
  inject,
  Injectable,
  signal,
  untracked,
} from '@angular/core';
import { Router } from '@angular/router';
import { StateStore } from '../data/state.store';
import type { ReadState } from '../data/read';
import { injectFolds } from '../room/folds';
import { needsYou } from '../room/needs';
import { unreadableKey } from '../room/unreadable';
import type { Row } from '../room/view';
import { NOTIFICATION, NOTIFY_STORAGE } from './browser-notification';

export const notifyKey = 'partition.notify';

/** Why notifications cannot be switched on. */
export type NotifyProblem = 'denied' | 'dismissed' | 'unsupported';

/** Every row that waits, whatever the filter shows, as of the time the state was read. */
const waiting = (state: ReadState) => needsYou(state, '', Date.parse(state.read_at));

/**
 * Follows the new rows of "Needs you": unfolds its list, and tells a person through
 * the browser while the page is hidden (docs/web-app-control-room.md, "Notifications of the browser").
 */
@Injectable({ providedIn: 'root' })
export class Notifications {
  private readonly api = inject(NOTIFICATION);
  private readonly storage = inject(NOTIFY_STORAGE);
  private readonly document = inject(DOCUMENT);
  private readonly store = inject(StateStore);
  private readonly router = inject(Router);
  private readonly folds = injectFolds();

  private readonly chosen = signal(this.stored());
  /** Why the last attempt to switch on or to show one failed. */
  private readonly failed = signal<NotifyProblem | null>(null);
  private readonly permission = signal(this.api?.permission);
  /** Chosen by the person, and the browser lets it happen. */
  readonly on = computed(() => this.chosen() && this.permission() === 'granted');
  /** What to tell the person; it goes when the permission or the choice makes it untrue. */
  readonly problem = computed<NotifyProblem | null>(() => {
    const failed = this.failed();
    if (this.on()) {
      return null;
    }
    if (failed === 'unsupported') {
      return failed;
    }
    if (this.permission() === 'denied') {
      return this.chosen() || failed === 'denied' ? 'denied' : failed;
    }
    return failed === 'denied' ? null : failed;
  });

  /** The key of the row a click asked for; the control room takes it. */
  readonly target = signal<string | null>(null);

  /**
   * The keys of the rows of the last state that was read, and of the rows seen before of a
   * repository that still cannot be read; null before the first one.
   */
  private known: Set<string> | null = null;

  constructor() {
    if (this.chosen() && !this.api) {
      this.failed.set('unsupported');
    }
    // Only states that were read: one an event changed lacks what the next read brings.
    effect(() => {
      const state = this.store.read();
      if (state) {
        untracked(() => this.compare(state));
      }
    });
    // Another tab of this browser changed the choice.
    const window = this.document.defaultView;
    const changed = (event: StorageEvent) => {
      if (event.key === notifyKey) {
        this.permission.set(this.api?.permission);
        this.chosen.set(event.newValue === 'on');
        if (this.on()) {
          // What failed here before is over, also when the other tab switches off again.
          this.failed.set(null);
        }
      }
    };
    window?.addEventListener('storage', changed);
    inject(DestroyRef).onDestroy(() => window?.removeEventListener('storage', changed));
  }

  /** Asks the browser for its permission, so call it from a click only. */
  async enable(): Promise<void> {
    this.failed.set(null);
    if (!this.api) {
      this.failed.set('unsupported');
      return;
    }
    let permission: NotificationPermission;
    try {
      permission = await this.api.requestPermission();
    } catch {
      this.failed.set('unsupported');
      return;
    }
    this.permission.set(permission);
    if (permission !== 'granted') {
      this.failed.set(permission === 'denied' ? 'denied' : 'dismissed');
      return;
    }
    // Some browsers have `Notification` and refuse its constructor: find out now.
    try {
      new this.api('partition', { tag: 'partition probe', silent: true }).close();
    } catch {
      this.refused();
      return;
    }
    this.choose(true);
  }

  disable(): void {
    this.failed.set(null);
    this.choose(false);
  }

  private compare(state: ReadState): void {
    // The permission may have been taken back in the settings of the browser.
    this.permission.set(this.api?.permission);
    const rows = waiting(state);
    const known = this.known;
    // A failure may lose its row for a while, as when a read in between fails for another reason:
    // it was notified already.
    const failing = (state.unreadable_repos ?? []).map(unreadableKey);
    this.known = new Set([...rows.map((r) => r.key), ...failing.filter((k) => known?.has(k))]);
    // A folded "Needs you" opens for a new row, with notifications or without.
    if (known && rows.some((r) => !known.has(r.key))) {
      this.folds.open('needs');
    }
    if (!known || !this.on() || this.document.visibilityState !== 'hidden') {
      return;
    }
    for (const row of rows) {
      if (!known.has(row.key) && !this.show(row)) {
        return;
      }
    }
  }

  /** False when the browser refuses to show it. */
  private show(row: Row): boolean {
    const where = row.repo && (row.number ? `${row.repo}#${row.number}` : row.repo);
    const line = row.line.replaceAll('`', '');
    try {
      const notification = new this.api!(`${row.tag}: ${row.title || row.key}`, {
        body: where ? `${where} · ${line}` : line,
        tag: row.key,
      });
      notification.onclick = () => {
        this.document.defaultView?.focus();
        notification.close();
        void this.open(row.key);
      };
      return true;
    } catch {
      this.refused();
      return false;
    }
  }

  /** Shows the control room at the row: its list unfolded, and no filter that hides it. */
  private async open(key: string): Promise<void> {
    const state = this.store.state();
    const row = state && waiting(state).find((r) => r.key === key);
    const repo = this.router.parseUrl(this.router.url).queryParams['repo'];
    const hidden = !!row && !!row.repo && !!repo && row.repo !== repo;
    this.folds.open('needs');
    await this.router.navigate(['/'], {
      queryParams: hidden ? { repo: null } : {},
      queryParamsHandling: hidden ? 'merge' : 'preserve',
    });
    // Elsewhere when a page holds the person back, as a form with changes. What navigate
    // returns does not tell: it is false for the address one is at, too.
    if (/^\/($|[?#])/.test(this.router.url)) {
      this.target.set(key);
    }
  }

  private refused(): void {
    this.failed.set('unsupported');
    this.choose(false);
  }

  private choose(on: boolean): void {
    this.chosen.set(on);
    try {
      this.storage?.setItem(notifyKey, on ? 'on' : 'off');
    } catch {
      // A full or blocked storage: the choice holds until the page is left.
    }
  }

  private stored(): boolean {
    try {
      return this.storage?.getItem(notifyKey) === 'on';
    } catch {
      return false;
    }
  }
}
