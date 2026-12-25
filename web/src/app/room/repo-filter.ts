import { ChangeDetectionStrategy, Component, inject, input } from '@angular/core';
import { type Params, Router } from '@angular/router';

/** Selects the repository of the address, which every page follows. */
@Component({
  selector: 'app-repo-filter',
  changeDetection: ChangeDetectionStrategy.OnPush,
  styles: `
    :host {
      display: flex;
      flex-wrap: wrap;
      align-items: center;
      gap: 0.5rem;
      margin-bottom: 1rem;
    }
    select {
      max-width: 100%;
      min-height: 2.5rem;
      font: inherit;
      color: var(--h-text-color);
      background: var(--h-content-background);
      border: 1px solid var(--h-content-border-color);
      border-radius: var(--h-border-radius-md);
    }
  `,
  template: `
    <label for="repo">Repository</label>
    <select id="repo" (change)="filter($any($event.target).value)">
      <option value="" [selected]="!repo()">All repositories</option>
      @for (name of repos(); track name) {
        <option [value]="name" [selected]="name === repo()">{{ name }}</option>
      }
    </select>
  `,
})
export class RepoFilter {
  readonly repo = input.required<string>();
  readonly repos = input.required<string[]>();
  /** What of the address another repository starts over, such as the page of a list. */
  readonly reset = input<Params>({});
  private readonly router = inject(Router);

  protected filter(repo: string): void {
    void this.router.navigate([], {
      queryParams: { ...this.reset(), repo: repo || null },
      queryParamsHandling: 'merge',
    });
  }
}
