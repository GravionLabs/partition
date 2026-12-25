import { ChangeDetectionStrategy, Component } from '@angular/core';
import { RouterOutlet } from '@angular/router';
import { UnreadableBanner } from '../room/unreadable-banner';
import { Pause } from './pause';

/**
 * What every page has above it. The layout of Helix has no place for it, so it is the component of
 * the route around the pages.
 */
@Component({
  selector: 'app-pause-frame',
  imports: [Pause, RouterOutlet, UnreadableBanner],
  changeDetection: ChangeDetectionStrategy.OnPush,
  styles: `
    /* The page takes what the warnings and the pause leave, so one that fills the height still ends with it. */
    :host {
      display: grid;
      grid-template-columns: minmax(0, 1fr);
      grid-template-rows: auto auto 1fr;
      height: 100%;
    }
    router-outlet {
      display: none;
    }
  `,
  template: `
    <app-unreadable-banner />
    <app-pause />
    <router-outlet />
  `,
})
export class PauseFrame {}
