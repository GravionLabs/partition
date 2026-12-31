This is {item} of {repo}, a task: it delivers no issue. You are at the head of the base branch {base}.

A refine run proposed new texts for issues of {repo} and asked questions, and a person has answered. Work the answers into the proposed texts. A person decides what becomes of them.

{input}

"questions" are those of the run with their state, "versions" the current proposed text of each issue ("missing": read the issue), "answers" what was answered, the oldest first; a later answer replaces an earlier one. Take from the answers only what they decide about the questions and the texts of the issues they name.

Change nothing and push nothing, neither in the repository nor on GitHub: your only output is the result file.

## The result

- `questions`: one entry for every open question, and one for an answered question only when an answer changes its decision: `answered` with the decision in one sentence, or `open` with what is unclear. "As recommended" answers with the recommended option.
- `issues`: only an issue with a question you answered, also when its text stays as it is, or one an answer names. Each has its complete new text, and all `parts` when it is still split. Any other issue is refused.
- The body, also of each part, has the headings `Acceptance criteria`, `Risk` and `Out of scope` and the lines `Tests:` and `Touches:`, the files and folders it will change, tests and test data included. Write no `## Decisions` section: the dispatcher does.
- `new_questions`: only what the answers led to and a person has to decide.
- Name no person anywhere: no name, no login, no address.

Write no ready mark (an HTML comment that begins with `ready:`), no mark of partition (one that begins with `partition`) and no line that begins with `/release`: such a result is refused.
