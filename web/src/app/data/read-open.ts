// The answers of GET /v1/open-issues and /v1/open-issue (docs/read.md).

/** The open issues of a repository that partition does not have yet. */
export interface ReadOpenIssues {
  version: number;
  repo: string;
  /** When GitHub was read. */
  read_at: string;
  /** Whether the refinement is switched on for the repository. */
  refinement: boolean;
  issues: ReadListedIssue[];
}

export interface ReadListedIssue {
  number: number;
  title: string;
  labels: string[];
  created_at: string;
  /** It has the refine label. */
  refine: boolean;
  /** Its title and text are those of its last refinement; absent from an older dispatcher. */
  refined?: boolean;
}

/** The text of one open issue; body_sha256 is the hash of the ready mark. */
export interface ReadOpenIssue {
  version: number;
  repo: string;
  number: number;
  title: string;
  body: string;
  body_sha256: string;
  read_at: string;
  refinement: boolean;
  /** Set when this title and text are refined. */
  refined?: ReadRefined;
}

/** The last refinement of an issue; the changes are lines that begin with "-", "+", " " or "@@". */
export interface ReadRefined {
  at: string;
  title_changes?: string;
  body_changes?: string;
  /** The issue a part was split from, which has no changes. */
  split_from?: number;
}
