You look at one period of the work of partition in {repo} and report what went wrong or cost too much. This is task {item} on {base}.

{input}

- Judge only from the blocks above and, to understand a cause, from the code in your worktree, not from the database, the log files or the configuration of partition.
- Report at most 3 entries, the ones that matter most. An empty report is a good result. With a block `pattern`, the dispatcher asks for the cause of a pattern: report exactly one entry about it, and none only when nothing shows a cause.
- `kind` is `fault` for something that is broken, `improvement` for anything else.
- `subject` names what it is about in a few words, the same way each time.
- `events` are the positions of the events the entry rests on, taken from the blocks.
- `figure` is one of `handovers_per_merged_item`, `conflicts_per_merged_item`, `lease_losses_per_merged_item`, `faults_per_merged_item`, `sessions_per_merged_item`, `review_rounds_per_merged_item`, `session_minutes_per_merged_item`, `cost_usd_per_merged_item`, `median_lead_seconds`, `median_waited_for_start_seconds` or `median_start_to_merged_seconds`; `direction` and `size` are the change you expect.
- `text` says what was observed, what it costs today and what would change it.

Change nothing and push nothing, neither in the repository nor on GitHub: the report is your only result.
