import { ChangeDetectionStrategy, Component, inject, input } from '@angular/core';
import { HxInput, HxSelect } from '@gravionlabs/helix-ui';
import { ItemsView } from './items-view';

/** The filter of one column of the list of items. */
@Component({
  selector: 'app-items-filter',
  imports: [HxInput, HxSelect],
  changeDetection: ChangeDetectionStrategy.OnPush,
  styles: `
    :host {
      display: block;
      min-width: 0;
    }
    /* In a narrow column the chosen value is shortened, not the control cut off. */
    :host ::ng-deep .hx-select-trigger {
      width: 100%;
      min-width: 0;
    }
    input,
    hx-select {
      width: 100%;
      min-width: 0;
      max-width: 20rem;
    }
  `,
  template: `
    @switch (field()) {
      @case ('title') {
        <input
          hx-input
          size="small"
          id="search"
          type="search"
          placeholder="Number or title"
          aria-label="Search by number or title"
          [value]="view.choice().q"
          (input)="view.search('q', $any($event.target).value)"
        />
      }
      @case ('number') {
        <input
          hx-input
          size="small"
          id="number"
          type="search"
          inputmode="numeric"
          aria-label="Filter by number"
          [value]="view.choice().number"
          (input)="view.search('number', $any($event.target).value)"
        />
      }
      @case ('sessions') {
        <input
          hx-input
          size="small"
          id="sessions"
          type="search"
          inputmode="numeric"
          aria-label="Filter by sessions"
          [value]="view.choice().sessions"
          (input)="view.search('sessions', $any($event.target).value)"
        />
      }
      @case ('pull') {
        <input
          hx-input
          size="small"
          id="pull"
          type="search"
          inputmode="numeric"
          aria-label="Filter by pull request"
          [value]="view.choice().pull"
          (input)="view.search('pull', $any($event.target).value)"
        />
      }
      @case ('repo') {
        <hx-select
          size="small"
          inputId="repo"
          ariaLabel="Filter by repository"
          optionLabel="label"
          optionValue="value"
          [options]="view.options('repo')"
          [value]="view.selected('repo')"
          (valueChange)="view.pickOption('repo', $any($event) ?? '')"
        />
      }
      @case ('step') {
        <hx-select
          size="small"
          inputId="step"
          ariaLabel="Filter by step"
          optionLabel="label"
          optionValue="value"
          [options]="view.options('step')"
          [value]="view.selected('step')"
          (valueChange)="view.pickOption('step', $any($event))"
        />
      }
      @case ('user') {
        <hx-select
          size="small"
          inputId="user"
          ariaLabel="Filter by user"
          optionLabel="label"
          optionValue="value"
          [options]="view.options('user')"
          [value]="view.selected('user')"
          (valueChange)="view.pickOption('user', $any($event))"
        />
      }
      @case ('level') {
        <hx-select
          size="small"
          inputId="priority"
          ariaLabel="Filter by priority"
          optionLabel="label"
          optionValue="value"
          [options]="view.options('priority')"
          [value]="view.selected('priority')"
          (valueChange)="view.pickOption('priority', $any($event))"
        />
      }
    }
  `,
})
export class ItemsFilter {
  readonly field = input.required<string>();
  protected readonly view = inject(ItemsView);
}
