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
  template: `
    <app-pause />
    <router-outlet />
  `,
})
export class PauseFrame {}
