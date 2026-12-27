import type { ReadFlows, ReadIdleHolder, ReadItem, ReadState, ReadTask, ReadWaitingJob, ReadWorker } from '../data/read';
import type { PriorityTarget } from '../item/priority';
import { blockerLinks } from './waits-for';

/** A worker not seen for this long is silent, as on the read side. */
export const silentAfter = 2 * 60_000;

export interface Row {
  /** Tracks the row in its list. */
  id: string;
  /** Whose item it is; of a card of the board. */
  user?: string;
  /** Names the item, also when it moves to another list. */
  key: string;
  /** "" for a row of the instance. */
  repo: string;
  /** 0 for what has no number of an issue, as a release or a worker. */
  number: number;
  title: string;
  line: string;
  /** The recorded reason behind the line, shown on demand. */
  detail?: string;
  /** Its job waits because new work is paused. */
  paused?: boolean;
  /** The kind of a row that waits for a person. */
  tag?: string;
  /** The tag of the step, of a row under Running or Waiting. */
  step?: StepTag;
  since?: string;
  /** The place of its waiting job in the order jobs start. */
  place?: number;
  /** The page of the item. */
  route?: string[];
  /** For what has no page in the app: its place on GitHub. */
  href?: string;
  /** Opens the handed-over item in poimen. */
  poimen?: string;
  /** The handed-over item, to give it back from its row. */
  handedOver?: ReadItem;
  /** The failed task of the row, which a person may dismiss. */
  failedTask?: ReadTask;
  /** Absent for a normal one. */
  priority?: 'high' | 'low';
  /** The high issue that raises it. */
  raisedBy?: string;
  /** Of an issue that waits for a blocker: its priority is set in its row. */
  change?: PriorityTarget;
  /** The open blockers, each as owner/repo#n, shown below the row with their links. */
  blockers?: string[];
}

/** The tag of a step, of the table of states in docs/STYLEGUIDE.md; its color is `secondary`. */
export interface StepTag {
  value: string;
  icon: string;
}

const stepIcons: Record<string, string> = {
  new: 'pi pi-plus-circle',
  implement: 'pi pi-code',
  checks: 'pi pi-list-check',
  review: 'pi pi-eye',
  fix: 'pi pi-wrench',
  repair: 'pi pi-hammer',
  merge: 'pi pi-code-branch',
  handover: 'pi pi-user',
};

const otherStepIcon = 'pi pi-circle';

/** The tag of a step, or of the role of a session or job whose item the state does not have. */
function stepTag(step: string): StepTag {
  return {
    value: step.charAt(0).toUpperCase() + step.slice(1),
    icon: Object.hasOwn(stepIcons, step) ? stepIcons[step] : otherStepIcon,
  };
}

/** Of a blocked issue that is no item: it is in no step. */
const notStarted: StepTag = { value: 'Not started', icon: otherStepIcon };

export interface Room {
  running: Row[];
  waiting: Row[];
}

/** Why a job waits, for the codes of the read side; another code is shown as it is. */
export function waitReason(
  job: Pick<ReadWaitingJob, 'reason' | 'needs' | 'repairs_red_base'>,
): string {
  const reason = codeReason(job);
  return job.repairs_red_base ? `Ahead, as it repairs a red base. ${reason}` : reason;
}

function codeReason(job: Pick<ReadWaitingJob, 'reason' | 'needs'>): string {
  const tags = job.needs?.length ? job.needs.join(', ') : '';
  switch (job.reason) {
    case 'paused':
      return 'New work is paused.';
    case 'daily_cost_limit':
      return 'The cost of the day has reached its limit.';
    case 'user_disabled':
      return 'Its user is switched off.';
    case 'not_granted':
      return 'The repository is not granted to its user.';
    case 'open_items_limit':
      return 'Its repository has as many items in work as its limit.';
    case 'no_worker':
      return 'No worker may work in this repository.';
    case 'no_worker_seen':
      return 'No worker was seen in the last two minutes.';
    case 'no_worker_with_tags':
      return tags
        ? `No worker that was seen has every tag it needs: ${tags}.`
        : 'No worker that was seen has the tags it needs.';
    case 'no_free_slot':
      return 'No suitable worker has a free slot.';
    case 'accounts_at_limit':
      return 'The accounts of every suitable worker are at their limit.';
    case 'slot_limit':
      return 'A suitable worker is held back by the limit of its slots.';
    case 'queued':
      return 'It is queued: just added, or behind another job of its item.';
    default:
      return job.reason || 'No reason is known.';
  }
}

/** What marks the row of a job that waits because new work is paused. */
const pausedMark = (job: Pick<ReadWaitingJob, 'reason'>) =>
  job.reason === 'paused' ? { paused: true } : {};

/**
 * Whether the item waits for a person: handed over, and neither inactive nor released again
 * and waiting only for blockers.
 */
export function needsPerson(item: ReadItem): boolean {
  return item.step === 'handover' && !item.inactive && !item.waits_for_blockers;
}

/** The repositories the state names, and the selected one. */
export function repositories(state: ReadState, selected: string): string[] {
  const all = [
    ...state.items,
    ...state.waiting_jobs,
    ...state.leases,
    ...(state.blocked_issues ?? []),
    ...(state.releases ?? []).filter((r) => r.open && r.needs_person),
    ...(state.tasks ?? []).filter((t) => t.step === 'failed'),
    ...(state.red_bases ?? []),
    ...(state.unreadable_repos ?? []),
  ].map((entry) => entry.repo);
  return [...new Set([...all, ...(state.unread_repos ?? []), selected])].filter(Boolean).sort();
}

export const issue = (repo: string, number: number) =>
  `https://github.com/${repo}/issues/${number}`;

/** The route of the page of an item. */
export const itemPage = (repo: string, number: number) => [
  '/items',
  ...repo.split('/'),
  String(number),
];

/** `owner/name` as poimen accepts it, without what stands for a directory. */
const onGitHub = /^(?!\.\.?\/)[\w.-]+\/(?!\.\.?$)[\w.-]+$/;

/**
 * The link that opens a handed-over item in poimen (GravionLabs/poimen, "Open
 * Item from Link…"); none for another item. poimen refuses other parameters.
 */
export function poimenLink(item: ReadItem): string | undefined {
  if (!needsPerson(item) || !onGitHub.test(item.repo)) {
    return undefined;
  }
  const pull = item.pull ? `&pr=${item.pull}` : '';
  return `poimen://task?repo=${item.repo}&issue=${item.number}${pull}`;
}

/** High before normal before low; within a level the order stays. */
function byPriority(rows: Row[]): Row[] {
  const level = (row: Row) => (row.priority === 'high' ? 0 : row.priority === 'low' ? 2 : 1);
  return rows.sort((a, b) => level(a) - level(b));
}

/** What a row says of the priority of its issue. */
const priorityOf = (e?: { priority?: 'high' | 'low'; raised_by?: string }) => ({
  priority: e?.priority,
  raisedBy: e?.raised_by,
});

/** The row of an item, or of an entry that names one; `item` is that item, if the state has it. */
export function itemRow(
  e: { repo: string; number: number },
  item: ReadItem | undefined,
  id: string,
  line: string,
  since?: string,
  title = item?.title ?? '',
): Row {
  return {
    id,
    key: `${e.repo}#${e.number}`,
    repo: e.repo,
    number: e.number,
    title,
    line,
    since,
    route: itemPage(e.repo, e.number),
    ...priorityOf(item),
  };
}

const holderReasons: Record<ReadIdleHolder['reason'], string> = {
  handed_over: 'Handed over',
  not_released: 'Not released',
  merged_open: 'Merged but still open',
};

/**
 * What holds up released issues of an idle instance, in the order of the state. `repo` narrows
 * them, "" is every repository.
 */
export function idleRows(state: ReadState, repo: string): Row[] {
  const items = new Map(state.items.map((i) => [`${i.repo}#${i.number}`, i]));
  return (state.idle?.holders ?? [])
    .filter((h) => !repo || h.repo === repo)
    .map((h) => {
      const item = items.get(`${h.repo}#${h.number}`);
      const holds =
        h.holds === 0 ? '' : ` · holds up ${h.holds} ${h.holds === 1 ? 'issue' : 'issues'}`;
      return {
        ...itemRow(h, item, `idle-${h.repo}#${h.number}`, holderReasons[h.reason] + holds, undefined, h.title),
        ...(item ? {} : { route: undefined, href: issue(h.repo, h.number) }),
      };
    });
}

/**
 * The running and waiting lists of the control room; what waits for a person is
 * needsYou (needs.ts). `repo` narrows them, "" is every repository.
 */
export function room(state: ReadState, repo: string): Room {
  const items = new Map(state.items.map((i) => [`${i.repo}#${i.number}`, i]));
  const shown = (e: { repo: string }) => !repo || e.repo === repo;
  const row = (
    e: { repo: string; number: number },
    id: string,
    step: StepTag,
    line: string,
    since?: string,
    title?: string,
  ): Row => ({
    ...itemRow(e, items.get(`${e.repo}#${e.number}`), id, line, since, title),
    step,
  });
  /** The tag of a session or job, and its role where the tag does not say it. */
  const roleOf = (e: { repo: string; number: number; role: string }) => {
    const step = items.get(`${e.repo}#${e.number}`)?.step ?? e.role;
    return { tag: stepTag(step), role: e.role === step ? '' : e.role };
  };
  // The oldest first: what is new is added at the end of its list.
  const bySince = <T extends { since: string }>(list: T[]) =>
    [...list].sort((a, b) => Date.parse(a.since) - Date.parse(b.since));

  const jobs = bySince(state.waiting_jobs.filter(shown));
  const jobRow = (j: ReadWaitingJob): Row => {
    const { tag, role } = roleOf(j);
    return {
      ...row(j, j.job, tag, role ? `${role}: ${waitReason(j)}` : waitReason(j), j.since),
      place: j.place,
      ...pausedMark(j),
    };
  };
  // The jobs with a place, in the order they start in; the places of several
  // users are alike, and then the oldest is first.
  const placed = jobs.filter((j) => j.place).sort((a, b) => a.place! - b.place!);
  const blocked = (state.blocked_issues ?? []).filter(shown);
  // An item with a session, a job or a blocked issue is listed by that.
  const listed = new Set(
    [...state.leases, ...state.waiting_jobs, ...blocked].map((e) => `${e.repo}#${e.number}`),
  );
  const withoutJob = state.items
    .filter(
      (i) => shown(i) && isOpen(i) && !needsPerson(i) && !listed.has(`${i.repo}#${i.number}`),
    )
    .sort((a, b) => a.repo.localeCompare(b.repo) || a.number - b.number)
    .map((i) => row(i, `item-${i.repo}#${i.number}`, stepTag(i.step), itemWaits(i)));
  // Everything else keeps the order by priority and age.
  const rest = byPriority([
    ...jobs.filter((j) => !j.place).map(jobRow),
    ...withoutJob,
    ...blocked.map((b) => {
      const item = items.get(`${b.repo}#${b.number}`);
      const tag = item ? stepTag(item.step) : notStarted;
      return {
        ...row(b, `blocked-${b.repo}#${b.number}`, tag, '', undefined, b.title),
        blockers: b.blockers,
        ...priorityOf(b),
        change: b,
        // A handed-over one has its page; any other is no item.
        ...(item?.waits_for_blockers ? {} : { route: undefined, href: issue(b.repo, b.number) }),
      };
    }),
  ]);

  return {
    running: bySince(state.leases.filter(shown)).map((l) => {
      const { tag, role } = roleOf(l);
      return row(l, l.lease, tag, role ? `${role} on ${l.worker}` : `on ${l.worker}`, l.since);
    }),
    waiting: [...placed.map(jobRow), ...rest],
  };
}

export interface Column {
  step: string;
  /** The items of which a session holds a lease, the first started first. */
  running: Row[];
  /** Every other open item, high before low, then the longest waiting first. */
  waiting: Row[];
}

export interface Board {
  columns: Column[];
  /** Merged items are done: they are counted and get no card. */
  merged: number;
  /** So are the items whose issue was closed or taken back, and answered reports. */
  inactive: number;
}

/**
 * The order of today, for the steps no answer of GET /v1/flows places: those that
 * are not here follow these, by name. Handover is always last.
 */
const stepOrder = ['new', 'implement', 'checks', 'review', 'fix', 'repair', 'merge'];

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
  for (const { name, version } of followed) {
    const flow = flows.flows.find((f) => f.name === name)?.versions.find((v) => v.version === version);
    const followedSteps = flow?.steps ?? [];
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

/** What an item without a waiting job waits for, by its step. */
const stepWaits: Record<string, string> = {
  new: 'Waits to be started.',
  implement: 'Waits for its next session.',
  checks: 'Waits for the checks.',
  review: 'Waits for its next session.',
  fix: 'Waits for its next session.',
  repair: 'Waits for its next session.',
  merge: 'Waits for the merge.',
  handover: 'Waits for a person.',
};

/** What an item whose merge waits for a red base says. */
export const redBaseWait = (repo: string) => `Waits for the red base of ${repo}.`;

/** Merged items, those whose issue was closed or taken back and answered reports are not open. */
function isOpen(item: ReadItem): boolean {
  return !item.inactive && !['merged', 'closed', 'done'].includes(item.step);
}

/** What an item with neither a session nor a waiting job waits for. */
function itemWaits(item: ReadItem): string {
  if (item.waits_for_blockers) {
    const blockers = blockerLinks(item.repo, item.waits_for_blockers).map((l) => l.text);
    return `Waits for ${blockers.join(', ')}.`;
  }
  if (item.waits_for_red_base) {
    return redBaseWait(item.repo);
  }
  return Object.hasOwn(stepWaits, item.step)
    ? stepWaits[item.step]
    : `Waits in the step ${item.step}.`;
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

/**
 * The cards with the oldest time first. Those without one follow in their order:
 * a card of an item without a job has none.
 */
function oldestFirst(cards: Row[]): Row[] {
  const at = (card: Row) => (card.since ? Date.parse(card.since) : Number.MAX_VALUE);
  return cards.sort((a, b) => at(a) - at(b));
}

/**
 * The columns of the board, one per step that occurs, in the order of the flows
 * (stepsInOrder); `repo` narrows them.
 */
export function board(state: ReadState, repo: string, flows: ReadFlows | null = null): Board {
  const columns = new Map<string, Column>();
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
      // A handover of a replay run is neither closed nor taken back.
      if (i.inactive !== 'replay_run') inactive++;
      continue;
    }
    const key = `${i.repo}#${i.number}`;
    const column = columns.get(i.step) ?? {
      step: i.step,
      running: [],
      waiting: [],
    };
    columns.set(i.step, column);
    used.push(i.flow);
    const card = (line: string, since?: string): Row => ({
      id: key,
      user: i.user,
      key,
      repo: i.repo,
      number: i.number,
      title: i.title ?? '',
      line,
      since,
      route: itemPage(i.repo, i.number),
      ...priorityOf(i),
    });
    const running = leases.get(key);
    if (running) {
      const sessions = running.map((l) => `${l.role} on ${l.worker}`).join(', ');
      column.running.push(card(sessions, running[0].since));
      continue;
    }
    const job = jobs.get(key)?.[0];
    column.waiting.push(
      job ? { ...card(waitReason(job), job.since), ...pausedMark(job) } : card(itemWaits(i)),
    );
  }
  return {
    columns: stepsInOrder([...columns.keys()], flows, used).map((step) => {
      const column = columns.get(step)!;
      return {
        step,
        running: oldestFirst(column.running),
        waiting: byPriority(oldestFirst(column.waiting)),
      };
    }),
    merged,
    inactive,
  };
}

/** What the board is grouped by; "" for the lanes Running and Waiting. */
export type Grouping = '' | 'repo' | 'user';

/** A card of a cell, with what stands before its time. */
export interface Card {
  row: Row;
  since: 'Started' | 'Queued';
}

export interface Cell {
  step: string;
  cards: Card[];
  running: number;
  waiting: number;
}

/** A lane of the board: Running, Waiting, or a repository or a user. */
export interface Lane {
  name: string;
  count: number;
  /** What a lane without a card says; a group always has one. */
  empty: string;
  /** One per column, in their order. */
  cells: Cell[];
}

const cell = (step: string, running: Row[], waiting: Row[]): Cell => ({
  step,
  cards: [
    ...running.map((row): Card => ({ row, since: 'Started' })),
    ...waiting.map((row): Card => ({ row, since: 'Queued' })),
  ],
  running: running.length,
  waiting: waiting.length,
});

const lane = (name: string, empty: string, cells: Cell[]): Lane => ({
  name,
  empty,
  cells,
  count: cells.reduce((sum, c) => sum + c.cards.length, 0),
});

/** The columns as lanes: Running and Waiting, or one per group, by name. */
export function lanes(columns: Column[], by: Grouping): Lane[] {
  if (!by) {
    return [
      lane(
        'Running',
        'Nothing is running.',
        columns.map((c) => cell(c.step, c.running, [])),
      ),
      lane(
        'Waiting',
        'Nothing is waiting.',
        columns.map((c) => cell(c.step, [], c.waiting)),
      ),
    ];
  }
  const of = (row: Row) => (by === 'repo' ? row.repo : (row.user ?? ''));
  const names = new Set(columns.flatMap((c) => [...c.running, ...c.waiting].map(of)));
  return [...names].sort().map((name) =>
    lane(
      name,
      '',
      columns.map((c) =>
        cell(
          c.step,
          c.running.filter((row) => of(row) === name),
          c.waiting.filter((row) => of(row) === name),
        ),
      ),
    ),
  );
}

/** One list per step, the running cards above the waiting ones, for a narrow screen. */
export function stepLists(columns: Column[]): Cell[] {
  return columns.map((c) => cell(c.step, c.running, c.waiting));
}

export function silent(worker: ReadWorker, now: number): boolean {
  return !worker.last_seen || now - Date.parse(worker.last_seen) > silentAfter;
}

/** The one tag of a worker, of the table of states in docs/STYLEGUIDE.md. */
export interface Health {
  severity: 'success' | 'warn' | 'danger';
  icon: string;
  value: 'Live' | 'Silent' | 'At its limit' | 'Other version';
}

/** The first that applies counts: silent, at its limit, other version, live. */
export function health(worker: ReadWorker, now: number): Health {
  if (silent(worker, now)) {
    return {
      severity: 'danger',
      icon: 'pi pi-exclamation-triangle',
      value: 'Silent',
    };
  }
  if (worker.accounts_at_limit.length) {
    return { severity: 'warn', icon: 'pi pi-gauge', value: 'At its limit' };
  }
  return worker.version_differs
    ? { severity: 'warn', icon: 'pi pi-sync', value: 'Other version' }
    : { severity: 'success', icon: 'pi pi-circle-fill', value: 'Live' };
}
