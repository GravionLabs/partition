import { ChangeDetectionStrategy, Component, input, output, viewChild } from '@angular/core';
import type { ReadSetting } from '../data/read';
import { LastChange } from './last-change';
import { type OwnValues } from './worker-values';
import { WorkerSettings } from './worker-settings';
import { WorkerTiers } from './worker-tiers';

/** The defaults for all workers: their settings and their models. */
@Component({
  selector: 'app-worker-defaults',
  imports: [LastChange, WorkerSettings, WorkerTiers],
  changeDetection: ChangeDetectionStrategy.OnPush,
  styles: `
    :host {
      display: block;
      min-width: 0;
    }
  `,
  template: `
    <app-worker-settings
      [setting]="setting()"
      [workers]="workers()"
      [mayChange]="true"
      (answered)="answered.emit($event)"
    />
    <app-worker-tiers
      [setting]="setting()"
      [workers]="workers()"
      [mayChange]="true"
      (answered)="answered.emit($event)"
    />
    <app-last-change [setting]="setting()" [now]="now()" />
  `,
})
export class WorkerDefaults {
  readonly setting = input.required<ReadSetting>();
  /** Every worker with its own values. */
  readonly workers = input.required<OwnValues[]>();
  readonly now = input.required<number>();
  readonly answered = output<ReadSetting>();

  private readonly settings = viewChild(WorkerSettings);
  private readonly models = viewChild(WorkerTiers);

  dirty(): boolean {
    return !!(this.settings()?.dirty() || this.models()?.dirty());
  }

  discard(): void {
    this.settings()?.discard();
    this.models()?.discard();
  }
}
