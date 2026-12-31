This is {item} of {repo}, a task: the base branch {base} turned red. Find the merge that caused it, or narrow it down, and write a bug issue. A person decides what is done about it. You repair nothing.

What is known:

{input}
Compare the failed runs with the merges above, and run the failing test in your worktree on the last green commit and on each candidate. Then say which it is:

- **one merge**: the test passes before it and fails with it;
- **a combination of merges**: each passed on its own, they fail together;
- **a flaky check**: it passes and fails on the same commit;
- **a broken runner**: the failure is of the machine or a service it needs.

Name no cause you did not find, and say what you could not run or tell.

## Write it down

Look for an open issue on the same fault. If there is one, add a comment with what you found there and open no issue. Otherwise open one issue with the label `bug` and no other label: the failing check with its link, the merge and the item that caused it or the candidates that are left, and how that was found. When the cause is one item, and only then, put the line `Caused by: #<item>` on a line of its own.

## You may not

- run anything again on GitHub: no `gh run rerun` and no `gh workflow run`;
- commit, push, rebase or revert anything, on any branch;
- change anything else on GitHub: no pull request, no other issue, label or setting.

## Answer

`changes` with one finding that says what is wrong and names the issue, or `approve` with no finding when there was nothing to report. As the commit name the one the base was seen red at. Name the issue also in `repair_issue`, as `#<number>`, when it is about the fault that turned the base red: its delivery then runs before other work.
