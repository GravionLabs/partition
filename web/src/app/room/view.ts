import type { ReadState, ReadWaitingJob, ReadWorker } from '../data/read';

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

const issue = (repo: string, number: number) => `https://github.com/${repo}/issues/${number}`;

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
      .filter((i) => i.step === 'handover' && shown(i))
      .map((i) =>
        row(i, `${i.repo}#${i.number}`, i.handover_reason || 'No reason was recorded.'),
      ),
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

export function silent(worker: ReadWorker, now: number): boolean {
  return !worker.last_seen || now - Date.parse(worker.last_seen) > silentAfter;
}
