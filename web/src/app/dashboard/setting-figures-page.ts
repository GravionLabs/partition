import { ChangeDetectionStrategy, Component, computed, effect, inject } from '@angular/core';
import { toSignal } from '@angular/core/rxjs-interop';
import { ActivatedRoute, Router } from '@angular/router';
import { HxPageHeader, HxSkeleton } from '@gravionlabs/helix-ui';
import { Api } from '../data/api';
import { injectPolled } from '../data/poll';
import type { ReadSettingFigures } from '../data/read-setting-figures';
import { numericDate } from '../room/format';
import { injectNow, injectRepoFilter } from '../room/page';
import { RepoFilter } from '../room/repo-filter';
import { readEvery } from '../room/today';
import { labelOf } from '../settings/limits';
import { settingPeriod } from './setting-period';
import { SettingTables } from './setting-tables';

/** The figures with each value of one setting; the address names the setting and the period. */
@Component({
  selector: 'app-setting-figures-page',
  imports: [HxPageHeader, HxSkeleton, RepoFilter, SettingTables],
  changeDetection: ChangeDetectionStrategy.OnPush,
  styles: `
    :host {
      display: block;
      min-width: 0;
    }
  `,
  template: `
    <hx-page-header title="Compare figures" [subtitle]="subtitle()">
      <div hxPageActions>
        <app-repo-filter [repo]="filter.repo()" [repos]="filter.repos()" />
      </div>
    </hx-page-header>
    @if (failed()) {
      <p role="alert">The figures cannot be read. They are asked for again every minute.</p>
    }
    @if (figures(); as f) {
      @if (nothing()) {
        <p role="status">
          Nothing happened in this period: no item was open and no session ran{{
            filter.repo() ? ' for ' + filter.repo() : ''
          }}.
        </p>
      } @else {
        @if (alone()) {
          <p role="status">
            There is nothing to compare: the setting had one value in this period.
          </p>
        }
        <p>The values can differ in their work too, so a difference can be chance.</p>
        <app-setting-tables [items]="f.items" [sessions]="f.sessions" />
      }
    } @else if (!failed()) {
      <div role="status" aria-label="Reading the figures">
        <hx-skeleton height="12rem" />
      </div>
    }
  `,
})
export class SettingFiguresPage {
  protected readonly filter = injectRepoFilter();
  private readonly api = inject(Api);
  private readonly router = inject(Router);
  private readonly now = injectNow();
  private readonly query = toSignal(inject(ActivatedRoute).queryParamMap, { requireSync: true });
  private readonly setting = computed(() => this.query().get('setting') ?? '');
  /** The period of the address; null without one. */
  private readonly period = computed(() => {
    const since = this.query().get('start') ?? '';
    const until = this.query().get('end') ?? '';
    return Date.parse(until) > Date.parse(since) ? { since, until } : null;
  });

  private readonly polled = injectPolled<ReadSettingFigures>(readEvery, () => {
    const setting = this.setting();
    const period = this.period();
    const repo = this.filter.repo();
    return {
      key: `${setting} ${period?.since} ${period?.until} ${repo}`,
      read: async (signal) => {
        if (!period) {
          // The address is about to name one.
          return new Promise<never>(() => undefined);
        }
        const query = new URLSearchParams({
          setting,
          since: period.since,
          until: period.until,
          ...(repo ? { repo } : {}),
        });
        const response = await this.api.get(`/v1/setting-figures?${query}`, signal);
        if (!response.ok) {
          throw new Error(`status ${response.status}`);
        }
        return (await response.json()) as ReadSettingFigures;
      },
    };
  });
  protected readonly figures = this.polled.value;
  protected readonly failed = this.polled.failed;
  protected readonly nothing = computed(() => {
    const f = this.figures();
    return !!f && !f.items.length && !f.sessions.length;
  });
  /** Whether at most one value is there; `unknown` is none of the setting. */
  protected readonly alone = computed(() => {
    const f = this.figures();
    const values = [...(f?.items ?? []), ...(f?.sessions ?? [])].map((row) => row.value);
    return new Set(values.filter((value) => value !== 'unknown')).size < 2;
  });
  protected readonly subtitle = computed(() => {
    const period = this.period();
    const label = labelOf(this.setting());
    return period
      ? `${label}, ${numericDate(Date.parse(period.since))} to ${numericDate(Date.parse(period.until))}`
      : label;
  });

  constructor() {
    // An address without a period gets the one that ends now, so that a reload shows the same.
    effect(() => {
      if (!this.period()) {
        void this.router.navigate([], {
          queryParams: settingPeriod(this.now()),
          queryParamsHandling: 'merge',
          replaceUrl: true,
        });
      }
    });
  }
}
