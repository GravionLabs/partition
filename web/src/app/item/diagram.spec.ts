import { event } from '../../testing/dispatcher';
import { defaultFlow } from '../../testing/flows';
import type { ReadEvent } from '../data/read';
import { diagram } from './diagram';

let position = 0;
const next = (type: string, data: Record<string, unknown>, worker?: string): ReadEvent => ({
  ...event(++position, type, data),
  ...(worker ? { worker: { user: 'alice', name: worker } } : {}),
});
const step = (from: string, to: string) => next('item.step_changed', { from, to });
const way = (...steps: string[]) => steps.slice(1).map((to, i) => step(steps[i], to));
const session = (job: number, role: string, outcome?: string) => [
  next('job.leased', { job, role, worker: 'mac' }),
  ...(outcome
    ? [
        next(outcome === 'lost' ? 'job.lease_lost' : 'job.result', {
          job,
          ...(outcome === 'lost' ? {} : { outcome }),
        }),
      ]
    : []),
];

const draw = (current: string, events: ReadEvent[], all = false) =>
  diagram(defaultFlow, current, events, all)!;
const names = (current: string, events: ReadEvent[], all = false) =>
  draw(current, events, all).nodes.map((n) => n.id);
const ways = (current: string, events: ReadEvent[], all = false) =>
  draw(current, events, all).connections.map((c) => `${c.from}>${c.to}`);
const states = (current: string, events: ReadEvent[]) =>
  Object.fromEntries(draw(current, events).nodes.map((n) => [n.id, n.state]));

const normal = ['new', 'implement', 'review', 'fix', 'checks', 'merge', 'handover', 'merged'];

describe('diagram', () => {
  beforeEach(() => (position = 0));

  it('shows the normal way, and a disturbance only when the item met it', () => {
    const plain = way('new', 'implement', 'review');
    expect(names('review', plain)).toEqual(normal);
    expect(ways('review', plain)).not.toContain('merge>fix');
    expect(ways('review', plain)).not.toContain('review>handover');

    const troubled = way('new', 'implement', 'review', 'fix', 'repair', 'merge');
    expect(names('merge', troubled)).toContain('repair');
    expect(names('merge', troubled)).not.toContain('closed');
    expect(ways('merge', troubled)).toContain('fix>repair');
    expect(ways('merge', troubled)).toContain('repair>merge');
    expect(ways('merge', troubled)).not.toContain('merge>fix');

    // A transition from every step is drawn from the one the item left.
    const handed = way('new', 'implement', 'review', 'handover');
    expect(ways('handover', handed)).toContain('review>handover');
    expect(ways('handover', handed)).not.toContain('fix>handover');
  });

  it('shows every step and way with all, those from every step too', () => {
    const past = way('new', 'implement');
    expect(names('implement', past, true)).toEqual(defaultFlow.steps.map((s) => s.name));
    const all = ways('implement', past, true);
    for (const t of ['merge>fix', 'fix>repair', 'handover>closed', 'fix>handover', 'new>handover']) {
      expect(all).toContain(t);
    }
    expect(all).toContain('implement>implement');
    expect(all).not.toContain('merged>handover');
    expect(new Set(all).size).toBe(all.length);
  });

  it('says which steps are open, current and done, and which ways were taken', () => {
    const past = way('new', 'implement', 'review', 'fix');
    expect(states('fix', past)).toMatchObject({
      new: 'done',
      implement: 'done',
      review: 'done',
      fix: 'current',
      merge: 'open',
      merged: 'open',
    });
    const taken = draw('fix', past).connections.filter((c) => c.state === 'done');
    expect(taken.map((c) => `${c.from}>${c.to}`).sort()).toEqual([
      'implement>review',
      'new>implement',
      'review>fix',
    ]);
  });

  it('says skipped for what a merged item did not go through and for a step passed by', () => {
    const merged = way('new', 'implement', 'review', 'merge', 'merged');
    expect(states('merged', merged)).toMatchObject({
      merged: 'done',
      fix: 'skipped',
      checks: 'skipped',
      handover: 'skipped',
    });
    // Review is switched off: the item went past it, and may still be merged by a person.
    expect(states('checks', way('new', 'implement', 'checks'))).toMatchObject({
      review: 'skipped',
      checks: 'current',
      merge: 'open',
    });
  });

  it('says failed for a step whose last session or merge did not come through', () => {
    const failed = [
      ...way('new', 'implement'),
      ...session(1, 'implement', 'failed'),
      ...session(2, 'implement', 'lost'),
      step('implement', 'handover'),
    ];
    expect(states('handover', failed)).toMatchObject({ implement: 'failed', handover: 'current' });

    position = 0;
    const retried = [
      ...way('new', 'implement'),
      ...session(1, 'implement', 'failed'),
      ...session(2, 'implement', 'succeeded'),
      step('implement', 'review'),
    ];
    expect(states('review', retried)).toMatchObject({ implement: 'done' });
    // While the item is in the step, it is where it stands.
    position = 0;
    const running = [...way('new', 'implement'), ...session(1, 'implement', 'failed')];
    expect(states('implement', running)).toMatchObject({ implement: 'current' });

    position = 0;
    const refused = [
      ...way('new', 'implement', 'review', 'merge'),
      next('item.merge_refused', { reason: 'workflow_files' }),
      step('merge', 'handover'),
    ];
    expect(states('handover', refused)).toMatchObject({ merge: 'failed' });
    // A person merged it then: the merge of the step stays the failed one.
    const byPerson = [...refused, next('pull_request.merged', {}), step('handover', 'merged')];
    expect(states('merged', byPerson)).toMatchObject({ merge: 'failed', merged: 'done' });
  });

  it('names how often the item was in a step, when more than once', () => {
    const past = way('new', 'implement', 'review', 'fix', 'review', 'fix', 'review');
    const notes = Object.fromEntries(draw('review', past).nodes.map((n) => [n.id, n.note]));
    expect(notes['review']).toBe('3 times');
    expect(notes['fix']).toBe('2 times');
    expect(notes['implement']).toBeUndefined();
  });

  it('draws a further session of a step after a result as the way that stays in it', () => {
    const retried = [...way('new', 'implement'), ...session(1, 'implement', 'failed')];
    retried.push(...session(2, 'implement'));
    expect(ways('implement', retried)).not.toContain('implement>implement');

    position = 0;
    const unreproduced = [...way('new', 'implement'), ...session(1, 'implement', 'succeeded')];
    unreproduced.push(...session(2, 'implement'));
    expect(ways('implement', unreproduced)).toContain('implement>implement');
  });

  it('starts anew after a merge that was taken back', () => {
    const past = [
      ...way('new', 'implement', 'review', 'fix', 'review', 'merge', 'merged'),
      next('item.reverted', {}),
      ...way('new', 'implement'),
    ];
    expect(states('implement', past)).toMatchObject({ review: 'open', implement: 'current' });
  });

  it('is nothing for a step the description does not know', () => {
    expect(diagram(defaultFlow, 'somewhere', [])).toBeUndefined();
  });
});
