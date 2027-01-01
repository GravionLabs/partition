import {
  ChangeDetectionStrategy,
  Component,
  computed,
  inject,
  signal,
  viewChild,
} from '@angular/core';
import { HxButton, HxCard, HxEmptyState, HxPageHeader } from '@gravionlabs/helix-ui';
import { Api } from '../data/api';
import { Me } from '../data/me';
import { injectPolled } from '../data/poll';
import type { ReadIntake, ReadSetting } from '../data/read';
import { StateStore } from '../data/state.store';
import { Ago } from '../room/ago';
import { GitHubLink } from '../room/github-link';
import { injectNow, injectRepoFilter } from '../room/page';
import { RepoFilter } from '../room/repo-filter';
import { issue } from '../room/view';
import { HandToPartition } from './handover-dialog';
import { HandSeveralToPartition } from './hand-several-dialog';
import { readyCommand, reasonWords, repoIntake } from './intake';
import { OpenIssues } from './open-issues';
import { RefineQuestions } from './refine-questions';

/** How often the list is read again; the stream has no event of it. */
export const intakeEvery = 30_000;

/**
 * The open questions of refine runs, and what waits before it can be an item: per repository the open proposals and the issues that are
 * not accepted, and the other open issues of a chosen repository. A person with the right hands one
 * over, or several of the other open issues together; where a ready mark is missing the page also
 * names the command.
 */
@Component({
  selector: 'app-intake-page',
  imports: [
    Ago,
    GitHubLink,
    HandSeveralToPartition,
    HandToPartition,
    HxButton,
    HxCard,
    HxEmptyState,
    HxPageHeader,
    OpenIssues,
    RefineQuestions,
    RepoFilter,
  ],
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
      <app-refine-questions [repo]="filter.repo()" />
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
                        severity="secondary"
                        size="small"
                        type="button"
                        [attr.aria-label]="'Copy the command: ' + line"
                        (click)="copy(line)"
                      >
                        <i class="pi pi-copy" aria-hidden="true"></i>&nbsp;Copy
                      </button>
                      @if (me.changes(i.user)) {
                        <button
                          hx-button
                          severity="secondary"
                          size="small"
                          type="button"
                          class="hand-over"
                          [attr.aria-label]="'Hand over to partition: #' + i.number"
                          (click)="handTo.ask({ repo: i.repo, number: i.number })"
                        >
                          Hand over to partition
                        </button>
                      }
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
      <app-hand-to-partition #handTo [settings]="settings()" (handedOver)="reload()" />
      <app-hand-several-to-partition #handSeveral (handedOver)="reload()" />
      @if (chosen(); as repo) {
        <app-open-issues
          [repo]="repo"
          (handOver)="handTo.ask($event)"
          (handOverSelected)="handSeveral.ask($event)"
        />
      } @else if (repoNames().length) {
        <p class="choose muted">Choose a repository above to see its other open issues.</p>
      }
    }
  `,
})
export class IntakePage {
  protected readonly store = inject(StateStore);
  protected readonly filter = injectRepoFilter();
  protected readonly now = injectNow();
  private readonly api = inject(Api);
  protected readonly copied = signal('');

  protected readonly me = inject(Me);
  private readonly openIssues = viewChild(OpenIssues);
  /** Counts the handovers: the lists are read again after one. */
  private readonly handedOver = signal(0);

  /** The settings of the repositories the person sees; null until they are read. */
  private readonly stored = injectPolled<ReadSetting[]>(intakeEvery, () => ({
    key: 'settings',
    read: async (signal) => {
      const response = await this.api.get('/v1/settings', signal);
      if (!response.ok) {
        throw new Error(`settings: ${response.status}`);
      }
      return ((await response.json()) as { settings: ReadSetting[] }).settings;
    },
  }));
  protected readonly settings = this.stored.value;

  /** "missing" for a dispatcher without the endpoint. */
  protected readonly polled = injectPolled<ReadIntake | 'missing'>(intakeEvery, () => {
    this.handedOver();
    return {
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
    };
  });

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
        // Also one an operator may hand issues over in without being its user.
        ...(this.me.me()?.repos ?? []),
        // Also a repository that has nothing in partition yet.
        ...(this.settings() ?? []).flatMap((s) =>
          s.name === 'repository' && s.repo ? [s.repo] : [],
        ),
        ...(intake ? repoIntake(intake, '').map((r) => r.repo) : []),
      ]),
    ].sort();
  });

  /** The repository whose open issues are listed: that of the filter, or the only one. */
  protected readonly chosen = computed(
    () => this.filter.repo() || (this.repoNames().length === 1 ? this.repoNames()[0] : ''),
  );

  protected readonly link = issue;
  protected readonly words = reasonWords;
  protected readonly command = readyCommand;

  protected reload(): void {
    this.handedOver.update((n) => n + 1);
    this.openIssues()?.reload();
  }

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
