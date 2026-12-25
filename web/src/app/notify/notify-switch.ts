import { ChangeDetectionStrategy, Component, inject } from '@angular/core';
import { HxSwitch } from '@gravionlabs/helix-ui';
import { Notifications } from './notifications';

/** The switch for the notifications of the browser. */
@Component({
  selector: 'app-notify-switch',
  imports: [HxSwitch],
  changeDetection: ChangeDetectionStrategy.OnPush,
  styles: `
    label {
      display: inline-flex;
      align-items: center;
      gap: var(--h-space-2);
      cursor: pointer;
    }
  `,
  template: `
    <label>
      <input
        hx-switch
        type="checkbox"
        role="switch"
        name="notify"
        [checked]="notifications.on()"
        (click)="$event.preventDefault(); toggle()"
      />
      Notify me in this browser
    </label>
  `,
})
export class NotifySwitch {
  protected readonly notifications = inject(Notifications);

  protected toggle(): void {
    if (this.notifications.on()) {
      this.notifications.disable();
    } else {
      void this.notifications.enable();
    }
  }
}
