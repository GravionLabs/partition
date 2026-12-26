import { ChangeDetectionStrategy, Component } from '@angular/core';
import { HxPageHeader } from '@gravionlabs/helix-ui';
import { Checklist } from './checklist';

/** The checklist as a page of its own: "Help" opens it also when there are items. */
@Component({
  selector: 'app-first-steps',
  imports: [Checklist, HxPageHeader],
  changeDetection: ChangeDetectionStrategy.OnPush,
  template: `
    <hx-page-header title="First steps" subtitle="From a new instance to the first delivery." />
    <app-checklist />
  `,
})
export class FirstSteps {}
