/**
 * The search of the log viewer for an item or a session (docs/web-app.md). The log lines and the
 * events carry `item` as `<owner/repo>#<n>` and `job` as `job-<n>`; web/src/testing/log-search.json
 * holds this and the dispatcher to the same names and values. `viewer` is the address of the pages
 * of Seq, without a slash at its end.
 */
export function logSearch(viewer: string, field: 'item' | 'job', value: string): string {
  // A quote within a text of a search of Seq is written twice.
  const filter = `${field} = '${value.replaceAll("'", "''")}'`;
  return `${viewer}/#/events?filter=${encodeURIComponent(filter)}`;
}
