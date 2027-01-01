import { ChangeDetectionStrategy, Component } from '@angular/core';
import { CompareLink } from './compare-link';

/** The page of the defaults for a person who is not shown the defaults: the figures are still to compare. */
@Component({
  selector: 'app-no-defaults',
  imports: [CompareLink],
  changeDetection: ChangeDetectionStrategy.OnPush,
  template: `
    <p>
      Read-only: only an admin is shown the defaults for all workers, and only an admin changes
      them.
    </p>
    <p>Lean sessions</p>
    <app-compare-link setting="lean_sessions" />
  `,
})
export class NoDefaults {}
