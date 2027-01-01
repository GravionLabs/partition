import {
  ComponentRef,
  DestroyRef,
  Directive,
  effect,
  inject,
  input,
  ViewContainerRef,
} from '@angular/core';
import type { ReadVersions } from './data/read-instance';

/**
 * The place of `VersionStatus` in the status bar. Its code and that of the update of partition are
 * loaded with the first newer release, as the first load has no room for them.
 */
@Directive({ selector: '[appVersionSlot]' })
export class VersionSlot {
  readonly appVersionSlot = input.required<ReadVersions | null>();

  constructor() {
    const container = inject(ViewContainerRef);
    const destroy = inject(DestroyRef);
    let shown: ComponentRef<unknown> | undefined;
    let asked = false;
    effect(() => {
      const state = this.appVersionSlot();
      shown?.setInput('state', state);
      if (asked || !state?.newest_release?.newer) {
        return;
      }
      // Once: a browser keeps a failed import, so to try again would change nothing.
      asked = true;
      void import('./version-status').then(({ VersionStatus }) => {
        if (!destroy.destroyed) {
          shown = container.createComponent(VersionStatus);
          shown.setInput('state', this.appVersionSlot());
        }
      });
    });
  }
}
