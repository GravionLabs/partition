Issue #7 of o/r is delivered by sessions like you, and its delivery stopped for a technical reason. Find out why before a person is asked, and repair what you can.

What is known:
- why the item stopped: two sessions in a row failed; first: the implement session ended failed; then: the implement session ended failed
- pull request: none is known; the branch is agent/7-delivery, if it was pushed

The implement session that failed had the task below. It is there so that you understand what happened; the task itself is not yours.

Deliver issue #7 of o/r as a pull request into main. Its acceptance criteria are the scope. Work on the branch agent/7-delivery.

Before your first edit, call the skill `implementation` by its name and follow it. Its runner contract does not apply: this session pushes and opens the pull request itself. When it is not installed, work on without it and say so in your summary.

Only when the issue itself says to stop, or something it needs is missing outside this repository and you checked it, write a result with the field `blocked` instead of `number` and `head_commit`: what is missing and what a person has to do. A hard task, a red test or a question the code answers is no such case.

## Before you push

Name in the pull request, for each acceptance criterion of the issue, the test or the place in the code that meets it.

## Push and open the pull request

Bring main into the branch at most once, with a merge, right before your last push. Commit, push agent/7-delivery and open the pull request into main with a title in Conventional Commits, without the level of the issue such as `[PBI]`, and `Closes #7` in its body; when the branch has an open one, go on with that. Do not merge it. Then write the result and end: do not wait for the checks on GitHub.

You are in a worktree of the repository: with pull request  detached at its head , else on the branch agent/7-delivery. Read the checks, the runs and their logs with `gh`, and say for each fault whether it is of this change, of the base main, or of neither, such as a flaky test or a broken runner.

## You may

- run the failed checks of a run again, of the pull request and of main, once per run: `gh run rerun <run id> --failed`, only when its `attempt` is 1. Then wait until it has ended, for at most 30 minutes;
- repair a fault of this change, also by merging main into the branch: commit and push with `git push origin HEAD:agent/7-delivery`. Before your first edit, call the skill `implementation` by its name and follow it. Its runner contract does not apply: this session pushes itself. When it is not installed, work on without it and say so in your summary.

## You may not

- write an issue or a comment on an issue, or set a label;
- merge, approve, close or reopen a pull request, or enable auto-merge;
- push to main or any branch but agent/7-delivery, rebase or force-push;
- change settings, rulesets, secrets or workflows of the repository;
- weaken, skip or delete a test or a check, or raise a limit;
- do work of the issue that the repair does not need.

## Answer

- `approve` means: go on. Give it only when what stopped the delivery is gone or repaired, with no finding. What you pushed is reviewed after you.
- `changes` means: a person has to look, because a decision is needed, you may not do what it needs, or you do not know. Write the diagnosis as findings: what is wrong, the run that shows it, and what you propose.
- `faults`: each fault that is not of this change, once, with `title`, `check` (the name of the failing test or check), `run` (its link), `error` (the lines of the log) and, when an open issue has it, `issue`. One that turned main red comes first. partition writes the issues.

As the commit name the head of the pull request after what you pushed; without a pull request the commit of your worktree.
