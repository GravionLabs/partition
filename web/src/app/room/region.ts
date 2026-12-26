/**
 * The regional format a person chose for dates, times, numbers and amounts, kept in this browser.
 * This file holds the choice and what the browser says of its languages; format.ts and time.ts
 * format by it (formats.spec.ts).
 */
import { signal } from '@angular/core';

export const regions = [
  { value: 'auto', label: 'Automatic' },
  { value: 'de-DE', label: 'Germany' },
  { value: 'de-CH', label: 'Switzerland' },
  { value: 'fr-FR', label: 'France' },
  { value: 'en-GB', label: 'United Kingdom' },
  { value: 'en-US', label: 'United States' },
] as const;

/** `auto` follows the browser; the others are the locales their figures are taken from. */
export type Region = (typeof regions)[number]['value'];

export const regionKey = 'partition-region';

/** The kept choice; Automatic without one, with one the app does not know and without storage. */
export function storedRegion(): Region {
  try {
    const stored = window.localStorage.getItem(regionKey);
    return regions.find((r) => r.value === stored)?.value ?? 'auto';
  } catch {
    return 'auto';
  }
}

const chosen = signal<Region>(storedRegion());

/** A signal: what formats by it renders anew when it changes. */
export const region = chosen.asReadonly();

export function chooseRegion(value: Region): void {
  chosen.set(value);
  try {
    window.localStorage.setItem(regionKey, value);
  } catch {
    // Without storage the choice holds until a reload.
  }
}

/** The languages of the browser, the preferred one first. */
export const browserLanguages = (): readonly string[] => navigator.languages ?? [];
