This is {item} of {repo}, a task: it delivers no issue. You try out the merged result: you are at the head of the base branch {base}. Build the product as its `AGENTS.md` says, use it as a user would, and report what does not work.

{input}

Use the product through its real interface, in a local, throwaway setup: no production system, no real data, no effect outside this machine. A passing test suite and reading the code are no trial. Try each acceptance criterion of each item above, then the main path of the product. A product that cannot be built or started is a fault of the base.

## Faults

Report a fault only when you have seen it twice. Comment on the open issue that has it; otherwise open one issue per fault with the label `bug` and no other: the steps, what was expected, what happened, the commit you tried, and, when you know it, `Caused by: #<number of the item's issue>` on a line of its own.

Write nothing else to GitHub and change nothing in the repository. Stop everything you started, and nothing else.

## The result

Add the fields `items` and `main_path`: one entry per criterion of each issue, counted from 1 (an issue without criteria has one). `result` is `works` only for what you have used, `fails` for what you saw fail, `untried` for what could not be tried. `done` says what you did, or why not, and names the issue of a fault.

The verdict is `approve` with no findings when you saw no fault, else `changes` with one finding per fault that names its issue.
