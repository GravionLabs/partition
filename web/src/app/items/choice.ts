import { inject } from '@angular/core';
import { type CanActivateChildFn, type ParamMap, Router } from '@angular/router';

/**
 * What a person chose on `/items`, as its address holds it. The repository is not part of it: it is
 * the filter of every page (`repo`). Without imports of the page, so that the routes can read it
 * before the code of the page is loaded.
 */
export interface Choice {
  /** The search. */
  q: string;
  step: string;
  user: string;
  priority: '' | 'high' | 'normal' | 'low';
  mine: boolean;
  /** The sorted column; null for the order of the list. */
  sort: SortField | null;
  order: 1 | -1;
  /** Counted from 1. */
  page: number;
}

export const sortFields = [
  'number',
  'title',
  'repo',
  'user',
  'step',
  'level',
  'sessions',
  'pull',
] as const;
export type SortField = (typeof sortFields)[number];

/** Every address parameter of this page alone: none is carried to another page. */
const own = ['q', 'step', 'user', 'priority', 'mine', 'sort', 'dir', 'page', 'since', 'until', 'outcome', 'day'];

export function readChoice(query: ParamMap): Choice {
  // The own items are a choice among the users.
  const mine = query.get('mine') === '1';
  const priority = query.get('priority');
  const sort = query.get('sort') as SortField;
  const page = Number(query.get('page'));
  return {
    q: query.get('q') ?? '',
    step: query.get('step') ?? '',
    user: mine ? '' : (query.get('user') ?? ''),
    priority: priority === 'high' || priority === 'normal' || priority === 'low' ? priority : '',
    mine,
    sort: sortFields.includes(sort) ? sort : null,
    order: query.get('dir') === 'desc' ? -1 : 1,
    page: Number.isInteger(page) && page > 0 ? page : 1,
  };
}

/** Links keep the address parameters (app.config.ts): those of `/items` are dropped elsewhere. */
export const dropItemsChoice: CanActivateChildFn = (_, state) => {
  if (/^\/items([?#;]|$)/.test(state.url)) {
    return true;
  }
  const url = inject(Router).parseUrl(state.url);
  const found = own.filter((name) => name in url.queryParams);
  if (!found.length) {
    return true;
  }
  url.queryParams = Object.fromEntries(
    Object.entries(url.queryParams).filter(([name]) => !found.includes(name)),
  );
  return url;
};
