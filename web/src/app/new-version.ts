import { DOCUMENT } from '@angular/common';
import {
  ChangeDetectionStrategy,
  Component,
  computed,
  DestroyRef,
  effect,
  inject,
  signal,
  untracked,
} from '@angular/core';
import { HxButton, HxMessage } from '@gravionlabs/helix-ui';
import { BROWSER } from './auth/browser';
import { Drafts } from './data/drafts';
import { StateStore } from './data/state.store';

/**
 * Loads the web app of the dispatcher anew once that one has another version than at the start of
 * the page. Where something is typed on the page, or a page keeps a draft, it asks first.
 */
@Component({
  selector: 'app-new-version',
  imports: [HxButton, HxMessage],
  changeDetection: ChangeDetectionStrategy.OnPush,
  styles: `
    :host {
      position: fixed;
      z-index: 1000;
      left: 1rem;
      right: 1rem;
      bottom: 3rem;
      max-width: 32rem;
      margin: 0 auto;
    }
    .box {
      display: flex;
      flex-direction: column;
      gap: var(--h-space-4);
      padding: var(--h-space-4);
      background: var(--h-content-background);
      color: var(--h-text-color);
      border: 1px solid var(--h-content-border-color);
      border-radius: var(--h-border-radius-md);
    }
    .actions {
      display: flex;
      flex-wrap: wrap;
      justify-content: flex-end;
      gap: var(--h-space-2);
    }
  `,
  template: `
    @if (asks(); as version) {
      <div class="box" role="status">
        <hx-message severity="info">
          The dispatcher has version {{ version }} now. The page must be reloaded for its web app.
          What you entered and did not save is lost then.
        </hx-message>
        <div class="actions">
          <button
            hx-button
            variant="text"
            severity="secondary"
            type="button"
            (click)="kept.set(version)"
          >
            Not now
          </button>
          <button hx-button type="button" (click)="reload()">Reload the page</button>
        </div>
      </div>
    }
  `,
})
export class NewVersion {
  private readonly browser = inject(BROWSER);
  private readonly store = inject(StateStore);
  private readonly drafts = inject(Drafts);
  /** The version the page was loaded with; empty before the first state. */
  private first = '';
  /** What a person typed into since the page was loaded. */
  private readonly typed = new Set<HTMLElement>();

  /** Another version than the one of the page, when something typed is in the way. */
  private readonly found = signal('');
  /** The version for which the person keeps the page. */
  protected readonly kept = signal('');
  protected readonly asks = computed(() => (this.found() === this.kept() ? '' : this.found()));

  constructor() {
    const document = inject(DOCUMENT);
    const input = (event: Event) => {
      if (event.target instanceof HTMLElement) {
        this.typed.add(event.target);
      }
    };
    document.addEventListener('input', input, true);
    inject(DestroyRef).onDestroy(() => document.removeEventListener('input', input, true));
    effect(() => this.see(this.store.state()?.dispatcher_version ?? ''));
  }

  private see(version: string): void {
    this.first ||= version;
    if (!version || version === this.first) {
      this.found.set('');
    } else if (this.hasText() || untracked(() => this.drafts.any())) {
      this.found.set(version);
    } else {
      this.reload();
    }
  }

  private hasText(): boolean {
    return [...this.typed].some((e) => {
      if (!e.isConnected) {
        this.typed.delete(e);
        return false;
      }
      return !!(e instanceof HTMLInputElement || e instanceof HTMLTextAreaElement
        ? e.value
        : e.isContentEditable && e.textContent);
    });
  }

  protected reload(): void {
    // An address with a fragment would only scroll the page.
    this.browser.assign(this.browser.href().split('#')[0]);
  }
}
