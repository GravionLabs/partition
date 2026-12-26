import type { ReadEvent, ReadState } from './read';

export interface Applied {
  state: ReadState;
  /** The event says less than changed, or concerns something the state does not know. */
  reread: boolean;
}

/** Events that change nothing the state shows, or only what the next read brings. */
const quiet =
  /^(item\.(claimed|claim_refused|claim_released|pull_read.*|merge_.*|conflict_session|repair_session)|timer\..*|tracker\..*|pull_request\..*|checks\.completed|job\.result_refused)$/;

/** The job id of the state for the number an event of the dispatcher carries. */
const jobId = (value: unknown) => `job-${String(value)}`;

export function applyEvent(state: ReadState, event: ReadEvent): Applied {
  const unknown = { state, reread: true };
  const ref = event.item;
  const isItem = (i: { repo: string; number: number }) =>
    i.repo === ref?.repo && i.number === ref.number;
  const item = state.items.find(isItem);
  if (ref && !item) {
    return unknown;
  }
  // A session reports: its progress is no part of the state.
  if (event.worker) {
    const { user, name } = event.worker;
    return { state, reread: !state.workers.some((w) => w.user === user && w.name === name) };
  }

  const data = event.data;
  const withItem = (change: Partial<NonNullable<typeof item>>): ReadState => ({
    ...state,
    items: state.items.map((i) => (isItem(i) ? { ...i, ...change } : i)),
  });
  const slots = (user: string, name: string, by: number) =>
    state.workers.map((w) =>
      w.user === user && w.name === name
        ? { ...w, used: w.used + by, free: Math.max(w.slots - w.used - by, 0) }
        : w,
    );

  switch (event.type) {
    case 'item.step_changed': {
      const step = data['to'];
      if (!item || typeof step !== 'string') {
        return unknown;
      }
      // The reason, its code and the time of a handover are in the state only.
      return {
        state: withItem({
          step,
          handover_reason: undefined,
          handover_code: undefined,
          handover_since: undefined,
          waits_for_blockers: undefined,
        }),
        reread: step === 'handover',
      };
    }
    case 'job.leased': {
      const job = jobId(data['job']);
      const waiting = state.waiting_jobs.find((j) => j.job === job);
      const worker = data['worker'];
      if (
        !waiting ||
        typeof worker !== 'string' ||
        !state.workers.some((w) => w.user === waiting.user && w.name === worker)
      ) {
        return unknown;
      }
      const { repo, number, user, role } = waiting;
      const lease = `lease-${String(data['lease'])}`;
      const expires = String(data['expires_at']);
      return {
        state: {
          ...state,
          workers: slots(user, worker, 1),
          waiting_jobs: state.waiting_jobs.filter((j) => j.job !== job),
          leases: [
            ...state.leases,
            {
              job,
              lease,
              repo,
              number,
              user,
              worker,
              role,
              since: event.time,
              expires_at: expires,
            },
          ],
        },
        reread: false,
      };
    }
    case 'job.lease_lost':
    case 'job.dropped':
    case 'job.result': {
      const job = jobId(data['job']);
      const lease = state.leases.find((l) => l.job === job);
      // What follows the end of a job is in the next state.
      return {
        state: {
          ...state,
          workers: lease ? slots(lease.user, lease.worker, -1) : state.workers,
          waiting_jobs: state.waiting_jobs.filter((j) => j.job !== job),
          leases: state.leases.filter((l) => l.job !== job),
        },
        reread: true,
      };
    }
    default: {
      const pull = data['pull'];
      if (!quiet.test(event.type)) {
        return unknown;
      }
      return {
        state: item && typeof pull === 'number' ? withItem({ pull }) : state,
        reread: false,
      };
    }
  }
}
