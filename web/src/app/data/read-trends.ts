// The answer of GET /v1/trends.
import type { ReadTotals } from './read';

/** The figures of a day or a repository; a figure without data is null. */
export interface ReadTrendFigures {
  merged: number;
  merged_by_hand: number;
  handovers: number;
  median_lead_seconds: number | null;
  median_waited_for_start_seconds?: number | null;
  median_start_to_merged_seconds?: number | null;
  /** The 85th percentiles of the three times; absent from an older dispatcher. */
  p85_lead_seconds?: number | null;
  p85_waited_for_start_seconds?: number | null;
  p85_start_to_merged_seconds?: number | null;
  cost: ReadTotals['cost'];
  working_seconds: number | null;
  waiting_seconds: number | null;
}

/** The answer of GET /v1/trends. */
export interface ReadTrends {
  version: number;
  since: string;
  until: string;
  time_zone: string;
  repo?: string;
  read_at: string;
  days: (ReadTrendFigures & { day: string })[];
  repos: (ReadTrendFigures & { repo: string })[];
  workers: {
    user: string;
    name: string;
    slots_last_registered: number;
    days: { day: string; busy_seconds: number | null }[];
  }[];
}
