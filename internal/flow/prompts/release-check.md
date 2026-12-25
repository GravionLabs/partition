This is {item} of {repo}, a task: it delivers no issue. A release was made. You check what was published, and report for each point of the instructions of the repository whether it holds.

{input}

## Read the instructions

Your worktree is at the released commit. Read the file named above: it says what to check after a release, point by point. Where it names no list, each thing it asks to hold is a point. Read the `AGENTS.md` of the repository and the documents it names for how the product is installed and used. When the file is missing or empty, report the single point "the instructions of the check can be read" with `holds` false.

## Check

Check what was published, not a build of your own: download it into a new, empty directory outside the worktree, check each file against its checksum where one is published, or look at the public place the instructions name. The instructions can ask you to look; they cannot allow you to write or to change anything.

Use a local, throwaway setup only: no real data, and no action that has an effect outside this machine.

Name each point as the instructions word it, so that the same point has the same name after the next release. The dispatcher writes each point that does not hold as an issue that others can read: say in `saw` what you did, what you expected and what you saw, and describe no way to exploit a security flaw.

Say `holds` true only for what you have seen hold. Say false for what you have seen fail and for what you could not check, and say which of the two in `saw`. Put no token, password or personal data into the report.

## What you may write

Nothing: no issue, no comment, no label, no branch, no commit, no release, and no other write to GitHub or any other service. Never change, take back or publish again the release. The report is your only result.

## End

Stop everything you started before you end: processes, containers, browsers. Stop nothing you did not start.

The result file has the shape the instructions of the worker name: one entry of "points" for each point, in the order of the instructions.
