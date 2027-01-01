import { RouterStateSnapshot, Routes, UrlSegment } from '@angular/router';
import { dropItemsChoice } from './items/choice';
import { PauseFrame } from './pause/pause-frame';
// Its type only: the code of the settings is loaded with its page.
import type { SettingsPage } from './settings/settings-page';

/** `/settings` and everything below it. */
function settingsPages(segments: UrlSegment[]) {
  return segments[0]?.path === 'settings' ? { consumed: segments } : null;
}

/** `/tasks` and `/tasks/:owner/:name/:number`, which opens one of them. */
function taskPages(segments: UrlSegment[]) {
  const [first, owner, name, number] = segments;
  if (first?.path !== 'tasks' || (segments.length !== 1 && segments.length !== 4)) {
    return null;
  }
  const posParams: Record<string, UrlSegment> = segments.length === 4 ? { owner, name, number } : {};
  return { consumed: segments, posParams };
}

/** `/flows/<name>` and `/flows/<name>/<version>`: one route, so that the page stays between versions. */
function flowPage(segments: UrlSegment[]) {
  if (segments[0]?.path !== 'flows' || segments.length < 2 || segments.length > 3) {
    return null;
  }
  const [, name, version] = segments;
  const posParams: Record<string, UrlSegment> = { name };
  if (version) {
    posParams['version'] = version;
  }
  return { consumed: segments, posParams };
}

export const routes: Routes = [
  // The frame stays while the pages change: it shows the pauses on each.
  {
    path: '',
    component: PauseFrame,
    canActivateChild: [dropItemsChoice],
    children: [
      // Every page loads its code when it is opened; PageLoad says so.
      {
        path: '',
        loadComponent: () => import('./room/control-room').then((m) => m.ControlRoom),
        title: 'Control room',
      },
      {
        path: 'activity',
        loadComponent: () => import('./room/activity-page').then((m) => m.ActivityPage),
        title: 'Activity by repository',
      },
      {
        path: 'first-steps',
        loadComponent: () => import('./room/first-steps').then((m) => m.FirstSteps),
        title: 'First steps',
      },
      {
        path: 'board',
        loadComponent: () => import('./room/board').then((m) => m.Board),
        title: 'Board',
      },
      {
        path: 'workers',
        loadComponent: () => import('./room/workers-page').then((m) => m.WorkersPage),
        title: 'Workers',
      },
      // One route with and without an opened task, so that the component stays.
      {
        matcher: taskPages,
        loadComponent: () => import('./tasks/tasks-page').then((m) => m.TasksPage),
        title: 'Tasks',
      },
      {
        path: 'intake',
        loadComponent: () => import('./intake/intake-page').then((m) => m.IntakePage),
        title: 'Intake',
      },
      {
        path: 'items',
        loadComponent: () => import('./items/items-page').then((m) => m.ItemsPage),
        title: 'Items',
      },
      {
        path: 'releases',
        loadComponent: () => import('./releases/releases-page').then((m) => m.ReleasesPage),
        title: 'Releases',
      },
      {
        path: 'releases/all',
        loadComponent: () =>
          import('./releases/all-releases-page').then((m) => m.AllReleasesPage),
        title: 'All releases',
      },
      {
        path: 'flows',
        loadComponent: () => import('./flows/flows-page').then((m) => m.FlowsPage),
        title: 'Flows',
      },
      {
        matcher: flowPage,
        loadComponent: () => import('./flows/flow-page').then((m) => m.FlowPage),
        title: 'Flows',
      },
      {
        path: 'dashboard',
        loadComponent: () => import('./dashboard/dashboard-page').then((m) => m.DashboardPage),
        title: 'Dashboard',
      },
      {
        path: 'dashboard/setting-figures',
        loadComponent: () =>
          import('./dashboard/setting-figures-page').then((m) => m.SettingFiguresPage),
        title: 'Compare figures',
      },
      // One route for every page of the settings, so that the component stays when the page changes.
      {
        matcher: settingsPages,
        loadComponent: () => import('./settings/settings-page').then((m) => m.SettingsPage),
        title: 'Settings',
        // Within the settings the page stays, and its dialogs see to what is typed.
        canDeactivate: [
          (page: SettingsPage, _: unknown, __: unknown, next: RouterStateSnapshot) =>
            /^\/settings\b/.test(next.url) || page.mayLeave(),
        ],
      },
      {
        path: 'items/:owner/:name/:number',
        // No title here: the page names its item (PageTitle).
        loadComponent: () => import('./item/item').then((m) => m.ItemPage),
      },
    ],
  },
  { path: '**', redirectTo: '' },
];
