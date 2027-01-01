// The answer of GET /v1/refine-questions
// (schema/protocol/read-refine-questions.schema.json).

export interface ReadRefineQuestions {
  version: number;
  runs: ReadRefineRun[];
}

/** An open refine run with a collecting issue and an open question. */
export interface ReadRefineRun {
  repo: string;
  run: number;
  /** The number of the collecting issue. */
  collecting: number;
  no_more_answers: boolean;
  /** A comment with an answer came that is not worked in yet. */
  comment_pending: boolean;
  issues: ReadRefineIssue[];
  questions: ReadRefineQuestion[];
}

/** An issue with a question, with what the run proposes for it. */
export interface ReadRefineIssue {
  issue: number;
  title: string;
  body: string;
  parts?: ReadRefinePart[];
}

export interface ReadRefinePart {
  title: string;
  body: string;
  blockers: string[] | null;
}

export interface ReadRefineQuestion {
  number: number;
  issue: number;
  question: string;
  options: string[];
  /** The number of the recommended option, from 1. */
  recommendation: number;
  reason: string;
  /** What an answer given before left unclear. */
  unclear?: string;
  /** An answer to it is not worked in yet. */
  pending: boolean;
}
