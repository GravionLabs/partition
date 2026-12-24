import type { ReadItem, ReadState, ReadWaitingJob, ReadWorker } from '../data/read';
import { plainReason } from './reason';

/** A worker not seen for this long is silent, as on the read side. */
export const silentAfter = 2 * 60_000;

export interface Row {
  /** Tracks the row in its list. */
  id: string;
  /** Names the item, also when it moves to another list. */
  key: string;
  repo: string;
  number: number;
  title: string;
  line: string;
  since?: string;
  /** The page of the item. */
  route?: string[];
  /** For what is no item yet: the issue on GitHub. */
  href?: string;
  /** Opens the handed-over item in poimen. */
  poimen?: string;
}

export interface Room {
  needs: Row[];
  running: Row[];
  waiting: Row[];
}

/** Why a job waits, for the codes of the read side; another code is shown as it is. */
export function waitReason(job: Pick<ReadWaitingJob, 'reason' | 'needs'>): string {
  const tags = job.needs?.length ? job.needs.join(', ') : '';
  switch (job.reason) {
    case 'paused':
      return 'New work is paused.';
    case 'daily_cost_limit':
      return 'The cost of the day has reached its limit.';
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

/** The repositories the state names, and the selected one. */
export function repositories(state: ReadState, selected: string): string[] {
  const all = [
    ...state.items,
    ...state.waiting_jobs,
    ...state.leases,
    ...(state.blocked_issues ?? []),
  ].map((entry) => entry.repo);
  return [...new Set([...all, ...(state.unread_repos ?? []), selected])].filter(Boolean).sort();
}

export const issue = (repo: string, number: number) => `https://github.com/${repo}/issues/${number}`;

/** `owner/name` as poimen accepts it, without what stands for a directory. */
const onGitHub = /^(?!\.\.?\/)[\w.-]+\/(?!\.\.?$)[\w.-]+$/;

/**
 * The link that opens a handed-over item in poimen (GravionLabs/poimen, "Open
 * Item from Link…"); none for another item. poimen refuses other parameters.
 */
export function poimenLink(item: ReadItem): string | undefined {
  if (item.step !== 'handover' || item.inactive || !onGitHub.test(item.repo)) {
    return undefined;
  }
  const pull = item.pull ? `&pr=${item.pull}` : '';
  return `poimen://task?repo=${item.repo}&issue=${item.number}${pull}`;
}

/** The lists of the control room; `repo` narrows them, "" is every repository. */
export function room(state: ReadState, repo: string): Room {
  const titles = new Map(state.items.map((i) => [`${i.repo}#${i.number}`, i.title ?? '']));
  const shown = (e: { repo: string }) => !repo || e.repo === repo;
  const row = (
    e: { repo: string; number: number },
    id: string,
    line: string,
    since?: string,
    title = titles.get(`${e.repo}#${e.number}`) ?? '',
  ): Row => ({
    id,
    key: `${e.repo}#${e.number}`,
    repo: e.repo,
    number: e.number,
    title,
    line,
    since,
    route: ['/items', ...e.repo.split('/'), String(e.number)],
  });
  // The oldest first: what is new is added at the end of its list.
  const bySince = <T extends { since: string }>(list: T[]) =>
    [...list].sort((a, b) => Date.parse(a.since) - Date.parse(b.since));

  return {
    needs: state.items
      .filter((i) => i.step === 'handover' && !i.inactive && shown(i))
      .map((i) => ({
        ...row(i, `${i.repo}#${i.number}`, plainReason(i.handover_reason || 'No reason was recorded.')),
        poimen: poimenLink(i),
      })),
    running: bySince(state.leases.filter(shown)).map((l) =>
      row(l, l.lease, `${l.role} on ${l.worker}`, l.since),
    ),
    waiting: [
      ...bySince(state.waiting_jobs.filter(shown)).map((j) =>
        row(j, j.job, `${j.role}: ${waitReason(j)}`, j.since),
      ),
      ...(state.blocked_issues ?? [])
        .filter(shown)
        .map((b) => ({
          ...row(
            b,
            `blocked-${b.repo}#${b.number}`,
            `Blocked by ${b.blockers.join(', ')}.`,
            undefined,
            b.title,
          ),
          route: undefined,
          href: issue(b.repo, b.number),
        })),
    ],
  };
}

export interface Column {
  step: string;
  cards: Row[];
}

export interface Board {
  columns: Column[];
  /** Merged items are done: they are counted and get no card. */
  merged: number;
  /** So are the items whose issue was closed or taken back. */
  inactive: number;
}

/**
 * The steps of the flows in their order; the read side does not carry it. A step
 * that is not here follows them, by name. Handover is always last.
 */
const stepOrder = ['new', 'implement', 'checks', 'review', 'fix', 'repair', 'merge'];

function rank(step: string): number {
  if (step === 'handover') {
    return stepOrder.length + 1;
  }
  const at = stepOrder.indexOf(step);
  return at < 0 ? stepOrder.length : at;
}

/** The columns of the board, one per step that occurs; `repo` narrows them. */
export function board(state: ReadState, repo: string): Board {
  const columns = new Map<string, Row[]>();
  let merged = 0;
  let inactive = 0;
  const items = state.items
    .filter((i) => !repo || i.repo === repo)
    .sort((a, b) => a.repo.localeCompare(b.repo) || a.number - b.number);
  for (const i of items) {
    if (i.step === 'merged') {
      merged++;
      continue;
    }
    if (i.inactive || i.step === 'closed') {
      inactive++;
      continue;
    }
    const key = `${i.repo}#${i.number}`;
    const cards = columns.get(i.step) ?? [];
    columns.set(i.step, cards);
    cards.push({
      id: key,
      key,
      repo: i.repo,
      number: i.number,
      title: i.title ?? '',
      line: '',
      href: issue(i.repo, i.number),
    });
  }
  return {
    columns: [...columns]
      .map(([step, cards]) => ({ step, cards }))
      .sort((a, b) => rank(a.step) - rank(b.step) || a.step.localeCompare(b.step)),
    merged,
    inactive,
  };
}

export function silent(worker: ReadWorker, now: number): boolean {
  return !worker.last_seen || now - Date.parse(worker.last_seen) > silentAfter;
}
