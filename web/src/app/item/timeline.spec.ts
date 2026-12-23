import { findings, recorded, workerSession } from '../../testing/item-events';
import { steps, timeline, type Note, type Session } from './timeline';

const sessions = () =>
  timeline(recorded, findings).filter((e): e is Session => e.kind === 'session');

describe('timeline', () => {
  it('groups the events by session, the newest first, whatever their order', () => {
    const entries = timeline([...recorded].reverse(), findings);

    expect(entries.map((e) => e.id)).toEqual([
      'job-4',
      'event-12',
      'job-3',
      'job-2',
      'job-1',
      'event-2',
      'event-1',
    ]);
  });

  it('gives each session role, worker, duration, result and cost', () => {
    const [fix, review, lost, implement] = sessions();

    expect(implement).toMatchObject({
      role: 'implement',
      worker: 'mac',
      outcome: 'succeeded',
      durationMs: 480_000,
      costUsd: 1.234,
      pull: 57,
      tools: 2,
      lastTool: 'Edit',
      others: [],
    });
    expect(review).toMatchObject({ verdict: 'changes', durationMs: 120_000 });
    expect(review.costUsd).toBeUndefined();
    expect(review.findings).toEqual(findings.reviews[0].findings);
    expect(lost).toMatchObject({ outcome: 'lost', worker: 'server' });
    expect(fix).toMatchObject({ outcome: 'cancelled', others: ['task.started'] });
  });

  it('shows a type it does not know by its name, and leaves bookkeeping out', () => {
    const notes = timeline(recorded).filter((e): e is Note => e.kind === 'note');

    expect(notes.map((n) => n.text)).toEqual([
      'item.something_new',
      'Step new to implement.',
      'Accepted.',
    ]);
  });

  it('knows every event of a session of the worker', () => {
    const entries = timeline(workerSession);

    expect(entries).toHaveLength(1);
    expect(entries[0]).toMatchObject({
      outcome: 'succeeded',
      tools: 1,
      lastTool: 'Bash',
      others: [],
    });
  });

  it('keeps a session without a result running', () => {
    const [running] = timeline(recorded.slice(0, 5)) as Session[];

    expect(running).toMatchObject({ outcome: 'running', tools: 1, lastTool: 'Bash' });
    expect(running.durationMs).toBeUndefined();
  });

  it('says that a merge waits for the end of a pause', () => {
    const [entry] = timeline([
      { ...recorded[0], position: 1, type: 'item.merge_held', data: { pull: 57 } },
    ]) as Note[];

    expect(entry.text).toBe('Merge of pull request #57 waits for the end of the pause.');
  });

  it('says the merge and the handover with its reason', () => {
    const event = { ...recorded[0] };
    const entries = timeline([
      { ...event, position: 1, type: 'item.merge_done', data: { pull: 57 } },
      {
        ...event,
        position: 2,
        type: 'tracker.write',
        data: { kind: 'handover', reason: 'the checks failed' },
      },
    ]) as Note[];

    expect(entries.map((e) => e.text)).toEqual([
      'Handed over to a person: the checks failed',
      'Merged pull request #57.',
    ]);
  });
});

describe('steps', () => {
  const names = (flow: string, current: string) =>
    steps(flow, current, recorded).map((s) => s.name + (s.current ? '*' : s.done ? '+' : ''));

  it('marks the current step on the main path of the flow', () => {
    expect(names('default', 'review')).toEqual(['implement+', 'review*', 'fix', 'merge']);
    expect(names('default', 'merged')).toEqual(['implement+', 'review+', 'fix+', 'merge+']);
  });

  it('shows the steps an item went through for another flow or step', () => {
    expect(names('other', 'draft')).toEqual(['implement+', 'draft*']);
    expect(names('default', 'repair')).toEqual(['implement+', 'repair*']);
  });
});
