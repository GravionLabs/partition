import type { ReadEvent, ReadFinding, ReadFindings } from '../data/read';
import { plainReason, refusalWords } from '../room/reason';

export type Outcome = 'running' | 'succeeded' | 'failed' | 'cancelled' | 'lost';

/** One session of an item, put together from its events. */
export interface Session {
  kind: 'session';
  id: string;
  /** The position and time of the first event of the session. */
  position: number;
  time: string;
  role: string;
  worker: string;
  outcome: Outcome;
  /** The result came after the lease had ended and was not taken. */
  refused: boolean;
  /** When the session ended, in milliseconds; absent while it runs. */
  endedAt?: number;
  durationMs?: number;
  costUsd?: number;
  turns?: number;
  models: ModelTokens[];
  summary: string;
  verdict?: string;
  pull?: number;
  tools: number;
  lastTool: string;
  findings: ReadFinding[];
  /** The types of events the app does not know, by name. */
  others: string[];
}

/** The tokens of one model in a session; an absent figure is not known. */
export interface ModelTokens {
  model: string;
  inputTokens?: number;
  outputTokens?: number;
}

/** An event of the item that is no part of a session. */
export interface Note {
  kind: 'note';
  id: string;
  position: number;
  time: string;
  text: string;
}

export type Entry = Session | Note;

/** Bookkeeping of the dispatcher, which says nothing about what happened. */
const bookkeeping =
  /^(timer\..*|tracker\.write_done|item\.(claimed|claim_refused|claim_released|pull_read.*)|partition\.quota|github\.calls)$/;

/** Events of a session that say nothing beyond the session itself. */
const quiet = /^(progress|run\..*|step\.finished|partition\.(job|quota))$/;

const text = (value: unknown) => (typeof value === 'string' ? value : '');
const number = (value: unknown) => (typeof value === 'number' ? value : undefined);
const object = (value: unknown) =>
  value && typeof value === 'object' ? (value as Record<string, unknown>) : {};

const models = (value: unknown): ModelTokens[] =>
  (Array.isArray(value) ? value : []).map((entry) => {
    const model = object(entry);
    return {
      model: text(model['model']) || 'unnamed model',
      inputTokens: number(model['input_tokens']),
      outputTokens: number(model['output_tokens']),
    };
  });

const because = (reason: unknown) => (text(reason) ? `: ${text(reason)}` : '.');

const inOrder = (events: ReadEvent[]) => [...events].sort((a, b) => a.position - b.position);

/**
 * The event by which a person merged the item after its handover: GitHub's
 * merge, or the step from handover to merged. None when partition merged it.
 */
export function mergedByPerson(events: ReadEvent[]): ReadEvent | undefined {
  let handedOver = false;
  let merged: ReadEvent | undefined;
  for (const event of inOrder(events)) {
    switch (event.type) {
      case 'item.step_changed': {
        const to = text(event.data['to']);
        if (to === 'merged') {
          merged ??= handedOver ? event : undefined;
        } else if (to !== 'closed') {
          handedOver = to === 'handover';
        }
        break;
      }
      case 'pull_request.merged':
        merged ??= handedOver ? event : undefined;
        break;
      case 'item.merge_done':
        merged = undefined;
        break;
      case 'item.reverted':
        handedOver = false;
        merged = undefined;
    }
  }
  return merged;
}

/** What an event says; null for one that is not shown, the type for one the app does not know. */
function describe(event: ReadEvent, byPerson: boolean): string | null {
  const data = event.data;
  const pull = number(data['pull']);
  const request = pull ? `pull request #${pull}` : 'the pull request';
  switch (event.type) {
    case 'item.accepted':
      return 'Accepted.';
    case 'item.withdrawn':
      return 'Withdrawn.';
    case 'item.resumed':
      return 'Given back to partition.';
    case 'item.step_changed':
      return `Step ${text(data['from'])} to ${text(data['to'])}.`;
    case 'item.merge_requested':
      return `Merge of ${request} asked for.`;
    case 'item.merge_held':
      return `Merge of ${request} waits for the end of the pause.`;
    case 'item.merge_done':
      return `Merged ${request}.`;
    case 'item.merge_refused':
      return `Merge of ${request} refused${because(refusalWords(text(data['reason'])))}`;
    case 'item.merge_failed':
      return `Merge of ${request} failed${because(data['reason'])}`;
    case 'item.conflict_session':
      return 'A session solves the conflicts with the base.';
    case 'item.repair_session':
      return `A session repairs ${request}${because(data['cause'])}`;
    case 'tracker.write':
      return data['kind'] === 'handover'
        ? `Handed over to a person${because(plainReason(text(data['reason'])))}`
        : null;
    case 'tracker.write_failed':
      return `Writing to GitHub failed: ${text(data['kind'])}.`;
    case 'job.dropped':
      return 'A waiting job was dropped.';
    case 'pull_request.opened':
      return `Opened ${request}.`;
    case 'pull_request.head_changed':
      return `New commits on ${request}.`;
    case 'pull_request.merged':
      return byPerson ? `A person merged ${request}.` : `GitHub merged ${request}.`;
    case 'pull_request.closed':
      return `Closed ${request}.`;
    case 'checks.completed':
      return `Checks finished: ${text(data['conclusion']) || 'no conclusion'}.`;
    default:
      return bookkeeping.test(event.type) ? null : event.type;
  }
}

function sessionOf(sessions: Map<string, Session>, event: ReadEvent, job: string): Session {
  let session = sessions.get(job);
  if (!session) {
    session = {
      kind: 'session',
      id: `job-${job}`,
      position: event.position,
      time: event.time,
      role: '',
      worker: '',
      outcome: 'running',
      refused: false,
      summary: '',
      models: [],
      tools: 0,
      lastTool: '',
      findings: [],
      others: [],
    };
    sessions.set(job, session);
  }
  return session;
}

function end(session: Session, event: ReadEvent, outcome: Outcome): void {
  session.outcome = outcome;
  session.endedAt = Date.parse(event.time);
  session.durationMs ??= Date.parse(event.time) - Date.parse(session.time);
}

/** The timeline of an item from its events in any order, the newest first. */
export function timeline(events: ReadEvent[], findings?: ReadFindings): Entry[] {
  const sessions = new Map<string, Session>();
  const notes: Note[] = [];
  const reviews = new Map(findings?.reviews.map((r) => [r.job, r.findings]));

  const person = mergedByPerson(events);

  for (const event of inOrder(events)) {
    const data = event.data;
    const job = data['job'];
    // A job that is dropped while a worker has it ends that session: no other event does.
    const dropped = event.type === 'job.dropped' && sessions.get(String(job));
    if (dropped) {
      end(dropped, event, 'cancelled');
      continue;
    }
    const inSession =
      (typeof job === 'number' || typeof job === 'string') &&
      (event.worker || (event.type.startsWith('job.') && event.type !== 'job.dropped'));
    if (!inSession) {
      const said = describe(event, event === person);
      if (said !== null) {
        const { position, time } = event;
        notes.push({ kind: 'note', id: `event-${position}`, position, time, text: said });
      }
      continue;
    }
    const session = sessionOf(sessions, event, String(job));
    session.worker ||= event.worker?.name ?? '';
    if (event.worker) {
      if (event.type === 'step.started') {
        const step = object(data['step']);
        session.tools = number(step['n']) ?? session.tools + 1;
        session.lastTool = text(step['name']);
      } else if (!quiet.test(event.type)) {
        session.others.push(event.type);
      }
      continue;
    }
    switch (event.type) {
      case 'job.leased':
        session.role = text(data['role']);
        session.worker = text(data['worker']) || session.worker;
        session.time = event.time;
        break;
      case 'job.result': {
        const outcome = text(data['outcome']);
        const usage = object(data['usage']);
        const result = object(data['result']);
        session.durationMs = number(usage['duration_ms']);
        session.costUsd = number(usage['cost_usd']);
        session.turns = number(usage['turns']);
        session.models = models(usage['models']);
        session.summary = text(data['summary']);
        session.verdict = text(result['verdict']) || undefined;
        session.pull = number(result['number']);
        end(session, event, outcome === 'failed' || outcome === 'cancelled' ? outcome : 'succeeded');
        break;
      }
      case 'job.lease_lost':
        end(session, event, 'lost');
        break;
      case 'job.result_refused':
        session.refused = true;
        break;
      default:
        session.others.push(event.type);
    }
  }
  for (const session of sessions.values()) {
    session.findings = reviews.get(session.id) ?? [];
  }
  return [...sessions.values(), ...notes].sort((a, b) => b.position - a.position);
}

/** The steps of the main path of the flows the app knows. */
const paths: Record<string, string[]> = { default: ['implement', 'review', 'fix', 'merge'] };

export interface Step {
  name: string;
  /** The item went through it, or stands on it: the bar is filled. */
  done: boolean;
  current: boolean;
  /** Says why a merged item did not go through it. */
  skipped?: string;
}

/**
 * The steps of an item with the current one marked: the main path of its flow,
 * or, for a flow or a step off that path, the steps it went through. A step is
 * done only when the events say the item was there.
 */
export function steps(flow: string, current: string, events: ReadEvent[]): Step[] {
  let went: string[] = [];
  for (const event of inOrder(events)) {
    if (event.type === 'item.reverted') {
      // The item starts anew.
      went = [];
    } else if (event.type === 'item.step_changed') {
      went.push(text(event.data['from']), text(event.data['to']));
    }
  }
  const main = paths[flow] ?? [];
  const names =
    main.includes(current) || (current === 'merged' && main.length)
      ? main
      : [...new Set([...went, current])].filter((s) => s && s !== 'new');
  return names.map((name) => {
    const done = name === current || went.includes(name);
    const skipped =
      !done && current === 'merged'
        ? // partition merges from the step merge only.
          name === 'merge'
          ? 'by a person'
          : 'not needed'
        : undefined;
    return { name, done, current: name === current, skipped };
  });
}
