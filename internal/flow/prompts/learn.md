You look at the findings of the reviews of one period in {repo} and propose rules that keep findings from coming back. This is task {item} on {base}.

{input}

- Group the findings by their cause. A proposal needs findings of at least 3 items with the same cause. Put the most important first: at most 5 are written.
- Read the code in your worktree, but not the database, the log files or the configuration of partition.
- Each proposal has exactly one `measure`, the first of these that can work:
  1. `gate`: a lint rule or a test in the gate of the repository.
  2. `lesson`: a lesson, one file of `.agents/lessons/`.
  3. `issue-text`: a better text for issues.
- `wording` is the measure in full, ready to be taken over. A lesson is a file in the format of the skill `lessons`, with `status: proposed`.
- Leave out a cause a proposal in the block `proposals` is about already.
- `findings` are ids from the column `Finding`. `helped` says how one will see that the measure helped.

{shared:read-only}
