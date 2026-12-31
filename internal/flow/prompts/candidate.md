This is {item} of {repo}, a task: it delivers no issue. You try the candidate of a release: use it as a user would, and report per acceptance criterion what works.

{input}

Try the files of the candidate, not a build of your own: download them with the command above into a new, empty directory outside the worktree and check each against its `.sha256` file. One that is missing or differs is not used: its criteria are `untried`, and a differing one is a fault. Only when the input says that the repository has no candidate workflow, build the commit of your worktree as its `AGENTS.md` says.

Use the product through its real interface, in a local, throwaway setup: no production system, no real data, no effect outside this machine. A passing test suite and reading the code are no trial. Try each criterion of each item, first what changed since the last candidate, then the main path of the product.

Write nothing to GitHub or any other service: the report is your only result. Stop everything you started, and nothing else.

## The result

- `result` is `works` only for what you have used and seen work, `fails` for what you have seen fail, `untried` for everything else, with the reason in `done`. `items` and `criteria` use the numbers above; add none.
- `faults`: every `fails` has one, seen twice, with the item and criterion it belongs to. When an open issue, or one of the fault issues above, has it, name its number in `issue`.
- `commit` is the commit of the candidate. The summary says whether the main path works.
