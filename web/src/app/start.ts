import { ChangeDetectionStrategy, Component } from '@angular/core';
import { HelixPageHeader } from '@gravionlabs/helix-shell';

/** The start page, without data so far. */
@Component({
  selector: 'app-start',
  imports: [HelixPageHeader],
  changeDetection: ChangeDetectionStrategy.OnPush,
  template: `
    <helix-page-header title="Control room" subtitle="What needs a person?" />
    <p>This page shows no data yet.</p>
  `,
})
export class Start {}
