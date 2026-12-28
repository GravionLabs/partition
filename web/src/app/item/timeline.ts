import type { ReadEvent, ReadFindings } from '../data/read';
import { handover, plainReason, refusalWords } from '../room/reason';
import { reviewsOf, type Review, type ReviewFinding } from './review';
import { bookkeeping, breakdownWords } from './timeline-words';

export { bookkeeping };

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
  /** The tier it ran on; absent when its event does not say. */
  tier?: string;
  /** The tier the accepted text of the issue asked for; absent when no event says. */
  issueTier?: string;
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
  findings: ReviewFinding[];
  /** What the findings say of a review; absent for every other session. */
  review?: Review;
  /** The types of events the app does not know, by name. */
  others: string[];
  /** The step the item was in when the session began; empty when no event says. */
  step: string;
}

/** The tokens of one model in a session; an absent figure is not known. */
export interface ModelTokens {
  model: string;
  inputTokens?: number;
  outputTokens?: number;
}

/** One event that was folded into an entry. */
export interface Detail {
  id: string;
  time: string;
  text: string;
}

/**
 * What happened to the item outside a session: one event, or the events of one
 * transition, which `details` holds. Id, position and time are those of the
 * first, so they stay when more are folded into it.
 */
export interface Note {
  kind: 'note';
  id: string;
  position: number;
  time: string;
  /** What the most telling of its events says. */
  text: string;
  /** The recorded reason behind the sentence of a handover, shown on demand. */
  reason?: string;
  /** Every folded event, the oldest first; empty for an entry of one event. */
  details: Detail[];
  /** The step the item was in after the transition; empty when no event says. */
  step: string;
}

export type Entry = Session | Note;

/**
 * The events that can belong to one transition, the most telling first: that one
 * names the entry. An event of another type is an entry of its own.
 */
const transition = [
  'tracker.write',
  'tracker.write_failed',
  'item.reverted',
  'item.taken_over',
  'item.resumed',
  'pull_request.merged',
  'item.merge_done',
  'item.merge_refused',
  'item.merge_failed',
  'item.merge_held',
  'item.merge_waits',
  'item.withdrawn',
  'item.closed',
  'pull_request.closed',
  'item.restart_waiting',
  'item.conflict_session',
  'item.repair_session',
  'item.report_published',
  'item.merge_requested',
  'job.dropped',
  'item.accepted',
  'item.step_changed',
];

/** These begin a transition of their own, also right after another one. */
const begins = new Set(['item.accepted', 'item.resumed', 'item.taken_over']);

/** How long after the event before an event still belongs to its transition. */
const together = 60_000;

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

/**
 * The withdrawals that are not said: those of an item whose pull request was
 * merged, which GitHub's close of its issue or a revert records too. An
 * acceptance starts anew.
 */
function mergedWithdrawals(events: ReadEvent[]): Set<ReadEvent> {
  const hidden = new Set<ReadEvent>();
  let withdrawn: ReadEvent[] = [];
  let merged = false;
  const close = () => {
    if (merged) {
      withdrawn.forEach((e) => hidden.add(e));
    }
    withdrawn = [];
    merged = false;
  };
  for (const event of events) {
    if (event.type === 'item.accepted') {
      close();
    } else if (event.type === 'item.withdrawn') {
      withdrawn.push(event);
    } else if (
      event.type === 'pull_request.merged' ||
      event.type === 'item.merge_done' ||
      (event.type === 'item.step_changed' && event.data['to'] === 'merged')
    ) {
      merged = true;
    }
  }
  close();
  return hidden;
}

/** The handover an event asks to be written. */
const handoverOf = (event: ReadEvent) =>
  handover(text(event.data['code']), text(event.data['reason']));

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
    // The stream sends these without data, so they name no person and no reason.
    case 'item.closed':
      return 'The issue was closed.';
    case 'item.taken_over':
      return 'A person took it over.';
    case 'item.paths_allowed':
      return `All protected paths allowed${data['by'] ? ` by ${text(data['by'])}` : ''}.`;
    case 'item.paths_disallowed':
      return `The permission for all protected paths was taken back${data['by'] ? ` by ${text(data['by'])}` : ''}.`;
    case 'item.reverted':
      return 'The merge was taken back; the item starts anew.';
    case 'item.report_published':
      return 'The report was published on the issue.';
    case 'breakdown.issues_due':
    case 'breakdown.issues_written':
    case 'breakdown.issues_skipped':
      return breakdownWords(event.type, data);
    case 'item.restart_waiting':
      return 'Accepted again: waits for what still runs to end.';
    case 'item.step_changed':
      return `Step ${text(data['from'])} to ${text(data['to'])}.`;
    case 'item.merge_requested':
      return `Merge of ${request} asked for.`;
    case 'item.merge_held':
      return `Merge of ${request} waits for the end of the pause.`;
    case 'item.merge_waits':
      return `Merge of ${request} waits for ${text(data['behind'])}, whose conflict is solved first.`;
    case 'item.merge_done':
      return Array.isArray(data['allowed_paths'])
        ? `Merged ${request}, with protected paths ${text(data['allowed_by'])} allowed.`
        : `Merged ${request}.`;
    case 'item.merge_refused':
      return `Merge of ${request} refused${because(refusalWords(text(data['reason'])))}`;
    case 'item.merge_failed':
      return `Merge of ${request} failed${because(data['reason'])}`;
    case 'item.conflict_session':
      return 'A session solves the conflicts with the base.';
    case 'item.repair_session':
      return `A session repairs ${request}${because(data['cause'])}`;
    case 'tracker.write': {
      if (data['kind'] !== 'handover') {
        return null;
      }
      const { line, coded } = handoverOf(event);
      if (coded) {
        return `Handed over to a person. ${line}`;
      }
      return `Handed over to a person${because(plainReason(text(data['reason'])))}`;
    }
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
      return bookkeeping.has(event.type) ? null : event.type;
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
      step: '',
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
  /** The entry that the next event of a transition is folded into. */
  let open: { note: Note; rank: number; last: number; handedOver: boolean } | undefined;
  let step = '';
  let issueTier: string | undefined;
  const reviews = reviewsOf(findings);

  const person = mergedByPerson(events);
  const sorted = inOrder(events);
  const unsaid = mergedWithdrawals(sorted);

  const add = (event: ReadEvent, said: string) => {
    const { position, time, type } = event;
    const id = `event-${position}`;
    const found = transition.indexOf(type);
    const rank = found < 0 ? transition.length : found;
    const at = Date.parse(time);
    // A handover ends its transition; only a write that failed still says more of it.
    const folds =
      found >= 0 &&
      open &&
      !begins.has(type) &&
      event !== person &&
      at - open.last <= together &&
      (!open.handedOver || type === 'tracker.write_failed');
    if (open && folds) {
      const { note } = open;
      if (!note.details.length) {
        note.details.push({ id: note.id, time: note.time, text: note.text });
      }
      note.details.push({ id, time, text: said });
      note.step = step;
      if (rank <= open.rank) {
        open.rank = rank;
        note.text = said;
      }
      open.last = at;
      open.handedOver ||= type === 'tracker.write';
    } else {
      const note: Note = { kind: 'note', id, position, time, text: said, details: [], step };
      notes.push(note);
      open = found >= 0 ? { note, rank, last: at, handedOver: type === 'tracker.write' } : undefined;
    }
    // The one write that is said, and the most telling event: it names the entry.
    if (type === 'tracker.write') {
      open!.note.reason = handoverOf(event).detail;
    }
  };

  for (const event of sorted) {
    const data = event.data;
    const job = data['job'];
    // A job that is dropped while a worker has it ends that session: no other event does.
    const dropped = event.type === 'job.dropped' && sessions.get(String(job));
    if (event.type === 'item.step_changed') {
      step = text(data['to']);
    } else if (event.type === 'item.reverted') {
      step = '';
    } else if (event.type === 'item.accepted') {
      issueTier = text(data['tier']) || undefined;
    }
    if (dropped) {
      end(dropped, event, 'cancelled');
      continue;
    }
    const inSession =
      (typeof job === 'number' || typeof job === 'string') &&
      (event.worker || (event.type.startsWith('job.') && event.type !== 'job.dropped'));
    if (!inSession) {
      const said = unsaid.has(event) ? null : describe(event, event === person);
      if (said !== null) {
        add(event, said);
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
    // A session that begins or ends parts two transitions.
    if (!event.worker && event.type !== 'job.result_refused') {
      open = undefined;
    }
    switch (event.type) {
      case 'job.leased':
        session.role = text(data['role']);
        session.worker = text(data['worker']) || session.worker;
        session.time = event.time;
        session.step = step;
        session.tier = text(data['tier']) || undefined;
        session.issueTier = issueTier;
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
    session.review = reviews.get(session.id);
    session.findings = session.review?.findings ?? [];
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
