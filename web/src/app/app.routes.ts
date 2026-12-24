import { Routes, UrlSegment } from '@angular/router';
import { DashboardPage } from './dashboard/dashboard-page';
import { ItemPage } from './item/item';
import { Board } from './room/board';
import { ControlRoom } from './room/control-room';
import { WorkersPage } from './room/workers-page';
import { SettingsPage } from './settings/settings-page';

/** `/settings` and everything below it. */
function settingsPages(segments: UrlSegment[]) {
  return segments[0]?.path === 'settings' ? { consumed: segments } : null;
}

export const routes: Routes = [
  { path: '', component: ControlRoom, title: 'Control room' },
  { path: 'board', component: Board, title: 'Board' },
  { path: 'workers', component: WorkersPage, title: 'Workers' },
  { path: 'dashboard', component: DashboardPage, title: 'Dashboard' },
  // One route for every page of the settings, so that the component stays when the page changes.
  { matcher: settingsPages, component: SettingsPage, title: 'Settings' },
  { path: 'items/:owner/:name/:number', component: ItemPage, title: 'Item' },
  { path: '**', redirectTo: '' },
];
