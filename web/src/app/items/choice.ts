import { inject } from '@angular/core';
import { type CanActivateChildFn, type ParamMap, Router } from '@angular/router';
import { choiceParams, isFlowPage } from '../flows/choice';

/** The columns filtered by a condition; the others offer their values as a list. */
export const conditionFields = [
  'title',
  'number',
  'sessions',
  'pull',
  'started',
  'finished',
  'wait',
  'worked',
  'later',
  'rounds',
  'cost',
] as const;
export type ConditionField = (typeof conditionFields)[number];

/**
 * What a person chose on `/items`, as its address holds it. The repository is not part of it: it is
 * the filter of every page (`repo`). Without imports of the page, so that the routes can read it
 * before the code of the page is loaded.
 */
export interface Choice {
  /** The search. */
  q: string;
  /** The conditions of the columns, as filters.ts reads them; empty without one. */
  conditions: Record<ConditionField, string>;
  step: string;
  user: string;
  priority: '' | 'high' | 'normal' | 'low';
  mine: boolean;
  /** The sorted column; null for the order of the list. */
  sort: SortField | null;
  order: 1 | -1;
  /** Counted from 1: the page of 50 rows an old address names; the grid scrolls to it. */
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
  'started',
  'finished',
  'wait',
  'worked',
  'later',
  'rounds',
  'cost',
] as const;
export type SortField = (typeof sortFields)[number];

/** Every address parameter of this page alone: none is carried to another page. */
const own = [
  'q',
  ...conditionFields,
  'step',
  'user',
  'priority',
  'mine',
  'sort',
  'dir',
  'page',
  'since',
  'until',
  'outcome',
  'day',
];

export function readChoice(query: ParamMap): Choice {
  // The own items are a choice among the users.
  const mine = query.get('mine') === '1';
  const priority = query.get('priority');
  const sort = query.get('sort') as SortField;
  const page = Number(query.get('page'));
  return {
    q: query.get('q') ?? '',
    conditions: Object.fromEntries(
      conditionFields.map((field) => [field, query.get(field) ?? '']),
    ) as Record<ConditionField, string>,
    step: query.get('step') ?? '',
    user: mine ? '' : (query.get('user') ?? ''),
    priority: priority === 'high' || priority === 'normal' || priority === 'low' ? priority : '',
    mine,
    sort: sortFields.includes(sort) ? sort : null,
    order: query.get('dir') === 'desc' ? -1 : 1,
    page: Number.isInteger(page) && page > 0 ? page : 1,
  };
}

/** Names of `/items` that the table of all releases uses for its own outcome and order. */
const releaseTable = ['outcome', 'sort', 'dir'];

/**
 * Links keep the address parameters (app.config.ts): those of `/items` are dropped elsewhere, and
 * the choice on the page of a flow when it is left. `step` is one of both: it stays on the page of a
 * flow, unless it comes from `/items`. The table of all releases keeps its outcome and order,
 * unless they come from `/items`, and takes none to it. Back and forward take an address as it was.
 */
export const dropItemsChoice: CanActivateChildFn = (_, state) => {
  const router = inject(Router);
  if (router.currentNavigation()?.trigger === 'popstate') {
    return true;
  }
  const items = /^\/items([?#;]|$)/;
  const url = router.parseUrl(state.url);
  let dropped: string[];
  const releases = /^\/releases\/all([?#;]|$)/;
  if (items.test(state.url)) {
    dropped = isFlowPage(router.url)
      ? choiceParams
      : releases.test(router.url)
        ? releaseTable
        : [];
  } else if (releases.test(state.url)) {
    const fromItems = items.test(router.url);
    dropped = [...own, ...choiceParams].filter(
      (name) => fromItems || !releaseTable.includes(name),
    );
  } else if (isFlowPage(state.url)) {
    dropped = items.test(router.url)
      ? [...own, ...choiceParams]
      : own.filter((name) => !choiceParams.includes(name));
  } else {
    dropped = [...own, ...choiceParams];
  }
  const found = dropped.filter((name) => name in url.queryParams);
  if (!found.length) {
    return true;
  }
  url.queryParams = Object.fromEntries(
    Object.entries(url.queryParams).filter(([name]) => !found.includes(name)),
  );
  return url;
};
