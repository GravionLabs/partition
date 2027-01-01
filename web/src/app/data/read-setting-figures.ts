// The answer of GET /v1/setting-figures.

/** The figures of the items with one value of a setting; a figure without data is null. */
export interface ReadSettingItems {
  value: string;
  items: number;
  merged_items: number;
  review_rounds_per_item: number | null;
  handover_rate: number | null;
  cost_usd_per_merged_item: number | null;
  cost_per_merged_item_coverage: { known_sessions: number; sessions: number };
  says_little: boolean;
}

/** The figures of the sessions of one role with one value of a setting. */
export interface ReadSettingSessions {
  value: string;
  role: string;
  sessions: number;
  mean_cost_usd: number | null;
  mean_input_tokens: number | null;
  mean_output_tokens: number | null;
  mean_cache_read_tokens: number | null;
  mean_cache_write_tokens: number | null;
  mean_start_tokens: number | null;
  sessions_without_cost: number;
  sessions_without_input_tokens: number;
  sessions_without_output_tokens: number;
  sessions_without_cache_read_tokens: number;
  sessions_without_cache_write_tokens: number;
  sessions_without_start_tokens: number;
}

/** The answer of GET /v1/setting-figures. */
export interface ReadSettingFigures {
  version: number;
  setting: string;
  since: string;
  until: string;
  repo?: string;
  read_at: string;
  items: ReadSettingItems[];
  sessions: ReadSettingSessions[];
}
