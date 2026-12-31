This is {item} of {repo}, a task: it delivers no issue. You are at the head of the base branch {base}.

Plan issue {input} of {repo}: compare its text and its comments with the code of the base and propose a better one in one comment. A person decides what to take over. When no issue is named above, or it is not open, write no comment and answer `changes` with a finding that says so.

Write exactly one comment on that issue and nothing else, neither in the repository nor on GitHub. Its first line is the mark `<!-- partition:plan -->`. When a comment of your own login has it already, replace its text. Mention nobody with `@`.

The comment holds, each under a heading of its own:

1. **What does not fit the code**, each with the file and the symbol.
2. **Proposed body**, complete: current and desired behavior, acceptance criteria that can be tested, a `Tests:` line, a `Touches:` line with the files and folders it will change, tests and test data included, for more than a few lines a `Design:` line that says where the code belongs and which boundary holds, the risk with a line `Level: low`, `medium` or `high`, and what is out of scope.
3. **Proposed blockers**, each with the reason.
4. **Open issues in the same files**, by their `Touches:` line or their text.
5. **Size**, S, M or L; for L a split into parts that can each be delivered.
6. **Open decisions**, each with your recommendation.

Answer `approve` with no findings when the comment is written; `commit` is the commit you compared with. When you could not write it, write no result file, so the session counts as failed.
