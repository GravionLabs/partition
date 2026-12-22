import { ChangeDetectionStrategy, Component, inject, signal } from '@angular/core';
import { Session } from './auth/session';
import { DashboardStore } from './data/dashboard.store';
import { Follower } from './data/follower';

/** The views of a person who sees no state: each says what happened and what helps. */
@Component({
  selector: 'app-gate',
  changeDetection: ChangeDetectionStrategy.OnPush,
  styles: `
    main {
      box-sizing: border-box;
      max-width: 32rem;
      margin: 0 auto;
      padding: 3rem 1rem;
      overflow-wrap: anywhere;
    }
    .actions {
      display: flex;
      flex-wrap: wrap;
      gap: 0.5rem;
    }
    button {
      font: inherit;
      color: inherit;
      background: transparent;
      border: 1px solid var(--h-content-border-color);
      border-radius: var(--h-border-radius-md);
      padding: 0.5rem 1rem;
      cursor: pointer;
    }
    code {
      user-select: all;
    }
  `,
  template: `
    <main aria-live="polite">
      @switch (store.view()) {
        @case ('loading') {
          <h1>partition</h1>
          <p>Signing in …</p>
        }
        @case ('signedOut') {
          <h1>Sign in</h1>
          <p>partition shows what you may see after you sign in.</p>
          <div class="actions">
            <button type="button" (click)="follower.signIn()">Sign in</button>
          </div>
        }
        @case ('ended') {
          <h1>Your session ended</h1>
          <p>Sign in again to go on.</p>
          <div class="actions">
            <button type="button" (click)="follower.signIn()">Sign in again</button>
          </div>
        }
        @case ('unlinked') {
          <h1>Your account is not linked</h1>
          <p>
            An account sees nothing until a person on <code>server</code> links it to a user of
            partition, with <code>partition user link &lt;user&gt; &lt;id&gt;</code>. The id of your
            account:
          </p>
          <p>
            <code class="sub">{{ store.sub() }}</code>
          </p>
          <div class="actions">
            <button type="button" (click)="copy()">{{ copied() ? 'Copied' : 'Copy id' }}</button>
            <button type="button" (click)="follower.retry()">Try again</button>
            <button type="button" (click)="session.signOut()">Sign out</button>
          </div>
        }
        @case ('unreachable') {
          <h1>The dispatcher cannot be reached</h1>
          <p>
            The dispatcher or the sign-in does not answer. The app tries again by itself; when this
            stays, ask whether both run on <code>server</code>.
          </p>
          <div class="actions">
            <button type="button" (click)="follower.retry()">Try now</button>
          </div>
        }
      }
    </main>
  `,
})
export class Gate {
  protected readonly store = inject(DashboardStore);
  protected readonly session = inject(Session);
  protected readonly follower = inject(Follower);
  protected readonly copied = signal(false);

  protected copy(): void {
    void navigator.clipboard?.writeText(this.store.sub() ?? '').then(() => this.copied.set(true));
  }
}
