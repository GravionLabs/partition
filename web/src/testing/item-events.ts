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
