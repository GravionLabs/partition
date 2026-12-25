import { ChangeDetectionStrategy, Component } from '@angular/core';
import { RouterOutlet } from '@angular/router';
import { Pause } from './pause';

/**
 * What every page has above it. The layout of Helix has no place for it, so it is the component of
 * the route around the pages.
 */
@Component({
  selector: 'app-pause-frame',
  imports: [Pause, RouterOutlet],
  changeDetection: ChangeDetectionStrategy.OnPush,
  styles: `
    /* The page takes what the pause leaves, so one that fills the height still ends with it. */
    :host {
      display: grid;
      grid-template-columns: minmax(0, 1fr);
      grid-template-rows: auto 1fr;
      height: 100%;
    }
    router-outlet {
      display: none;
    }
  `,
  template: `
    <app-pause />
    <router-outlet />
  `,
})
export class PauseFrame {}
