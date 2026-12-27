/** What the controls of the forms hold, and what they are made of: numbers, times and zones. */
import { computed, type Signal } from '@angular/core';
import { browserZone, zoneNames } from '../room/format';

/** The number of a field of text; null for an empty one, which a number input shows as empty. */
export function numberOf(text: string): number | null {
  const n = text.trim() ? Number(text) : NaN;
  return Number.isFinite(n) ? n : null;
}

/** The text of what a number input holds; empty stays empty and is never 0. */
export const textOf = (n: number | null): string => (n === null ? '' : String(n));

// The same object for the same text: a new one at every check would count as a change.
const times = new Map<string, Date | null>();

/** The time of day a time picker shows for `HH:MM`; `24:00` is shown as midnight. */
export function timeOf(text: string): Date | null {
  let time = times.get(text);
  if (time === undefined) {
    const match = /^(\d{1,2}):(\d{2})$/.exec(text.trim());
    time = null;
    if (match && Number(match[1]) <= 24 && Number(match[2]) < 60) {
      time = new Date(2000, 0, 1, Number(match[1]) % 24, Number(match[2]));
    }
    times.set(text, time);
  }
  return time;
}

/** `HH:MM` of what a time picker holds; empty without a time. */
export function clockOf(value: unknown): string {
  if (!(value instanceof Date) || Number.isNaN(value.getTime())) {
    return '';
  }
  return [value.getHours(), value.getMinutes()].map((n) => String(n).padStart(2, '0')).join(':');
}

/** The end of a time of a schedule: midnight ends the day, which the dispatcher writes 24:00. */
export const endOf = (value: unknown): string => {
  const clock = clockOf(value);
  return clock === '00:00' ? '24:00' : clock;
};

export interface Option {
  value: string;
  label: string;
}

let known: string[] | undefined;

/** The time zones to choose from, with the one that is set, also when the browser lists it not. */
export function zoneOptions(current: string): Option[] {
  known ??= [...new Set(['UTC', browserZone(), ...zoneNames()])].sort();
  const zones = !current || known.includes(current) ? known : [current, ...known];
  return zones.map((zone) => ({ value: zone, label: zone }));
}

/** The options of a select of a time zone, made anew only when the chosen one changes. */
export const zonesFor = (current: () => string): Signal<Option[]> =>
  computed(() => zoneOptions(current()));
