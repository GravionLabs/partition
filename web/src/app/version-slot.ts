import {
  ComponentRef,
  DestroyRef,
  Directive,
  effect,
  inject,
  input,
  untracked,
  ViewContainerRef,
} from '@angular/core';
import { isAdmin, Me } from './data/me';
import type { ReadVersions } from './data/read-instance';

/**
 * The place of `VersionStatus` in the status bar. Its code and that of the update of partition are
 * loaded with the first newer release, or for an admin, who checks for updates there, as the first
 * load has no room for them. To know an admin, it reads who the person is.
 */
@Directive({ selector: '[appVersionSlot]' })
export class VersionSlot {
  readonly appVersionSlot = input.required<ReadVersions | null>();

  constructor() {
    const container = inject(ViewContainerRef);
    const destroy = inject(DestroyRef);
    const me = inject(Me);
    let shown: ComponentRef<unknown> | undefined;
    let asked = false;
    let asking: ReturnType<typeof setTimeout> | undefined;
    destroy.onDestroy(() => clearTimeout(asking));
    effect(() => {
      const state = this.appVersionSlot();
      shown?.setInput('state', state);
      const person = me.me();
      if (state && !person) {
        // After the page, whose own read then serves here too: it is asked once.
        clearTimeout(asking);
        asking = setTimeout(() => untracked(() => void me.read()));
      }
      if (asked || !(state?.newest_release?.newer || isAdmin(person))) {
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
