import {
  ChangeDetectionStrategy,
  Component,
  computed,
  inject,
  input,
  signal,
} from '@angular/core';
import { RouterLink } from '@angular/router';
import { HxButton, HxCard, HxEmptyState, HxPageHeader, HxTag } from '@gravionlabs/helix-ui';
import { Api } from '../data/api';
import { injectPolled } from '../data/poll';
import type { ReadSetting } from '../data/read';
import { StateStore } from '../data/state.store';
import { Ago } from '../room/ago';
import { injectNow, injectRepoFilter } from '../room/page';
import { RepoFilter } from '../room/repo-filter';
import { itemPage } from '../room/view';
import {
  commands,
  linked,
  outcome,
  repoReleases,
  shortCommit,
  stepWords,
  waitsFor,
} from './releases';

/** How often the repositories with a release section are read again. */
export const settingsEvery = 60_000;

/** A sentence of the dispatcher with its addresses as links. */
@Component({
  selector: 'app-linked',
  changeDetection: ChangeDetectionStrategy.OnPush,
  styles: `
    a {
      color: var(--h-primary-color);
    }
  `,
  template: `@for (part of parts(); track $index) {
    @if (part.href) {
      <a [href]="part.href" target="_blank" rel="noopener noreferrer">{{ part.text }}</a>
    } @else {
      <span>{{ part.text }}</span>
    }
  }`,
})
export class Linked {
  readonly text = input.required<string>();
  protected readonly parts = computed(() => linked(this.text()));
}

/**
 * The releases of each repository: the open one with what it waits for, and the last ended one.
 * The page shows and links; where a person has to act it names the command to copy.
 */
@Component({
  selector: 'app-releases-page',
  imports: [
    Ago,
    HxButton,
    HxCard,
    HxEmptyState,
    HxPageHeader,
    HxTag,
    Linked,
    RepoFilter,
    RouterLink,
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
    h3 {
      margin: var(--h-space-4) 0 var(--h-space-2);
      font-size: var(--h-font-size-md);
    }
    p {
      margin: var(--h-space-1) 0;
    }
    .muted {
      color: var(--h-text-muted-color);
    }
    .tags {
      display: flex;
      flex-wrap: wrap;
      gap: var(--h-space-2);
    }
    ul {
      margin: var(--h-space-1) 0;
      padding: 0;
      list-style: none;
    }
    .items {
      display: flex;
      flex-wrap: wrap;
      gap: var(--h-space-1) var(--h-space-2);
    }
    .command {
      display: flex;
      flex-wrap: wrap;
      align-items: center;
      gap: var(--h-space-2);
      margin-bottom: var(--h-space-3);
    }
    .command span {
      flex: 1 0 100%;
    }
    .command code {
      min-width: 0;
      padding: var(--h-space-1) var(--h-space-2);
      border: 1px solid var(--h-content-border-color);
      border-radius: var(--h-border-radius-md);
    }
    a {
      color: var(--h-primary-color);
    }
    a:focus-visible {
      outline: 2px solid var(--h-primary-color);
      outline-offset: 2px;
    }
  `,
  template: `
    <hx-page-header title="Releases" subtitle="What waits to be released?">
      <div hxPageActions class="page-actions">
        @if (store.state()) {
          <app-repo-filter [repo]="filter.repo()" [repos]="repoNames()" />
        }
      </div>
    </hx-page-header>
    <p>
      <a
        class="all"
        routerLink="/releases/all"
        [queryParams]="filter.repo() ? { repo: filter.repo() } : {}"
        queryParamsHandling="replace"
        >All releases</a
      >
    </p>
    @if (store.state(); as state) {
      @if (settings.failed()) {
        <p role="alert">
          The settings cannot be read, so a repository without a release may be missing.
        </p>
      }
      @for (r of shown(); track r.repo) {
        <hx-card [title]="r.repo" [headingLevel]="2" [attr.data-repo]="r.repo">
          @if (r.open; as open) {
            <h3>Open release {{ open.number }}</h3>
            <p class="tags">
              <hx-tag severity="secondary" [value]="step(open.step)" />
              @if (open.needs_person) {
                <hx-tag severity="warn" icon="pi pi-user" value="Needs you" />
              }
            </p>
            @if (waitsFor(open, state.tasks ?? []); as waiting) {
              <p class="waiting">Waits for <app-linked [text]="waiting" /></p>
            }
            @if (open.candidate; as c) {
              <p class="candidate">
                Candidate
                @if (c.url) {
                  <a [href]="c.url" target="_blank" rel="noopener noreferrer">{{
                    c.version || short(c.commit)
                  }}</a>
                } @else {
                  {{ c.version || short(c.commit) }}
                }
              </p>
            } @else {
              <p class="candidate muted">No candidate yet.</p>
            }
            @if (open.run_url) {
              <p>
                <a class="run" [href]="open.run_url" target="_blank" rel="noopener noreferrer"
                  >Run on GitHub</a
                >
              </p>
            }
            @if (open.items.length) {
              <p>Items</p>
              <ul class="items">
                @for (n of open.items; track n) {
                  <li>
                    <a [routerLink]="page(open.repo, n)" queryParamsHandling="preserve">#{{ n }}</a>
                  </li>
                }
              </ul>
            }
            @if (open.needs_person && commandsOf(open).length) {
              <h3>What you can do</h3>
              <p class="muted">Run a command on <code>server</code>.</p>
              <ul>
                @for (c of commandsOf(open); track c.name) {
                  <li class="command">
                    <span>{{ c.does }}</span>
                    <code>{{ c.line }}</code>
                    <button
                      hx-button
                      severity="secondary"
                      size="small"
                      type="button"
                      [attr.aria-label]="'Copy the command: ' + c.line"
                      (click)="copy(c.line)"
                    >
                      <i class="pi pi-copy" aria-hidden="true"></i>&nbsp;Copy
                    </button>
                  </li>
                }
              </ul>
            }
          } @else {
            <p class="none">Open release: none</p>
          }
          @if (r.ended; as ended) {
            <h3>Last ended release</h3>
            @let how = outcomeOf(ended.step);
            <p class="tags">
              <hx-tag [severity]="how.severity" [icon]="how.icon" [value]="how.value" />
            </p>
            <p class="version">
              @if (ended.released_version; as version) {
                Version {{ version }}
              } @else if (ended.candidate?.version; as version) {
                Candidate {{ version }}
              } @else if (ended.commit) {
                Commit {{ short(ended.commit) }}
              } @else {
                No version
              }
              @if (ended.ended_at) {
                · ended <app-ago [at]="ended.ended_at" [now]="now()" />
              }
            </p>
            @if (ended.deployment; as deployment) {
              <p class="reason">
                Deployment {{ deployment.state }}
                @if (deployment.worker) {
                  on {{ deployment.worker }}
                }
                @if (deployment.state === 'failed') {
                  : {{ deployment.reason }}. Run it again with
                  <code>partition release redeploy {{ ended.repo }}</code>
                }
              </p>
            }
            @if (ended.reason && ended.step !== 'empty') {
              <p class="reason"><app-linked [text]="ended.reason" /></p>
            }
          }
        </hx-card>
      } @empty {
        @if (settings.value()) {
          <hx-empty-state icon="pi pi-tag" title="No repository makes releases." />
        } @else if (!settings.failed()) {
          <p role="status">Reading the settings …</p>
        }
      }
      <p class="copied muted" role="status">{{ copied() }}</p>
    }
  `,
})
export class ReleasesPage {
  protected readonly store = inject(StateStore);
  protected readonly filter = injectRepoFilter();
  protected readonly now = injectNow();
  private readonly api = inject(Api);
  protected readonly copied = signal('');

  /** Which releases the state has: a new one may be of a repository that had no section before. */
  private readonly known = computed(() =>
    (this.store.state()?.releases ?? []).map((r) => `${r.repo}#${r.number}`).join(' '),
  );

  protected readonly settings = injectPolled<ReadSetting[]>(settingsEvery, () => {
    this.known();
    return {
      key: 'settings',
      read: async (signal) => {
        const response = await this.api.get('/v1/settings', signal);
        if (!response.ok) {
          throw new Error(`settings: ${response.status}`);
        }
        return ((await response.json()) as { settings: ReadSetting[] }).settings;
      },
    };
  });

  private readonly all = computed(() =>
    repoReleases(this.settings.value() ?? [], this.store.state()?.releases ?? [], ''),
  );
  protected readonly shown = computed(() =>
    repoReleases(
      this.settings.value() ?? [],
      this.store.state()?.releases ?? [],
      this.filter.repo(),
    ),
  );
  protected readonly repoNames = computed(() =>
    [...new Set([...this.filter.repos(), ...this.all().map((r) => r.repo)])].sort(),
  );

  protected readonly step = stepWords;
  protected readonly outcomeOf = outcome;
  protected readonly short = shortCommit;
  protected readonly page = itemPage;
  protected readonly commandsOf = commands;
  protected readonly waitsFor = waitsFor;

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
