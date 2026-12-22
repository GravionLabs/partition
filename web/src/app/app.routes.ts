import { Routes } from '@angular/router';
import { ItemPage } from './item/item';
import { ControlRoom } from './room/control-room';

export const routes: Routes = [
  { path: '', component: ControlRoom, title: 'Control room' },
  { path: 'items/:owner/:name/:number', component: ItemPage, title: 'Item' },
  { path: '**', redirectTo: '' },
];
