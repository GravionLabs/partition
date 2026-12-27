import { Injectable, signal, TemplateRef } from '@angular/core';

/**
 * The button **Pause** of the top bar. `Pause` owns it, with its dialog and its state; the frame only
 * places the template in the top bar, which it alone can reach.
 */
@Injectable({ providedIn: 'root' })
export class PauseAction {
  readonly template = signal<TemplateRef<unknown> | undefined>(undefined);
}
