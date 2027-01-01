// The data of a message of the read side about one event (docs/read.md).

/** A plain value of the data of an event. */
export type ReadValue = string | number | boolean | null | (string | number | boolean | null)[];

/** What the data of an event can hold; which fields it has depends on its type. */
export type ReadEventData = {
  number?: ReadValue;
  role?: ReadValue;
  /** Of a lease the tier the session runs on, of an acceptance the one the issue asks for. */
  tier?: ReadValue;
  required_tags?: ReadValue;
  waiting?: ReadValue;
  pull?: ReadValue;
  head?: ReadValue;
  head_ref?: ReadValue;
  base_ref?: ReadValue;
  conclusion?: ReadValue;
  job?: ReadValue;
  lease?: ReadValue;
  worker?: ReadValue;
  expires_at?: ReadValue;
  outcome?: ReadValue;
  summary?: ReadValue;
  from?: ReadValue;
  to?: ReadValue;
  commit?: ReadValue;
  reason?: ReadValue;
  code?: ReadValue;
  conflict?: ReadValue;
  conflicts?: ReadValue;
  repairs?: ReadValue;
  budget?: ReadValue;
  behind?: ReadValue;
  allowed_paths?: ReadValue;
  allowed_by?: ReadValue;
  feature?: ReadValue;
  issues?: ReadValue;
  notes?: ReadValue;
  /** Of item.solve_requested: what the person knows about the cause. */
  note?: ReadValue;
  cause?: ReadValue;
  name?: ReadValue;
  repo?: ReadValue;
  user?: ReadValue;
  by?: ReadValue;
  old?: ReadValue;
  new?: ReadValue;
  until?: ReadValue;
  /** Of an update of the instance. */
  version?: ReadValue;
  limit?: number;
  removed?: boolean;
  kind?: ReadValue;
  step?: ReadValue | { name?: ReadValue; n?: ReadValue; total?: ReadValue };
  at?: ReadValue;
  v?: ReadValue;
  seq?: ReadValue;
  ts?: ReadValue;
  run?: ReadValue;
  tone?: ReadValue;
  needsYou?: ReadValue;
  done?: ReadValue;
  total?: ReadValue;
  result?: {
    number?: ReadValue;
    head_commit?: ReadValue;
    branch?: ReadValue;
    commit?: ReadValue;
    verdict?: ReadValue;
  } | null;
  usage?: {
    duration_ms?: ReadValue;
    turns?: ReadValue;
    cost_usd?: ReadValue;
    models?: {
      model?: ReadValue;
      input_tokens?: ReadValue;
      output_tokens?: ReadValue;
      cache_read_tokens?: ReadValue;
      cache_write_tokens?: ReadValue;
      cost_usd?: ReadValue;
    }[];
  };
  agent?: { harness?: ReadValue; model?: ReadValue };
  partition?: { job?: ReadValue; lease?: ReadValue; item?: ReadValue };
};
