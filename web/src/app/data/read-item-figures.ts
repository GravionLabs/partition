/** The figures of every item (docs/read.md, 'Figures of the items'); read-types.spec.ts holds
 * these types to their schema. */
export interface ReadItemFigure {
  repo: string;
  number: number;
  /** The start of the first session; null without one. */
  started_at: string | null;
  /** When the item was last merged, handed over or closed; null while partition has it. */
  finished_at: string | null;
  wait_seconds: number;
  worked_seconds: number;
  later_waits_seconds: number;
  review_rounds: number;
  /** The sum of the known costs; null when none is known. */
  cost_usd: number | null;
  sessions_without_cost: number;
}

export interface ReadItemFigures {
  version: number;
  read_at: string;
  items: ReadItemFigure[];
}
