/**
 * What the board shows, decided from the state alone: its columns, the state of each card, their
 * order, the numbers of a header and the line of a card (docs/web-app-control-room.md, "The board").
 */
import type { ReadFlows, ReadItem, ReadState } from '../data/read';
import { flowVersion } from '../data/flow-version';
import { number } from './format';
import { handover } from './reason';
import { trainWords } from './train-words';
import { byPriority, isOpen, itemRow, itemWaits, needsPerson, type Row } from './view';
import { waitReason } from './wait-reason';

export type WorkState = 'running' | 'needs_you' | 'paused' | 'waiting';

/**
 * The tag of what a session works on now, on every page (docs/STYLEGUIDE.md, "Work"). Its icon is
 * the one sign of that: a turning circle, which stands still with reduced motion.
 */
export const runningTag = { severity: 'info', icon: 'pi pi-spinner pi-spin', value: 'Running' } as const;

/** The tag of each state of a card, of the table "Work" in docs/STYLEGUIDE.md. */
export const workTags = {
  running: runningTag,
  needs_you: { severity: 'warn', icon: 'pi pi-user', value: 'Needs you' },
  paused: { severity: 'warn', icon: 'pi pi-pause', value: 'Paused' },
  waiting: { severity: 'secondary', icon: 'pi pi-clock', value: 'Waiting' },
} as const;

export interface Card {
  row: Row;
  state: WorkState;
  /** What stands before the time of the row. */
  since: 'Started' | 'Queued' | 'Handed over';
}

export interface Cell {
  step: string;
  /** Running first, then those that need a person, then the waiting and paused ones. */
  cards: Card[];
}

export interface Board {
  /** One per step that has an open item. */
  columns: Cell[];
  /** Merged items are done: they are counted and get no card. */
  merged: number;
  /** So are the items whose issue was closed or taken back, and answered reports. */
  inactive: number;
}

/**
 * The order of today, for the steps no answer of GET /v1/flows places: those that
 * are not here follow these, by name. Handover is always last.
 */
const stepOrder = ['new', 'implement', 'review', 'fix', 'repair', 'merge', 'wait'];

function rank(step: string): number {
  if (step === 'handover') {
    return stepOrder.length + 1;
  }
  const at = stepOrder.indexOf(step);
  return at < 0 ? stepOrder.length : at;
}

const byRank = (a: string, b: string) => rank(a) - rank(b) || a.localeCompare(b);

/**
 * The given steps in the order of the flows the items on the board follow, those
 * of kind `person` last. Several flows are merged: a step the earlier ones do not
 * name comes after the step before it in its own flow, before the first step they
 * share if there is none, and at the end if they share none. A step none of them names
 * comes before those for a person. Without the answer it is the order of today.
 */
export function stepsInOrder(
  steps: string[],
  flows: ReadFlows | null,
  used: ReadItem['flow'][],
): string[] {
  if (!flows) {
    return [...steps].sort(byRank);
  }
  // By name and then the latest version first, so the order does not follow the items.
  const followed = [...new Map(used.map((f) => [`${f.name}@${f.version}`, f])).values()].sort(
    (a, b) => a.name.localeCompare(b.name) || b.version - a.version,
  );
  const order: string[] = [];
  const person = new Set<string>();
  for (const wanted of followed) {
    const followedSteps = flowVersion(flows, wanted)?.steps ?? [];
    // New steps stand before the first shared one, and at the end without one.
    const shared = followedSteps.find((step) => order.includes(step.name));
    let at = (shared ? order.indexOf(shared.name) : order.length) - 1;
    for (const step of followedSteps) {
      if (step.kind === 'person') {
        person.add(step.name);
      }
      const found = order.indexOf(step.name);
      if (found < 0) {
        order.splice(++at, 0, step.name);
      } else {
        at = Math.max(at, found);
      }
    }
  }
  // Handover waits for a person, also where no flow says so.
  if (!order.includes('handover')) {
    person.add('handover');
  }
  const group = (step: string) => (person.has(step) ? 2 : order.includes(step) ? 0 : 1);
  // What no flow names has no place of its own and follows those of its group that have one.
  const place = (step: string) => (order.includes(step) ? order.indexOf(step) : order.length);
  return [...steps].sort((a, b) => group(a) - group(b) || place(a) - place(b) || byRank(a, b));
}

/** The entries of each item, the oldest first. */
function byItem<T extends { repo: string; number: number; since: string }>(list: T[]) {
  const found = new Map<string, T[]>();
  for (const e of [...list].sort((a, b) => Date.parse(a.since) - Date.parse(b.since))) {
    const key = `${e.repo}#${e.number}`;
    found.set(key, [...(found.get(key) ?? []), e]);
  }
  return found;
}

/** The cards with the oldest time first. Those without one follow in their order. */
function oldestFirst(cards: Card[]): Card[] {
  const at = ({ row }: Card) => (row.since ? Date.parse(row.since) : Number.MAX_VALUE);
  return cards.sort((a, b) => at(a) - at(b));
}

/** Running by start, handed over by since when, the others by priority and then the longest wait. */
function inOrder(cards: Card[]): Card[] {
  const of = (...states: WorkState[]) => oldestFirst(cards.filter((c) => states.includes(c.state)));
  const others = new Map(of('waiting', 'paused').map((c) => [c.row, c]));
  return [
    ...of('running'),
    ...of('needs_you'),
    ...byPriority([...others.keys()]).map((row) => others.get(row)!),
  ];
}

type Lease = ReadState['leases'][number];
type Job = ReadState['waiting_jobs'][number];

/** The card of an open item, from the sessions that hold a lease on it and its first job. */
function card(item: ReadItem, leases: Lease[] | undefined, job: Job | undefined): Card {
  const train = item.train?.state ? item.train : undefined;
  const atWork = !!train && train.state !== 'waiting';
  const state: WorkState =
    leases || atWork
      ? 'running'
      : needsPerson(item)
        ? 'needs_you'
        : job?.reason === 'paused'
          ? 'paused'
          : 'waiting';
  const of = (line: string, since?: string, label: Card['since'] = 'Queued'): Card => ({
    row: {
      ...itemRow(item, item, `${item.repo}#${item.number}`, line, since),
      user: item.user,
    },
    state,
    since: label,
  });
  if (leases) {
    const sessions = leases.map((l) => `${l.role} on ${l.worker}`).join(', ');
    return of(sessions, leases[0].since, 'Started');
  }
  if (state === 'needs_you') {
    const { line } = handover(item.handover_code, item.handover_reason);
    const card = of(line, item.handover_since, 'Handed over');
    return { ...card, row: { ...card.row, handedOver: item } };
  }
  // A red base holds a merge back, whatever train the item waits for.
  if (train && (atWork || !item.waits_for_red_base)) {
    // A train at work has no start the state knows.
    return of(trainWords(train), atWork ? undefined : job?.since);
  }
  return job ? of(waitReason(job), job.since) : of(itemWaits(item));
}

/**
 * The columns of the board, one per step that occurs, in the order of the flows
 * (stepsInOrder); `repo` narrows them.
 */
export function board(state: ReadState, repo: string, flows: ReadFlows | null = null): Board {
  const columns = new Map<string, Card[]>();
  const leases = byItem(state.leases);
  const jobs = byItem(state.waiting_jobs);
  let merged = 0;
  let inactive = 0;
  const used: ReadItem['flow'][] = [];
  const items = state.items
    .filter((i) => !repo || i.repo === repo)
    .sort((a, b) => a.repo.localeCompare(b.repo) || a.number - b.number);
  for (const i of items) {
    if (i.step === 'merged') {
      merged++;
      continue;
    }
    if (!isOpen(i)) {
      if (i.inactive !== 'replay_run') inactive++;
      continue;
    }
    const key = `${i.repo}#${i.number}`;
    used.push(i.flow);
    columns.set(i.step, [
      ...(columns.get(i.step) ?? []),
      card(i, leases.get(key), jobs.get(key)?.[0]),
    ]);
  }
  return {
    columns: stepsInOrder([...columns.keys()], flows, used).map((step) => ({
      step,
      cards: inOrder(columns.get(step)!),
    })),
    merged,
    inactive,
  };
}

/** The numbers of a header, each that is not 0; a paused card waits. */
export function countWords(cards: Card[]): string {
  const count = (...states: WorkState[]) => cards.filter((c) => states.includes(c.state)).length;
  const needs = count('needs_you');
  return [
    [count('running'), 'running'],
    [needs, needs === 1 ? 'needs you' : 'need you'],
    [count('waiting', 'paused'), 'waiting'],
  ]
    .filter(([n]) => n)
    .map(([n, words]) => `${number(n as number)} ${words}`)
    .join(', ');
}

/** What the board is grouped by; "" for no grouping. */
export type Grouping = '' | 'repo' | 'user';

/** The lane of a repository or a user. */
export interface Lane {
  name: string;
  count: number;
  /** One per column, in their order; without a card where the group has none. */
  cells: Cell[];
}

/** One lane per group, by name; none without a grouping. */
export function lanes(columns: Cell[], by: Grouping): Lane[] {
  if (!by) {
    return [];
  }
  const of = ({ row }: Card) => (by === 'repo' ? row.repo : (row.user ?? ''));
  const names = new Set(columns.flatMap((c) => c.cards.map(of)));
  return [...names].sort().map((name) => {
    const cells = columns.map(({ step, cards }) => ({
      step,
      cards: cards.filter((c) => of(c) === name),
    }));
    return { name, cells, count: cells.reduce((sum, c) => sum + c.cards.length, 0) };
  });
}
