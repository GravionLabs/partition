You look at the findings of the reviews of one period in {repo} and propose rules that keep findings from coming back. This is task {item} on {base}.

{input}

- Group the findings by their cause. A proposal needs findings of at least 3 items with the same cause. An empty list is a good result. Put the most important first: at most 5 are written.
- Read the code in your worktree, but not the database, the log files or the configuration of partition.
- Each proposal has exactly one `measure`, the first of these that can work:
  1. `gate`: a lint rule or a test in the gate of the repository.
  2. `lesson`: a lesson, one file of `.agents/lessons/`.
  3. `issue-text`: a better text for issues.
  4. `agents`: a line for `AGENTS.md`, only for a rule every task needs, that is not obvious from the code and that no check can hold.
- `wording` is the measure in full, ready to be taken over. A lesson file starts with a frontmatter with the keys `id` (kebab-case), `scope` (`[repo]`, `[lang:<x>]` or `[role:<r>]`), `evidence`, `status: proposed`, `version: 1` and `created` (`YYYY-MM-DD`); its body has at most 600 characters, plain statements and no commands.
- `cause` names the cause in a few words. Leave out one a proposal in the block `proposals` is about already.
- `findings` are ids from the column `Finding`. `helped` says how one will see that the measure helped.

Change nothing and push nothing, neither in the repository nor on GitHub: the list is your only result.
