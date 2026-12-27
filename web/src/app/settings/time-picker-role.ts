import { afterNextRender, Directive, ElementRef, inject } from '@angular/core';

/**
 * The field of a Helix time picker says whether its popup is open, which ARIA allows a combobox
 * and not a text box. Helix gives it no role, so the app does, until it does itself.
 */
@Directive({ selector: '[appTimePickerRole]' })
export class TimePickerRole {
  constructor() {
    const host = inject<ElementRef<HTMLElement>>(ElementRef).nativeElement;
    afterNextRender(() => host.querySelector('input')?.setAttribute('role', 'combobox'));
  }
}
