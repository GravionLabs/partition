import { ChangeDetectionStrategy, Component, computed, inject, input } from '@angular/core';
import { type Params, Router } from '@angular/router';
import { FilterSelect } from './filter-select';

/** Selects the repository of the address, which every page follows. */
@Component({
  selector: 'app-repo-filter',
  imports: [FilterSelect],
  changeDetection: ChangeDetectionStrategy.OnPush,
  styles: `
    :host {
      display: contents;
    }
  `,
  template: `
    <app-filter-select
      name="repo"
      label="Repository"
      [options]="options()"
      [value]="repo()"
      (picked)="filter($event)"
    />
  `,
})
export class RepoFilter {
  readonly repo = input.required<string>();
  readonly repos = input.required<string[]>();
  /** What of the address another repository starts over, such as the page of a list. */
  readonly reset = input<Params>({});
  protected readonly options = computed(() => [
    { value: '', label: 'All repositories' },
    ...this.repos().map((name) => ({ value: name, label: name })),
  ]);
  private readonly router = inject(Router);

  protected filter(repo: string): void {
    void this.router.navigate([], {
      queryParams: { ...this.reset(), repo: repo || null },
      queryParamsHandling: 'merge',
    });
  }
}
