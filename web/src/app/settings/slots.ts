/**
 * The slots of a worker as text. What holds and until when is what the state says; nothing of it
 * is worked out here.
 */
import type { ReadWorker } from '../data/read';
import { browserZone, number, sameZone } from '../room/format';
import { exact } from '../room/time';
import { days, type Schedule, type ScheduleEntry } from './values';

export const slotCount = (n: number) => `${number(n)} ${n === 1 ? 'slot' : 'slots'}`;

/** How many slots the worker may use now. */
export const allowedNow = (worker: ReadWorker) => worker.limit ?? worker.slots;

/** Which of maximum, schedule and limit by hand decides. */
export function decides(worker: ReadWorker): string {
  switch (worker.slots_by) {
    case 'maximum':
      return 'the maximum';
    case 'schedule':
      return 'the schedule';
    case 'by_hand':
      return 'a limit set by hand';
    default:
      return 'not said by the dispatcher';
  }
}

/**
 * What holds the number of slots of a worker and until when, in one line: the limit, who decides
 * it and its end. Null where the maximum counts and nothing changes by itself.
 */
export function limitLine(worker: ReadWorker): string | null {
  const end = worker.slots_until ?? worker.limit_until;
  const until = end ? `, until ${exact(Date.parse(end))}` : '';
  if (worker.limit !== undefined) {
    const open = !end && worker.slots_by === 'by_hand' ? ', until someone removes it' : '';
    return `Limit: ${slotCount(worker.limit)}, decided by ${decides(worker)}${until}${open}.`;
  }
  return end ? `Decided by ${decides(worker)}${until}.` : null;
}

/** The day and the time of day of an instant in a zone, as an entry writes them. */
function wallClock(at: number, timeZone: string): { day: string; time: string } | undefined {
  try {
    const parts = new Intl.DateTimeFormat('en-US', {
      timeZone,
      weekday: 'short',
      hour: '2-digit',
      minute: '2-digit',
      hourCycle: 'h23',
    }).formatToParts(at);
    const part = (type: string) => parts.find((p) => p.type === type)?.value ?? '';
    return {
      day: part('weekday').toLowerCase(),
      time: `${part('hour')}:${part('minute')}`,
    };
  } catch {
    // A zone the browser does not know.
    return undefined;
  }
}

function endsAt(entry: ScheduleEntry, day: string, time: string): boolean {
  const nextDay = entry.to === '24:00' || entry.to < entry.from;
  const to = entry.to === '24:00' ? '00:00' : entry.to;
  return (
    to === time && entry.days.some((d) => days[(days.indexOf(d) + (nextDay ? 1 : 0)) % 7] === day)
  );
}

/** What the schedule brings at the time the state names for the next change. */
function then(schedule: Schedule, at: number, max: number, zone: string): string {
  const clock = wallClock(at, schedule.time_zone);
  const starts = schedule.schedule.find(
    (e) => e.from === clock?.time && e.days.includes(clock.day),
  );
  if (starts) {
    return `the entry from ${starts.from} to ${starts.to}${zone} applies: ${slotCount(Math.min(starts.slots, max))}`;
  }
  if (clock && schedule.schedule.some((e) => endsAt(e, clock.day, clock.time))) {
    return `the maximum applies again: ${slotCount(max)}`;
  }
  return 'another number may apply';
}

/** What applies now and what comes next, in words. */
export function nowAndNext(worker: ReadWorker, schedule: Schedule | null): string[] {
  // The times of a schedule in another zone and the dates here would read as of one zone.
  const zones =
    schedule && !sameZone(schedule.time_zone, browserZone())
      ? { schedule: schedule.time_zone, browser: browserZone() }
      : null;
  const date = (at: number) => (zones ? `${exact(at)} in ${zones.browser}` : exact(at));
  const n = slotCount(allowedNow(worker));
  const until = worker.slots_until ? Date.parse(worker.slots_until) : undefined;
  if (worker.slots_by === 'by_hand') {
    const base = schedule ? 'the schedule' : 'the maximum';
    return [
      `Now: the limit set by hand applies: ${n}.`,
      until === undefined
        ? `Next: nothing changes by itself. The limit holds until someone removes it; then ${base} counts again.`
        : `Next: the limit ends on ${date(until)}; then ${base} counts again.`,
    ];
  }
  const now =
    worker.slots_by === 'schedule'
      ? `Now: an entry of the schedule applies: ${n}.`
      : worker.slots_by === 'maximum'
        ? schedule
          ? `Now: no entry of the schedule covers this time, so the maximum applies: ${n}.`
          : `Now: without a schedule the maximum applies: ${n}.`
        : `Now: ${n}.`;
  if (until === undefined) {
    return [now, 'Next: nothing changes by itself.'];
  }
  const what = schedule
    ? then(schedule, until, worker.slots, zones ? ` in ${zones.schedule}` : '')
    : 'another number may apply';
  return [now, `Next: on ${date(until)} ${what}.`];
}
