/** The answer of GET /v1/me: who the person is to the dispatcher. */
export interface ReadMe {
  user: string;
  /** `admin` and `operator`, whatever the provider calls them. */
  roles: string[];
  /** The repositories granted to an operator or admin; absent without one. */
  repos?: string[];
  /** The address of the log viewer; absent without one, and from an older dispatcher. */
  log_viewer_url?: string;
}
