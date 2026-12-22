import { Routes } from '@angular/router';
import { Start } from './start';

export const routes: Routes = [
  { path: '', component: Start, title: 'Control room' },
  { path: '**', redirectTo: '' },
];
