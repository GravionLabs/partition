import { ChangeDetectionStrategy, Component, inject } from '@angular/core';
import { HxMessage } from '@gravionlabs/helix-ui';
import { Notifications, type NotifyProblem } from './notifications';

const words: Record<NotifyProblem, string> = {
  denied:
    'Notifications are blocked for this page. Allow them in the settings of your browser for this site, then switch them on again.',
  dismissed:
    'Your browser did not get your permission. Switch notifications on again and allow them when it asks.',
  unsupported:
    'This browser cannot show notifications from this page. Use another browser, or ask for the notifier of the dispatcher, which needs no open tab.',
};

/** Why notifications are not on, in words; nothing while there is no problem. */
@Component({
  selector: 'app-notify-problem',
  imports: [HxMessage],
  changeDetection: ChangeDetectionStrategy.OnPush,
  styles: `
    hx-message {
      display: block;
      margin-bottom: var(--h-space-4);
    }
  `,
  template: `
    <div role="status">
      @if (notifications.problem(); as problem) {
        <hx-message severity="warn">{{ words[problem] }}</hx-message>
      }
    </div>
  `,
})
export class NotifyProblemMessage {
  protected readonly notifications = inject(Notifications);
  protected readonly words = words;
}
