import { Routes } from '@angular/router';
import { ControlRoom } from './room/control-room';

export const routes: Routes = [
  { path: '', component: ControlRoom, title: 'Control room' },
  { path: '**', redirectTo: '' },
];
