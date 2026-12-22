import { Routes } from '@angular/router';
import { Board } from './room/board';
import { ControlRoom } from './room/control-room';
import { WorkersPage } from './room/workers-page';

export const routes: Routes = [
  { path: '', component: ControlRoom, title: 'Control room' },
  { path: 'board', component: Board, title: 'Board' },
  { path: 'workers', component: WorkersPage, title: 'Workers' },
  { path: '**', redirectTo: '' },
];
