import { ChangeDetectionStrategy, Component, computed, input } from '@angular/core';
import { RouterLink } from '@angular/router';
import { settingPeriod } from '../dashboard/setting-period';
import { injectNow, injectRepoFilter } from '../room/page';
import { labelOf } from './limits';

/** The link from a setting to the figures with its values; it changes nothing. */
@Component({
  selector: 'app-compare-link',
  imports: [RouterLink],
  changeDetection: ChangeDetectionStrategy.OnPush,
  styles: `
    :host {
      display: block;
    }
  `,
  template: `<a
    routerLink="/dashboard/setting-figures"
    [queryParams]="params()"
    queryParamsHandling="replace"
    [attr.aria-label]="'Compare figures: ' + label()"
    >Compare figures</a
  >`,
})
export class CompareLink {
  /** The key of `partition report --by`. */
  readonly setting = input.required<string>();
  /** When the value that holds was set; not known for a default. */
  readonly changedAt = input<string | undefined>(undefined);
  private readonly now = injectNow();
  private readonly filter = injectRepoFilter();
  protected readonly label = computed(() => labelOf(this.setting()));
  protected readonly params = computed(() => ({
    setting: this.setting(),
    ...settingPeriod(this.now(), this.changedAt()),
    ...(this.filter.repo() ? { repo: this.filter.repo() } : {}),
  }));
}
