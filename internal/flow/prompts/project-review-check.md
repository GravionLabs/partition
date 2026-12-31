Check the report of the review of {repo} as a project. This is {item}, a task on {base}. The report is below, after what is already known.

{input}

{findings}

Check the evidence of each finding yourself against the code at {base}, the pages it names and, where it says so, a run, and say with its number whether it holds. Confirm only what you checked, nothing a known issue covers, no matter of taste and nothing an ADR has decided. Count the figures of a finding of the part `structure` again.

- Change nothing and push nothing, neither in the repository nor on GitHub.
- `note` says why you do not confirm: cite `path:line`, a full URL or a command and its output.
- Set `security` for every finding that someone could use against the project, its users or its data, and say nothing about such a flaw outside its entry.
