import type { ReadEvidence } from '../data/read';
import { closedLine, hasDetails, unmetFirst, workLine } from './session-facts';
import type { Session } from './timeline';

const start = '2026-12-22T10:00:00Z';
const now = Date.parse('2026-12-22T10:05:00Z');

const session = (given: Partial<Session> = {}): Session => ({
  kind: 'session',
  id: 'job-1',
  position: 1,
  time: start,
  role: 'implement',
  worker: 'mac',
  outcome: 'succeeded',
  refused: false,
  summary: '',
  models: [],
  tools: 0,
  lastTool: '',
  findings: [],
  others: [],
  step: '',
  ...given,
});

const review = (given: Partial<NonNullable<Session['review']>> = {}) => ({
  commit: 'a'.repeat(40),
  findings: [],
  evidence: [],
  notes: [],
  ...given,
});

const met = (criterion: string, held: boolean): ReadEvidence => ({ criterion, met: held });

describe('the line of a closed session', () => {
  it.each(['implement', 'fix'])('has duration, cost and pull request for %s', (role) => {
    const done = session({ role, durationMs: 480_000, costUsd: 1.234, pull: 57, turns: 3 });
    expect(closedLine(done, now)).toBe('8 min · $1.23 · pull request #57');
  });

  it('leaves out what is unknown, but says that the cost is', () => {
    expect(closedLine(session(), now)).toBe('cost unknown');
  });

  it('says since when a running session runs, and nothing of its cost', () => {
    expect(closedLine(session({ outcome: 'running' }), now)).toBe('running for 5 min');
  });

  it('counts the findings, met criteria and notes of a review', () => {
    const done = session({
      role: 'review',
      costUsd: 0.5,
      pull: 57,
      review: review({
        findings: [{ text: 'a' }, { text: 'b' }],
        evidence: [...'1234567'].map((c) => met(c, true)).concat(met('8', false)),
        notes: [{ text: 'n' }],
      }),
    });
    expect(closedLine(done, now)).toBe('$0.50 · 2 findings · 7 of 8 criteria met · 1 note');
  });

  it('leaves out a count of no findings and notes, and says that evidence is missing', () => {
    const done = session({ role: 'review', costUsd: 0.5, review: review() });
    expect(closedLine(done, now)).toBe('$0.50 · no evidence for the criteria');
  });

  it('counts one criterion as one', () => {
    const done = session({ role: 'review', review: review({ evidence: [met('1', true)] }) });
    expect(closedLine(done, now)).toBe('cost unknown · 1 of 1 criterion met');
  });

  it('says nothing of the findings of a review that has none read', () => {
    expect(closedLine(session({ role: 'review', costUsd: 1 }), now)).toBe('$1.00');
  });
});

describe('the details of a session', () => {
  it('are none for a session with nothing more to show', () => {
    expect(hasDetails(session({ durationMs: 1, costUsd: 1, pull: 2, summary: 's' }))).toBe(false);
  });

  it.each<[string, Partial<Session>]>([
    ['tier', { tier: 'fast' }],
    ['turns', { turns: 0 }],
    ['tool calls', { tools: 1, lastTool: 'Bash' }],
    ['models', { models: [{ model: 'm' }] }],
    ['review', { review: review() }],
    ['unknown events', { others: ['x.y'] }],
    ['refused result', { refused: true }],
  ])('are there for %s', (_, given) => {
    expect(hasDetails(session(given))).toBe(true);
  });

  it('say tier, turns and tool calls', () => {
    const done = session({ tier: 'strong', issueTier: 'fast', turns: 1, tools: 2, lastTool: 'Edit' });
    expect(workLine(done)).toBe('tier strong (issue: fast) · 1 turn · 2 tool calls, last Edit');
  });

  it('put the criteria that are not met first, and keep the order besides', () => {
    const evidence = [met('1', true), met('2', false), met('3', true), met('4', false)];
    expect(unmetFirst(evidence).map((e) => e.criterion)).toEqual(['2', '4', '1', '3']);
    expect(evidence[0].criterion).toBe('1');
  });
});
