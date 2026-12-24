import { findings, recorded, workerSession } from '../../testing/item-events';
import { mergedByPerson, steps, timeline, type Note, type Session } from './timeline';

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

const note = (position: number, type: string, data: Record<string, unknown>) => ({
  ...recorded[0],
  position,
  type,
  data,
});
const step = (position: number, from: string, to: string) =>
  note(position, 'item.step_changed', { from, to });
/** Implemented, reviewed, handed over at the merge and merged by a person. */
const byHand = [
  step(1, 'new', 'implement'),
  step(2, 'implement', 'review'),
  step(3, 'review', 'merge'),
  note(4, 'item.merge_refused', { pull: 57, reason: 'workflow_files' }),
  step(5, 'merge', 'handover'),
  note(6, 'pull_request.merged', { pull: 57 }),
  step(7, 'handover', 'merged'),
];

describe('a merge by a person', () => {
  const texts = (events: typeof byHand) => (timeline(events) as Note[]).map((n) => n.text);

  it('is told apart after a handover, and a refusal is said in plain words', () => {
    expect(mergedByPerson(byHand)?.position).toBe(6);
    expect(texts(byHand)).toContain('A person merged pull request #57.');
    expect(texts(byHand)).toContain(
      'Merge of pull request #57 refused: only a person may merge a change to workflow files',
    );
  });

  it('keeps a code it does not know as it is recorded', () => {
    const events = [note(1, 'item.merge_refused', { pull: 57, reason: 'moon_phase' })];

    expect(texts(events)).toEqual(['Merge of pull request #57 refused: moon_phase']);
  });

  it('is not claimed for a merge of partition, also after a give-back', () => {
    const givenBack = [
      ...byHand.slice(0, 5),
      step(6, 'handover', 'merge'),
      note(7, 'pull_request.merged', { pull: 57 }),
      note(8, 'item.merge_done', { pull: 57 }),
      step(9, 'merge', 'merged'),
    ];

    expect(mergedByPerson(givenBack)).toBeUndefined();
    expect(texts(givenBack)).toContain('GitHub merged pull request #57.');
  });
});

describe('steps', () => {
  const names = (flow: string, current: string) =>
    steps(flow, current, recorded).map((s) => s.name + (s.current ? '*' : s.done ? '+' : ''));

  it('marks the current step on the main path of the flow', () => {
    expect(names('default', 'review')).toEqual(['implement+', 'review*', 'fix', 'merge']);
    expect(names('default', 'merged')).toEqual(['implement+', 'review', 'fix', 'merge']);
  });

  it('fills only what a merged item went through, and says why not', () => {
    expect(steps('default', 'merged', byHand).map((s) => [s.name, s.done, s.skipped])).toEqual([
      ['implement', true, undefined],
      ['review', true, undefined],
      ['fix', false, 'not needed'],
      ['merge', true, undefined],
    ]);
    const before = [step(1, 'new', 'implement'), step(2, 'implement', 'handover')];
    expect(
      steps('default', 'merged', [...before, step(3, 'handover', 'merged')])[3].skipped,
    ).toBe('by a person');
  });

  it('shows the steps an item went through for another flow or step', () => {
    expect(names('other', 'draft')).toEqual(['implement+', 'draft*']);
    expect(names('default', 'repair')).toEqual(['implement+', 'repair*']);
  });
});
