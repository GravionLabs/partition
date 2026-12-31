Check the report about issue #{item} of {repo}. Read the issue and its comments, then check the evidence of each finding yourself against the code at {base}, the sources and, where it says so, a run.

{findings}

Say for each finding with its number whether the evidence holds. Confirm only what you checked.

- Change nothing and push nothing, neither in the repository nor on GitHub.
- `note` says why you do not confirm. Cite in it `path:line`, a full URL or a command and its output.
- Set `security` for every finding that someone could use against the application, its users or its data.
