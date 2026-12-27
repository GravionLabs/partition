export interface ReadFinding {
  text: string;
  path?: string;
  line?: number;
  /** What it is about, absent when the review named no kind. */
  kind?: string;
}

/** What a review shows for one acceptance criterion. */
export interface ReadEvidence {
  criterion: string;
  met: boolean;
  test?: string;
  path?: string;
  symbol?: string;
  note?: string;
  pictures?: string[];
}

/** What a review saw that does not block. */
export interface ReadNote {
  text: string;
  path?: string;
}

/** The reviews of one item. */
export interface ReadFindings {
  version: number;
  repo: string;
  number: number;
  reviews: {
    job: string;
    time: string;
    verdict: string;
    commit: string;
    findings: ReadFinding[];
    /** Absent when the review gave none that can be read. */
    evidence?: ReadEvidence[];
    /** Absent when the review gave none that can be read. */
    notes?: ReadNote[];
  }[];
}
