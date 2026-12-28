import { event } from '../../testing/dispatcher';
import { defaultFlow } from '../../testing/flows';
import type { ReadEvent, ReadFlowVersion } from '../data/read';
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

const normal = ['new', 'implement', 'review', 'fix', 'merge', 'merged'];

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
    const taken = draw('fix', past).connections.filter((c) => c.state !== 'open');
    expect(taken.map((c) => `${c.from}>${c.to}`).sort()).toEqual([
      'implement>review',
      'new>implement',
      'review>fix',
    ]);
  });

  const state = (current: string, events: ReadEvent[], from: string, to: string) =>
    draw(current, events).connections.find((c) => c.from === from && c.to === to)!.state;

  it('moves the last way into the step the item is in, and only that one', () => {
    const past = [...way('new', 'implement', 'review', 'fix', 'review'), ...session(1, 'review')];
    expect(state('review', past, 'fix', 'review')).toBe('current');
    expect(state('review', past, 'implement', 'review')).toBe('done');
    const moving = draw('review', past).connections.filter((c) => c.state === 'current');
    expect(moving).toHaveLength(1);
  });

  it('moves the way that stays in a step after a further session', () => {
    const past = [...way('new', 'implement'), ...session(1, 'implement', 'succeeded')];
    past.push(...session(2, 'implement'));
    expect(state('implement', past, 'implement', 'implement')).toBe('current');
    expect(state('implement', past, 'new', 'implement')).toBe('done');
  });

  const current = (name: string, events: ReadEvent[]) => {
    const { state, work, since, note } = draw(name, events).nodes.find((n) => n.id === name)!;
    return { state, work, since, note };
  };

  it('says running and since when while a session of the step runs', () => {
    const past = [...way('new', 'implement'), ...session(1, 'implement')];
    expect(current('implement', past)).toEqual({
      state: 'current',
      work: 'running',
      since: Date.parse(past[1].time),
      note: '1 pass, 1 session, running',
    });
    expect(state('implement', past, 'new', 'implement')).toBe('current');
    expect(draw('implement', past).nodes.filter((n) => n.work)).toHaveLength(1);
  });

  it.each(['succeeded', 'failed', 'cancelled', 'lost'])(
    'says waiting and moves no way once the session %s, until the next one',
    (outcome) => {
      const past = [...way('new', 'implement'), ...session(1, 'implement', outcome)];
      expect(current('implement', past)).toMatchObject({
        state: 'current',
        work: 'waiting',
        since: undefined,
        note: '1 pass, 1 session, waiting',
      });
      expect(state('implement', past, 'new', 'implement')).toBe('done');

      past.push(...session(2, 'implement'));
      expect(current('implement', past)).toMatchObject({ work: 'running' });
    },
  );

  it('says waiting once the job of the session is dropped', () => {
    const past = [...way('new', 'implement'), ...session(1, 'implement')];
    past.push(next('job.dropped', { job: 1 }));
    expect(current('implement', past).work).toBe('waiting');
  });

  it('counts no session that runs but began in another step', () => {
    const past = [...way('new', 'implement'), ...session(1, 'implement'), ...way('implement', 'review')];
    expect(current('review', past).work).toBe('waiting');
  });

  const waits: ReadFlowVersion = {
    ...defaultFlow,
    steps: [...defaultFlow.steps, { name: 'checks', kind: 'wait' }],
  };

  it.each(['checks', 'merge'])('says waiting in %s, which runs no session', (name) => {
    const past = way('new', 'implement', 'review', name);
    const drawn = diagram(waits, name, past)!;
    expect(drawn.nodes.find((n) => n.id === name)!.work).toBe('waiting');
    expect(drawn.connections.filter((c) => c.state === 'current')).toEqual([]);
  });

  it.each(['handover', 'merged'])('says neither in %s, also with a session running', (name) => {
    const past = [...way('new', 'implement', name), ...session(1, 'implement')];
    expect(current(name, past)).toMatchObject({ work: undefined, note: '1 pass, 1 session' });
  });

  it.each([
    ['handover', way('new', 'implement', 'handover')],
    ['merged', way('new', 'implement', 'review', 'merge', 'merged')],
    ['new', []],
  ])('moves no way of an item in %s', (current, past) => {
    position = 100;
    expect(draw(current, past).connections.filter((c) => c.state === 'current')).toEqual([]);
  });

  it('says skipped for a way of a skipped step, and marks the main way', () => {
    const past = way('new', 'implement', 'review', 'merge', 'merged');
    expect(state('merged', past, 'review', 'fix')).toBe('skipped');
    expect(state('merged', past, 'fix', 'review')).toBe('skipped');
    expect(state('merged', past, 'merge', 'merged')).toBe('done');
    const main = draw('merged', past).connections.filter((c) => c.main);
    expect(main.map((c) => `${c.from}>${c.to}`)).toEqual([
      'new>implement',
      'implement>review',
      'review>merge',
      'merge>merged',
    ]);
  });

  it('says skipped for what a merged item did not go through', () => {
    const merged = way('new', 'implement', 'review', 'merge', 'merged');
    expect(states('merged', merged)).toMatchObject({
      merged: 'done',
      fix: 'skipped',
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

  const passes = (current: string, events: ReadEvent[], all = false) =>
    Object.fromEntries(
      draw(current, events, all)
        .nodes.filter((n) => n.passes !== undefined)
        .map((n) => [n.id, n.passes]),
    );
  const notes = (current: string, events: ReadEvent[]) =>
    Object.fromEntries(draw(current, events).nodes.map((n) => [n.id, n.note]));
  const times = (current: string, events: ReadEvent[], all = false) =>
    Object.fromEntries(
      draw(current, events, all)
        .connections.filter((c) => c.label !== undefined)
        .map((c) => [`${c.from}>${c.to}`, c.label]),
    );

  const rounds = () =>
    way('new', 'implement', 'review', 'fix', 'review', 'merge', 'fix', 'review');

  it('counts the passes of each step the item was in, the start step too, and no other', () => {
    expect(passes('review', rounds(), true)).toEqual({
      new: 1,
      implement: 1,
      review: 3,
      fix: 2,
      merge: 1,
    });
  });

  it('counts the first step of an item no event has moved', () => {
    expect(passes('new', [])).toEqual({ new: 1 });
    expect(notes('new', [])['new']).toBe('1 pass, 0 sessions, waiting');
  });

  it('labels each way with how often it was taken, and no way that was not', () => {
    expect(times('review', rounds(), true)).toEqual({
      'new>implement': '1×',
      'implement>review': '1×',
      'review>fix': '1×',
      'review>merge': '1×',
      'merge>fix': '1×',
      'fix>review': '2×',
    });
    const open = draw('review', rounds(), true).connections.filter((c) => c.state === 'open');
    expect(open.length).toBeGreaterThan(0);
    expect(open.every((c) => c.label === undefined)).toBe(true);
  });

  it('counts a way that stays in its step, which is no further pass', () => {
    const past = [...way('new', 'implement'), ...session(1, 'implement', 'succeeded')];
    past.push(...session(2, 'implement', 'succeeded'), ...session(3, 'implement'));
    expect(times('implement', past)['implement>implement']).toBe('2×');
    expect(notes('implement', past)['implement']).toBe('1 pass, 3 sessions, running');
  });

  it('says the passes and sessions of a step, a running session among them', () => {
    const past = [
      ...way('new', 'implement'),
      ...session(1, 'implement', 'lost'),
      ...session(2, 'implement', 'succeeded'),
      step('implement', 'review'),
      ...session(3, 'review'),
    ];
    expect(notes('review', past)).toMatchObject({
      new: '1 pass, 0 sessions',
      implement: '1 pass, 2 sessions',
      review: '1 pass, 1 session, running',
      fix: undefined,
    });
  });

  it('draws a further session of a step after a result as the way that stays in it', () => {
    const retried = [...way('new', 'implement'), ...session(1, 'implement', 'failed')];
    retried.push(...session(2, 'implement'));
    expect(ways('implement', retried)).not.toContain('implement>implement');

    position = 0;
    const succeeded = [...way('new', 'implement'), ...session(1, 'implement', 'succeeded')];
    succeeded.push(...session(2, 'implement'));
    expect(ways('implement', succeeded)).toContain('implement>implement');
  });

  it('starts anew after a merge that was taken back, states and counts', () => {
    const past = [
      ...way('new', 'implement'),
      ...session(1, 'implement', 'succeeded'),
      ...way('implement', 'review', 'fix', 'review', 'merge', 'merged'),
      next('item.reverted', {}),
      ...way('new', 'implement'),
      ...session(2, 'implement'),
    ];
    expect(states('implement', past)).toMatchObject({ review: 'open', implement: 'current' });
    expect(passes('implement', past)).toEqual({ new: 1, implement: 1 });
    expect(times('implement', past)).toEqual({ 'new>implement': '1×' });
    expect(notes('implement', past)['implement']).toBe('1 pass, 1 session, running');
  });

  it('is nothing for a step the description does not know', () => {
    expect(diagram(defaultFlow, 'somewhere', [])).toBeUndefined();
  });
});
