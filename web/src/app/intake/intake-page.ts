import { ChangeDetectionStrategy, Component, computed, inject, signal } from '@angular/core';
import { HxButton, HxCard, HxEmptyState, HxPageHeader } from '@gravionlabs/helix-ui';
import { Api } from '../data/api';
import { injectPolled } from '../data/poll';
import type { ReadIntake } from '../data/read';
import { StateStore } from '../data/state.store';
import { Ago } from '../room/ago';
import { GitHubLink } from '../room/github-link';
import { injectNow, injectRepoFilter } from '../room/page';
import { RepoFilter } from '../room/repo-filter';
import { issue } from '../room/view';
import { readyCommand, reasonWords, repoIntake } from './intake';

/** How often the list is read again; the stream has no event of it. */
export const intakeEvery = 30_000;

/**
 * What waits before it can be an item: per repository the open proposals and the issues that are
 * not accepted. The page shows and links; where a ready mark is missing it names the command.
 */
@Component({
  selector: 'app-intake-page',
  imports: [Ago, GitHubLink, HxButton, HxCard, HxEmptyState, HxPageHeader, RepoFilter],
  changeDetection: ChangeDetectionStrategy.OnPush,
  styles: `
    :host {
      display: block;
      min-width: 0;
    }
    hx-card {
      display: block;
      margin-bottom: var(--h-space-4);
      overflow-wrap: anywhere;
    }
    p {
      margin: var(--h-space-1) 0;
    }
    .muted {
      color: var(--h-text-muted-color);
    }
    ul {
      margin: 0;
      padding: 0;
      list-style: none;
    }
    li + li {
      margin-top: var(--h-space-3);
      padding-top: var(--h-space-3);
      border-top: 1px solid var(--h-content-border-color);
    }
    .head {
      display: flex;
      align-items: center;
      justify-content: space-between;
      gap: var(--h-space-2);
    }
    .head a.title {
      min-width: 0;
      color: var(--h-primary-color);
    }
    .head a.title:focus-visible {
      outline: 2px solid var(--h-primary-color);
      outline-offset: 2px;
    }
    .command {
      display: flex;
      flex-wrap: wrap;
      align-items: center;
      gap: var(--h-space-2);
    }
    .command code {
      min-width: 0;
      padding: var(--h-space-1) var(--h-space-2);
      border: 1px solid var(--h-content-border-color);
      border-radius: var(--h-border-radius-md);
    }
  `,
  template: `
    <hx-page-header title="Intake" subtitle="What waits to be accepted?">
      <div hxPageActions class="page-actions">
        @if (store.state()) {
          <app-repo-filter [repo]="filter.repo()" [repos]="repoNames()" />
        }
      </div>
    </hx-page-header>
    @if (store.state()) {
      @if (polled.value() === 'missing') {
        <p role="alert">
          This dispatcher has no intake list: it runs an older version of partition.
        </p>
      } @else if (polled.failed()) {
        <p role="alert">
          The intake cannot be read{{ intake() ? ', so what is shown may be old' : '' }}.
        </p>
      }
      @if (intake()) {
        @for (r of shown(); track r.repo) {
          <hx-card [title]="r.repo" [headingLevel]="2" [attr.data-repo]="r.repo">
            @if (r.unread) {
              <p class="unread">Not read completely yet: issues may be missing.</p>
            }
            <ul>
              @for (i of r.issues; track i.number) {
                <li [attr.data-issue]="i.number">
                  <p class="head">
                    <a
                      class="title"
                      [href]="link(i.repo, i.number)"
                      target="_blank"
                      rel="noopener noreferrer"
                      >#{{ i.number }}{{ i.title ? ' ' + i.title : '' }}</a
                    >
                    <app-github-link [repo]="i.repo" [number]="i.number" />
                  </p>
                  <p class="reason">{{ words(i.code) }}</p>
                  <p class="age muted">
                    @if (i.created_at) {
                      Opened <app-ago [at]="i.created_at" [now]="now()" />
                    } @else {
                      Age unknown
                    }
                  </p>
                  @if (command(i); as line) {
                    <p class="command">
                      <code>{{ line }}</code>
                      <button
                        hx-button
                        variant="outlined"
                        size="small"
                        type="button"
                        [attr.aria-label]="'Copy the command: ' + line"
                        (click)="copy(line)"
                      >
                        <i class="pi pi-copy" aria-hidden="true"></i>&nbsp;Copy
                      </button>
                    </p>
                    <p class="muted">
                      Run it on <code>server</code>. It shows the text and asks first.
                    </p>
                  }
                </li>
              }
            </ul>
          </hx-card>
        } @empty {
          <hx-empty-state icon="pi pi-inbox" title="Nothing waits." />
        }
      } @else if (!polled.failed() && !polled.value()) {
        <p role="status">Reading the intake …</p>
      }
      <p class="copied muted" role="status">{{ copied() }}</p>
    }
  `,
})
export class IntakePage {
  protected readonly store = inject(StateStore);
  protected readonly filter = injectRepoFilter();
  protected readonly now = injectNow();
  private readonly api = inject(Api);
  protected readonly copied = signal('');

  /** "missing" for a dispatcher without the endpoint. */
  protected readonly polled = injectPolled<ReadIntake | 'missing'>(intakeEvery, () => ({
    key: 'intake',
    read: async (signal) => {
      const response = await this.api.get('/v1/intake', signal);
      if (response.status === 404) {
        return 'missing';
      }
      if (!response.ok) {
        throw new Error(`intake: ${response.status}`);
      }
      return (await response.json()) as ReadIntake;
    },
  }));

  protected readonly intake = computed(() => {
    const value = this.polled.value();
    return value === 'missing' ? null : value;
  });
  protected readonly shown = computed(() => {
    const intake = this.intake();
    return intake ? repoIntake(intake, this.filter.repo()) : [];
  });
  protected readonly repoNames = computed(() => {
    const intake = this.intake();
    return [
      ...new Set([
        ...this.filter.repos(),
        ...(intake ? repoIntake(intake, '').map((r) => r.repo) : []),
      ]),
    ].sort();
  });

  protected readonly link = issue;
  protected readonly words = reasonWords;
  protected readonly command = readyCommand;

  protected async copy(line: string): Promise<void> {
    this.copied.set('');
    try {
      await navigator.clipboard.writeText(line);
      this.copied.set(`Copied: ${line}`);
    } catch {
      this.copied.set('Copying failed. Select the command and copy it.');
    }
  }
}
