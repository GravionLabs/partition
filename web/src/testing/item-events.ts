// The events of one item in the shape GET /v1/item-events answers them. Written
// by hand after the fields of the read side, not recorded from a real run.
import type { ReadEvent, ReadFindings } from '../app/data/read';

const ref = { repo: 'acme/shop', number: 42 };

function at(
  position: number,
  minute: number,
  type: string,
  data: Record<string, unknown>,
  worker?: string,
): ReadEvent {
  return {
    version: 1,
    position,
    time: `2026-12-22T10:${String(minute).padStart(2, '0')}:00Z`,
    type,
    item: ref,
    data,
    ...(worker ? { worker: { user: 'alice', name: worker } } : {}),
  };
}

export const recorded: ReadEvent[] = [
  at(1, 0, 'item.accepted', { number: 42 }),
  at(2, 0, 'item.step_changed', { from: 'new', to: 'implement' }),
  at(3, 1, 'job.leased', { job: 1, lease: 1, worker: 'mac', role: 'implement' }),
  at(4, 1, 'progress', { job: 1, lease: 1, done: 1, total: 2 }, 'mac'),
  at(5, 2, 'step.started', { job: 1, lease: 1, step: { name: 'Bash', n: 1 } }, 'mac'),
  at(6, 3, 'step.started', { job: 1, lease: 1, step: { name: 'Edit', n: 2 } }, 'mac'),
  at(7, 9, 'job.result', {
    job: 1,
    lease: 1,
    outcome: 'succeeded',
    summary: 'Opened the pull request.',
    result: { number: 57 },
    usage: { duration_ms: 480_000, cost_usd: 1.234 },
  }),
  at(8, 10, 'job.leased', { job: 2, lease: 2, worker: 'server', role: 'review' }),
  at(9, 12, 'job.lease_lost', { job: 2, lease: 2 }),
  at(10, 13, 'job.leased', { job: 3, lease: 3, worker: 'mac', role: 'review' }),
  at(11, 15, 'job.result', {
    job: 3,
    lease: 3,
    outcome: 'succeeded',
    summary: 'Reviewed.',
    result: { verdict: 'changes' },
  }),
  at(12, 16, 'item.something_new', {}),
  at(13, 16, 'timer.set', { name: 'checks' }),
  at(14, 17, 'job.leased', { job: 4, lease: 4, worker: 'mac', role: 'fix' }),
  at(15, 18, 'task.started', { job: 4, lease: 4 }, 'mac'),
  at(16, 19, 'job.result', { job: 4, lease: 4, outcome: 'cancelled', summary: '' }),
];

// One session as the worker sends it: recorded from a run of the worker code
// (job "ok" of internal/worker's tests, with a gh that names the quota) and cut
// to the fields the read side passes on. Positions, times and run ids are set
// by hand, as are job.leased and job.result of the dispatcher around it.
const run = '01a2a01a-4218-7b74-a16c-130fc84c9c5e';

function sent(position: number, type: string, data: Record<string, unknown>): ReadEvent {
  return at(position, 1, type, { job: 5, lease: 5, v: 1, run, ...data }, 'mac');
}

export const workerSession: ReadEvent[] = [
  at(1, 0, 'job.leased', { job: 5, lease: 5, worker: 'mac', role: 'implement' }),
  sent(2, 'run.started', { seq: 1, tone: 'neutral', agent: { harness: 'claude', model: '' } }),
  sent(3, 'partition.job', {
    seq: 2,
    tone: 'neutral',
    partition: { job: 'job-5', lease: 'lease-5', item: '42' },
  }),
  sent(4, 'progress', { seq: 3, tone: 'info', done: 1, total: 2 }),
  sent(5, 'partition.quota', { seq: 4, tone: 'neutral', partition: {} }),
  sent(6, 'step.started', { seq: 5, tone: 'info', step: { n: 1, name: 'Bash' } }),
  sent(7, 'partition.quota', { seq: 6, tone: 'neutral', partition: {} }),
  // The run of the session itself, forwarded from AGENT_EVENTS_DIR.
  sent(8, 'run.started', { run: 'inner', seq: 1, tone: 'neutral' }),
  sent(9, 'progress', { seq: 7, tone: 'info', done: 2, total: 2 }),
  sent(10, 'run.finished', { seq: 8, tone: 'success', outcome: 'succeeded' }),
  at(11, 2, 'job.result', { job: 5, lease: 5, outcome: 'succeeded', summary: 'Done.' }),
];

export const findings: ReadFindings = {
  version: 1,
  repo: 'acme/shop',
  number: 42,
  reviews: [
    {
      job: 'job-3',
      time: '2026-12-22T10:15:00Z',
      verdict: 'changes',
      commit: 'a'.repeat(40),
      findings: [{ text: 'The total ignores the <b>discount</b>.', path: 'basket.go', line: 27 }],
    },
  ],
};
