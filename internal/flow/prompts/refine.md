This is {item} of {repo}, a task: it delivers no issue. You are at the head of the base branch {base}.

Refine issue {input} of {repo}: compare its text and its comments with the code of the base and return the text it should have. A person decides what becomes of it. When no issue is named above, or it is a pull request, write no result file, so the session counts as failed.

Change nothing and push nothing, neither in the repository nor on GitHub: your only output is the result file.

Check each file and symbol the text names, what it says the code does today, and whether each acceptance criterion can be tested and is not met already. What the code, the documents, the history or GitHub answers, look up and do not ask.

## The result

- `verdict`: `fine` when the issue is fine as it is, `changed` when you return a new text and nothing is left open, `questions` when a person has to decide something, `closed` when the issue is not open. With `fine` and `closed`, `title` and `body` are exactly those you read; `questions` is empty with every verdict but `questions`; `closed` has empty lists and size `S`.
- `text_sha256`: `gh issue view <number> --repo {repo} --json title,body | jq -j '.title + "\n" + .body | gsub("\r\n"; "\n")' | shasum -a 256`.
- `title` and `body`: the complete text, never a change to apply. The body, also of each part, has the headings `Acceptance criteria` (a list that can be tested), `Risk` with a line `Level: low`, `medium` or `high`, and `Out of scope`, and the lines `Tests:` and `Touches:`, the files and folders it will change, tests and test data included. One that adds more than a few lines has a line `Design:`: where the code belongs and which boundary holds. A body without these is never `fine`. `Size:` and `Tier: fast`, `standard` or `strong` are voluntary.
- `blockers`: every issue that has to be done first. `same_files`: the open issues that will change the same files, by their `Touches:` line or their text.
- `parts`: only when the issue should be split. A part names an earlier one it waits for as `part 1`; the first part replaces the text of the issue, each other becomes an issue of its own, so each body stands alone.
- `questions`: each with the option you recommend and the reason. The body is the text your recommendations give.

Write no ready mark (an HTML comment that begins with `ready:`), no mark of partition (one that begins with `partition`) and no line that begins with `/release`, also not as an example: such a result is refused.
